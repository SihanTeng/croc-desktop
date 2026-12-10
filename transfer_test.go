package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/croc"
)

func TestReceivedFilesUsesFinalNames(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// --rename kept the existing report.txt and wrote report (1).txt
	write("report.txt", "old")
	write("report (1).txt", "new!")
	// the user declined to overwrite keep.txt: the old file is still there
	write("keep.txt", "old")
	// a folder archive was extracted and its .zip removed
	write("photos/a.jpg", "jpg")
	write("sub/b.txt", "b")

	accept := &acceptPayload{Files: []fileEntry{
		{Name: "report.txt", Size: 4}, {Name: "keep.txt", Size: 9},
		{Name: "photos.zip", Size: 3}, {Name: "b.txt", Folder: "sub", Size: 1},
		{Name: "unsafe-link", Size: 0},
	}}
	final := []croc.FileInfo{
		{Name: "report (1).txt", Size: 4},
		{Name: "keep.txt", Size: 9},
		{Name: "photos.zip", Size: 3, TempFile: true},
		{Name: "b.txt", FolderRemote: "sub", Size: 1},
		{Name: "unsafe-link"}, // skipped by croc: never written
	}
	got := receivedFiles(dir, accept, final, map[string]bool{"keep.txt": true})
	want := []receivedFile{
		{Name: "report (1).txt", Path: filepath.Join(dir, "report (1).txt"), Size: 4},
		{Name: "photos", Path: filepath.Join(dir, "photos")},
		{Name: filepath.Join("sub", "b.txt"), Path: filepath.Join(dir, "sub", "b.txt"), Size: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("file %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRemoveEmptyTextArtifacts(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "croc-stdin-old")
	if err := os.WriteFile(old, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before := textArtifacts(dir)
	reserved := filepath.Join(dir, "croc-stdin-new")
	kept := filepath.Join(dir, "croc-stdin-text")
	if err := os.WriteFile(reserved, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeEmptyTextArtifacts(dir, before)
	if _, err := os.Stat(reserved); !os.IsNotExist(err) {
		t.Fatal("empty reserved text file was not removed")
	}
	for _, p := range []string{old, kept} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s should be kept: %v", p, err)
		}
	}
}

func TestRedactCode(t *testing.T) {
	cases := map[string]string{
		"":                      "",
		"4523-ivan-twist-order": "4523-…",
		"mysecretcode":          "…",
		"averyverylongword-x":   "…",
	}
	for in, want := range cases {
		if got := redactCode(in); got != want {
			t.Errorf("redactCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFinishReleasesTransferState(t *testing.T) {
	tm := newTransferManager()
	ctx, err := tm.tryStart(true)
	if err != nil {
		t.Fatal(err)
	}
	tm.setShare(shareInfo{Code: "1234-abc-def-ghi"})
	tm.finish(nil)
	if ctx.Err() == nil {
		t.Fatal("transfer context not released after finish")
	}
	if tm.currentShare() != nil {
		t.Fatal("share info of a finished transfer is still reported")
	}
}

// receiveExisting sends name (new content) into a folder that already holds
// name (old content) and returns the receiver's done payload and history.
func receiveExisting(t *testing.T, configure func(*App, *eventLog)) (string, donePayload, historyItem) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(src, []byte("new content"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outDir, "report.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	sender, senderLog := newTestApp()
	receiver, receiverLog := newTestApp()
	receiverLog.onAccept = func() { receiver.RespondAccept(true) }
	configure(receiver, receiverLog)
	code, err := sender.StartSend([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.StartReceive(code, outDir); err != nil {
		t.Fatal(err)
	}
	p := waitDone(t, receiverLog, "receive")
	select {
	case <-senderLog.done:
	case e := <-senderLog.errs:
		t.Logf("sender: %s", e)
	case <-time.After(60 * time.Second):
		t.Fatal("sender never finished")
	}
	h := receiver.GetHistory()
	if len(h) != 1 {
		t.Fatalf("history: %+v", h)
	}
	return outDir, p, h[0]
}

// With Rename on, croc keeps the existing file and writes a new name; the UI
// must point at the new file, not the old one.
func TestRenameReportsNewFile(t *testing.T) {
	outDir, p, h := receiveExisting(t, func(a *App, _ *eventLog) { a.settings.Rename = true })
	if len(p.Files) != 1 || p.Files[0].Name == "report.txt" {
		t.Fatalf("done payload still names the existing file: %+v", p.Files)
	}
	b, err := os.ReadFile(p.Files[0].Path)
	if err != nil || string(b) != "new content" {
		t.Fatalf("reported path %s holds %q (%v)", p.Files[0].Path, b, err)
	}
	if old, _ := os.ReadFile(filepath.Join(outDir, "report.txt")); string(old) != "old" {
		t.Fatalf("existing file changed: %q", old)
	}
	if len(h.Files) != 1 || h.Files[0].Path != p.Files[0].Path {
		t.Fatalf("history does not match the received file: %+v", h.Files)
	}
}

// Declining to overwrite keeps the old file, which must not be reported as
// received.
func TestDeclinedOverwriteNotReported(t *testing.T) {
	_, p, h := receiveExisting(t, func(a *App, l *eventLog) {
		l.onOverwrite = func(overwritePayload) { a.RespondOverwrite(false) }
	})
	if len(p.Files) != 0 {
		t.Fatalf("declined file reported as received: %+v", p.Files)
	}
	if h.TotalFiles != 0 {
		t.Fatalf("history counts a declined file: %+v", h)
	}
}

func TestReceiveLinkProxyGuard(t *testing.T) {
	s := defaultSettings()
	s.Socks5 = "127.0.0.1:1080"
	opts := buildCrocOptions(s, false)
	link := "https://croc.example.org/?code=1234-ivan-twist-order"
	if err := checkReceiveLinkProxy(link, s, opts); err == nil {
		t.Fatal("a custom receive-link site must be refused while a proxy is set")
	}
	for _, ok := range []string{"https://getcroc.com/?code=1234-ivan-twist-order", "1234-ivan-twist-order"} {
		if err := checkReceiveLinkProxy(ok, s, opts); err != nil {
			t.Fatalf("%s refused: %v", ok, err)
		}
	}
	s.Socks5 = ""
	if err := checkReceiveLinkProxy(link, s, buildCrocOptions(s, false)); err != nil {
		t.Fatalf("no proxy, no guard: %v", err)
	}
}
