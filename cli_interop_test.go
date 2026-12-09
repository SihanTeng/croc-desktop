package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/store"
	"github.com/schollz/croc/v11/src/termui"
)

// CROC_TEST_CLI must point to an unmodified upstream v11 CLI, not the patched
// e2e peer. CI installs the exact upstream version independently of replace.
func TestOfficialCLIInterop(t *testing.T) {
	binary := os.Getenv("CROC_TEST_CLI")
	if binary == "" {
		t.Skip("set CROC_TEST_CLI to an upstream croc v11.7.2 binary")
	}
	for _, direction := range []string{"desktop-send", "desktop-receive"} {
		for _, text := range []bool{false, true} {
			kind := "file"
			if text {
				kind = "text"
			}
			t.Run(direction+"-"+kind, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				app, events := newTestApp()
				events.onAccept = func() { app.RespondAccept(true) }
				payload := "croc v11 upstream interoperability 🐊"
				source := filepath.Join(t.TempDir(), "interop.txt")
				if err := os.WriteFile(source, []byte(payload), 0600); err != nil {
					t.Fatal(err)
				}
				outputDir := t.TempDir()
				args := []string{"--relay", "127.0.0.1:" + testRelayPorts[0], "--pass", "pass123", "--yes"}
				var code string
				if direction == "desktop-send" {
					var err error
					if text {
						code, err = app.StartSendText(payload)
					} else {
						code, err = app.StartSend([]string{source})
					}
					if err != nil {
						t.Fatal(err)
					}
					args = append(args, "--out", outputDir)
				} else {
					code = fmt.Sprintf("1234-cli-%d", time.Now().UnixNano())
					args = append(args, "send", "--no-local", "--transport", "relay")
					if text {
						args = append(args, "--text", payload)
					} else {
						args = append(args, source)
					}
				}
				cmd := exec.CommandContext(ctx, binary, args...)
				cmd.Dir = t.TempDir()
				cmd.Env = append(os.Environ(), "CROC_SECRET="+code, "CROC_CONFIG_DIR="+t.TempDir())
				var out bytes.Buffer
				cmd.Stdout = &out
				cmd.Stderr = &out
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if cmd.ProcessState == nil {
						cancel()
						_ = cmd.Wait()
					}
				}()
				if direction == "desktop-receive" {
					if err := app.StartReceive(code, outputDir); err != nil {
						t.Fatal(err)
					}
				}
				received := waitDone(t, events, direction)
				if err := cmd.Wait(); err != nil {
					t.Fatalf("upstream CLI: %v\n%s", err, out.String())
				}
				if text {
					if direction == "desktop-send" {
						if !strings.Contains(out.String(), payload) {
							t.Fatalf("upstream CLI did not display text: %s", out.String())
						}
					} else if !received.IsText || received.Text != payload {
						t.Fatalf("desktop text = %+v", received)
					}
					entries, err := os.ReadDir(outputDir)
					if err != nil || len(entries) != 0 {
						t.Fatalf("text artifacts were not cleaned: %v %v", entries, err)
					}
				} else {
					got, err := os.ReadFile(filepath.Join(outputDir, "interop.txt"))
					if err != nil || string(got) != payload {
						t.Fatalf("file contents = %q, %v", got, err)
					}
				}
			})
		}
	}
}

// runCLI starts the upstream CLI with stdin answers; it returns a wait func.
func runCLI(t *testing.T, ctx context.Context, binary, stdin string, env []string, args ...string) (*syncBuffer, func() error) {
	t.Helper()
	return runCLIWithInput(t, ctx, binary, strings.NewReader(stdin), env, args...)
}

// syncBuffer is CLI output that tests may read while the process writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runCLIWithInput(t *testing.T, ctx context.Context, binary string, stdin io.Reader, env []string, args ...string) (*syncBuffer, func() error) {
	t.Helper()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(append(os.Environ(), "CROC_CONFIG_DIR="+t.TempDir(), "CROC_NO_UPDATE_CHECK=1"), env...)
	cmd.Stdin = stdin
	cmd.WaitDelay = 5 * time.Second // never hang on a stdin copier
	out := &syncBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("CLI %v output:\n%s", args, out.String())
		}
	})
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return out, cmd.Wait
}

