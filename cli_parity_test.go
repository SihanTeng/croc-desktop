package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	crocli "github.com/schollz/croc/v11/src/cli"
	"github.com/schollz/croc/v11/src/store"
)

// --confirm: both people compare two verification words before any data
// moves; a mismatch on either side stops the transfer.
func TestConfirmComparesVerificationWords(t *testing.T) {
	for _, match := range []bool{true, false} {
		src := filepath.Join(t.TempDir(), "secret.txt")
		if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		sender, senderLog := newTestApp()
		sender.settings.Confirm = true
		receiver, receiverLog := newTestApp()
		receiverLog.onAccept = func() { receiver.RespondAccept(true) }
		words := make(chan [2]string, 2)
		senderLog.onSAS = func(p sasPayload) { words <- p.Words; sender.RespondSAS(true) }
		receiverLog.onSAS = func(p sasPayload) { words <- p.Words; receiver.RespondSAS(match) }

		code, err := sender.StartSend([]string{src})
		if err != nil {
			t.Fatal(err)
		}
		outDir := t.TempDir()
		if err := receiver.StartReceive(code, outDir); err != nil {
			t.Fatal(err)
		}
		var got [][2]string
		for len(got) < 2 {
			select {
			case w := <-words:
				got = append(got, w)
			case <-time.After(30 * time.Second):
				t.Fatalf("match=%v: verification words shown %d times, want 2", match, len(got))
			}
		}
		if got[0] != got[1] || got[0][0] == "" {
			t.Fatalf("peers saw different words: %v", got)
		}
		if match {
			waitDone(t, receiverLog, "confirmed receive")
			waitDone(t, senderLog, "confirmed send")
			continue
		}
		waitStopped(t, sender, receiver)
		if _, err := os.Stat(filepath.Join(outDir, "secret.txt")); !os.IsNotExist(err) {
			t.Fatalf("file written after the words were rejected: %v", err)
		}
	}
}