// The CLI features the desktop mirrors: --confirm verification words in
// both directions, receive links, --letters codes and stored transfers.
func TestOfficialCLIFeatureInterop(t *testing.T) {
	binary := os.Getenv("CROC_TEST_CLI")
	if binary == "" {
		t.Skip("set CROC_TEST_CLI to an upstream croc v11.7.2 binary")
	}
	relayArgs := []string{"--relay", "127.0.0.1:" + testRelayPorts[0], "--pass", "pass123"}
	payload := "verified 🐊"
	source := filepath.Join(t.TempDir(), "confirm.txt")
	if err := os.WriteFile(source, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("cli-confirm-send", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		app, events := newTestApp()
		events.onAccept = func() { app.RespondAccept(true) }
		var words [2]string
		events.onSAS = func(p sasPayload) { words = p.Words; app.RespondSAS(true) }
		code := fmt.Sprintf("1234-confirm-%d", time.Now().UnixNano())
		out, wait := runCLI(t, ctx, binary, "y\n", []string{"CROC_SECRET=" + code},
			append(relayArgs, "--yes", "--confirm", "--ignore-stdin", "send", "--no-local", "--transport", "relay", source)...)
		outDir := t.TempDir()
		if err := app.StartReceive(code, outDir); err != nil {
			t.Fatal(err)
		}
		waitDone(t, events, "desktop receive with --confirm")
		if err := wait(); err != nil {
			t.Fatalf("CLI: %v\n%s", err, out)
		}
		if words[0] == "" || !strings.Contains(out.String(), words[0]) || !strings.Contains(out.String(), words[1]) {
			t.Fatalf("desktop words %v not shown by the CLI:\n%s", words, out)
		}
	})

	t.Run("desktop-confirm-send-to-cli", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		app, events := newTestApp()
		app.settings.Confirm = true
		events.onSAS = func(sasPayload) { app.RespondSAS(true) }
		code, err := app.StartSend([]string{source})
		if err != nil {
			t.Fatal(err)
		}
		outDir := t.TempDir()
		// the CLI receiver must approve the words even with --yes
		out, wait := runCLI(t, ctx, binary, "y\n", []string{"CROC_SECRET=" + code},
			append(relayArgs, "--yes", "--out", outDir)...)
		waitDone(t, events, "desktop send with --confirm")
		if err := wait(); err != nil {
			t.Fatalf("CLI: %v\n%s", err, out)
		}
		if got, _ := os.ReadFile(filepath.Join(outDir, "confirm.txt")); string(got) != payload {
			t.Fatalf("CLI received %q\n%s", got, out)
		}
	})

	t.Run("cli-receives-desktop-link-and-letters", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		app, events := newTestApp()
		app.settings.Letters = true
		code, err := app.StartSend([]string{source})
		if err != nil {
			t.Fatal(err)
		}
		if parts := strings.Split(code, "-"); len(parts) != 3 || len(parts[0]) != 8 {
			t.Fatalf("--letters code = %q", code)
		}
		link := app.GetShareInfo().WebURL
		outDir := t.TempDir()
		// a receive link on the command line carries its own relay hint
		out, wait := runCLI(t, ctx, binary, "", nil, "--pass", "pass123", "--yes", "--out", outDir, link)
		waitDone(t, events, "desktop send via link")
		if err := wait(); err != nil {
			t.Fatalf("CLI: %v\n%s", err, out)
		}
		if got, _ := os.ReadFile(filepath.Join(outDir, "confirm.txt")); string(got) != payload {
			t.Fatalf("CLI received %q\n%s", got, out)
		}
	})

	t.Run("stored-transfers", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		t.Setenv("CROC_CONFIG_DIR", t.TempDir())
		service, err := store.New(store.Config{
			Root: t.TempDir(), MaxTransferBytes: 8 << 20, MaxTotalBytes: 32 << 20, MinFreeBytes: 1,
			MaxDownloads: 10, CreatePerHour: 100, MaxActiveUploads: 10, DisableRootLock: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(service)
		defer server.Close()

		// desktop uploads, CLI downloads from the token
		app, events := newTestApp()
		app.settings.StoreURL = server.URL
		if err := app.StartStoredSend([]string{source}); err != nil {
			t.Fatal(err)
		}
		waitDone(t, events, "desktop stored upload")
		res := events.payload(eventStored).(storedResult)
		outDir := t.TempDir()
		out, wait := runCLI(t, ctx, binary, "", []string{"CROC_STORE_TOKEN=" + res.Token}, "--yes", "--out", outDir)
		if err := wait(); err != nil {
			t.Fatalf("CLI stored receive: %v\n%s", err, out)
		}
		if got, _ := os.ReadFile(filepath.Join(outDir, "confirm.txt")); string(got) != payload {
			t.Fatalf("CLI received %q\n%s", got, out)
		}

		// CLI uploads, desktop downloads from the printed token
		out, wait = runCLI(t, ctx, binary, "", nil, "--yes", "--ignore-stdin", "send", "--store", "--store-url", server.URL, source)
		if err := wait(); err != nil {
			t.Fatalf("CLI stored send: %v\n%s", err, out)
		}
		token := ""
		for _, field := range strings.Fields(termui.Plain(out.String())) {
			if strings.HasPrefix(field, "croc-store-v1.") {
				token = field
			}
		}
		if token == "" {
			t.Fatalf("no token in CLI output:\n%s", out)
		}
		receiver, receiverEvents := newTestApp()
		receiverEvents.onAccept = func() { receiver.RespondAccept(true) }
		outDir = t.TempDir()
		if err := receiver.StartReceive(token, outDir); err != nil {
			t.Fatal(err)
		}
		waitDone(t, receiverEvents, "desktop stored receive")
		if got, _ := os.ReadFile(filepath.Join(outDir, "confirm.txt")); string(got) != payload {
			t.Fatalf("desktop received %q", got)
		}
	})
}