func waitStopped(t *testing.T, apps ...*App) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for _, a := range apps {
		for a.IsTransferRunning() {
			if time.Now().After(deadline) {
				t.Fatal("transfer did not stop")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// --ask: the sender approves the recipient's machine ID.
func TestAskConfirmsRecipientMachine(t *testing.T) {
	for _, approve := range []bool{true, false} {
		src := filepath.Join(t.TempDir(), "a.txt")
		if err := os.WriteFile(src, []byte("a"), 0o644); err != nil {
			t.Fatal(err)
		}
		sender, senderLog := newTestApp()
		sender.settings.Ask = true
		receiver, receiverLog := newTestApp()
		receiverLog.onAccept = func() { receiver.RespondAccept(true) }
		asked := make(chan string, 1)
		senderLog.onConfirm = func(p confirmPayload) { asked <- p.MachineID; sender.RespondConfirm(approve) }
		code, err := sender.StartSend([]string{src})
		if err != nil {
			t.Fatal(err)
		}
		if err := receiver.StartReceive(code, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		select {
		case id := <-asked:
			if id == "" {
				t.Fatal("empty recipient machine ID")
			}
		case <-time.After(30 * time.Second):
			t.Fatal("sender was not asked to confirm the recipient")
		}
		if approve {
			waitDone(t, receiverLog, "approved receive")
			waitDone(t, senderLog, "approved send")
			continue
		}
		waitStopped(t, sender, receiver)
		if h := sender.GetHistory(); len(h) != 1 || h[0].Status != "cancelled" {
			t.Fatalf("declined send should be recorded as cancelled: %+v", h)
		}
	}
}

// --exclude matches substrings of remote paths for every send, not only
// zipped folders; --exclude-file drops exact relative paths.
func TestExclusionsApplyToFolderSends(t *testing.T) {
	src := filepath.Join(t.TempDir(), "proj")
	for name, body := range map[string]string{
		"main.go": "m", "debug.log": "d", "build/out.bin": "b", "notes/a.txt": "n",
	} {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sender, senderLog := newTestApp()
	sender.settings.Exclude = ".LOG"
	sender.settings.ExcludeFile = "build/out.bin"
	receiver, receiverLog := newTestApp()
	receiverLog.onAccept = func() { receiver.RespondAccept(true) }
	code, err := sender.StartSend([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	if err := receiver.StartReceive(code, outDir); err != nil {
		t.Fatal(err)
	}
	waitDone(t, receiverLog, "receive")
	waitDone(t, senderLog, "send")
	for name, want := range map[string]bool{"main.go": true, "notes/a.txt": true, "debug.log": false, "build/out.bin": false} {
		_, err := os.Stat(filepath.Join(outDir, "proj", filepath.FromSlash(name)))
		if (err == nil) != want {
			t.Errorf("%s received=%v, want %v", name, err == nil, want)
		}
	}
}

// The share panel shows the same receive command and web link the CLI
// prints, including the relay hint for a custom relay.
func TestShareInfoMatchesCLI(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(src, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	sender, _ := newTestApp()
	sender.settings.RelayPassword = "s3cret pass" // not croc's default, so it is printed
	code, err := sender.StartSend([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.CancelTransfer()
	info := sender.GetShareInfo()
	if info == nil || info.Code != code {
		t.Fatalf("share info = %+v", info)
	}
	relay := sender.settings.RelayAddress
	if !strings.Contains(info.Command, "--relay "+relay) || !strings.Contains(info.Command, "--pass 's3cret pass'") || !strings.HasSuffix(info.Command, " "+code) {
		t.Errorf("command = %q", info.Command)
	}
	if !strings.HasPrefix(info.WebURL, "https://getcroc.com/?code="+code) || !strings.Contains(info.WebURL, "relay=127.0.0.1") {
		t.Errorf("web link = %q", info.WebURL)
	}
	// custom codes are quoted for the shell like the CLI prints them
	sender2, _ := newTestApp()
	if _, err := sender2.StartSendWithCode([]string{src}, "it's my code"); err != nil {
		t.Fatal(err)
	}
	defer sender2.CancelTransfer()
	if got := sender2.GetShareInfo().Command; !strings.HasSuffix(got, ` 'it'\''s my code'`) {
		t.Errorf("quoted command = %q", got)
	}
	// the link is accepted by the receive box as is
	if got, err := normalizeCodeInput(info.WebURL); err != nil || got != info.WebURL {
		t.Errorf("normalize(link) = %q, %v", got, err)
	}
}

func TestStoredTransferUploadReceiveRevoke(t *testing.T) {
	t.Setenv("CROC_CONFIG_DIR", t.TempDir()) // revoke receipts
	service, err := store.New(store.Config{
		Root: t.TempDir(), MaxTransferBytes: 8 << 20, MaxTotalBytes: 32 << 20, MinFreeBytes: 1,
		MaxDownloads: 10, CreatePerHour: 100, MaxActiveUploads: 10, DisableRootLock: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(service)
	defer server.Close()

	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.bin")
	if err := os.WriteFile(a, []byte("stored a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte(strings.Repeat("b", 300000)), 0o644); err != nil {
		t.Fatal(err)
	}
	upload := func() storedResult {
		sender, senderLog := newTestApp()
		sender.settings.StoreURL = server.URL
		sender.settings.StoreDownloads = 2
		sender.settings.StoreExpiration = "1h"
		if err := sender.StartStoredSend([]string{a, b}); err != nil {
			t.Fatal(err)
		}
		waitDone(t, senderLog, "stored upload")
		res, ok := senderLog.payload(eventStored).(storedResult)
		if !ok || res.Token == "" || !strings.HasPrefix(res.BrowserURL, server.URL+"/s/") || res.Downloads != 2 {
			t.Fatalf("stored result = %+v", senderLog.payload(eventStored))
		}
		if h := sender.GetHistory(); len(h) != 1 || h[0].TotalFiles != 2 {
			t.Fatalf("stored send history = %+v", h)
		}
		return res
	}
	res := upload()

	receiver, receiverLog := newTestApp()
	receiverLog.onAccept = func() { receiver.RespondAccept(true) }
	outDir := t.TempDir()
	token, err := normalizeCodeInput(res.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.StartReceive(token, outDir); err != nil {
		t.Fatal(err)
	}
	p := waitDone(t, receiverLog, "stored receive")
	if len(p.Files) != 2 || !receiverLog.saw(eventProgress) {
		t.Fatalf("stored receive payload = %+v", p)
	}
	if got, _ := os.ReadFile(filepath.Join(outDir, "a.txt")); string(got) != "stored a" {
		t.Fatalf("a.txt = %q", got)
	}

	// revoke a second upload before anyone downloads it
	res2 := upload()
	receipts, err := crocli.StoreReceipts()
	if err != nil || len(receipts) != 2 {
		t.Fatalf("receipts = %+v, %v", receipts, err)
	}
	sender, _ := newTestApp()
	if err := sender.RevokeStoredTransfer(res2.ID); err != nil {
		t.Fatal(err)
	}
	if receipts, _ = crocli.StoreReceipts(); len(receipts) != 1 || receipts[0].ID != res.ID {
		t.Fatalf("revoked receipt still listed: %+v", receipts)
	}
	late, lateLog := newTestApp()
	lateLog.onAccept = func() { late.RespondAccept(true) }
	if err := late.StartReceive(res2.Token, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lateLog.errs:
	case <-lateLog.done:
		t.Fatal("revoked transfer was still downloadable")
	case <-time.After(30 * time.Second):
		t.Fatal("timeout receiving a revoked transfer")
	}
}

func TestStoredSendRejectsFolders(t *testing.T) {
	sender, _ := newTestApp()
	if err := sender.StartStoredSend([]string{t.TempDir()}); err == nil || !strings.Contains(err.Error(), "regular files") {
		t.Fatalf("folder accepted: %v", err)
	}
}
