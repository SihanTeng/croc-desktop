package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// termLog collects a terminal view's events.
type termLog struct {
	mu     sync.Mutex
	output strings.Builder
	states []string
	ended  chan sshEnded
}

func watchSSH(a *App) *termLog {
	l := &termLog{ended: make(chan sshEnded, 1)}
	a.ssh.setEmit(func(event string, data interface{}) {
		l.mu.Lock()
		defer l.mu.Unlock()
		switch event {
		case eventSSHOutput:
			b, _ := base64.StdEncoding.DecodeString(data.(string))
			l.output.Write(b)
		case eventSSHState:
			l.states = append(l.states, data.(sshState).State)
		case eventSSHEnded:
			l.ended <- data.(sshEnded)
		}
	})
	return l
}

func (l *termLog) waitFor(t *testing.T, what string, ok func(output string, states []string) bool) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		done := ok(l.output.String(), l.states)
		l.mu.Unlock()
		if done {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Fatalf("timed out waiting for %s; states %v; output:\n%s", what, l.states, l.output.String())
}

func (l *termLog) waitOutput(t *testing.T, text string) {
	t.Helper()
	l.waitFor(t, fmt.Sprintf("%q", text), func(out string, _ []string) bool { return strings.Contains(out, text) })
}

func (l *termLog) waitState(t *testing.T, state string) {
	t.Helper()
	l.waitFor(t, "state "+state, func(_ string, states []string) bool {
		for _, s := range states {
			if s == state {
				return true
			}
		}
		return false
	})
}

func (l *termLog) waitEnded(t *testing.T) sshEnded {
	t.Helper()
	select {
	case e := <-l.ended:
		return e
	case <-time.After(30 * time.Second):
		t.Fatal("session did not end")
	}
	return sshEnded{}
}

func newSSHTestApp(t *testing.T) (*App, *termLog) {
	t.Helper()
	a, _ := newTestApp()
	// keep the terminal on the local test relay
	a.settings.Transport = "relay"
	l := watchSSH(a)
	t.Cleanup(a.SSHStop)
	return a, l
}

func TestSSHHostAndJoin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hosting is not supported on Windows")
	}
	t.Setenv("SHELL", "/bin/sh")
	host, hostLog := newSSHTestApp(t)
	info, err := host.SSHHost(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if info.ReadWrite.Code == info.ReadOnly.Code || !strings.Contains(info.ReadWrite.Command, "CROC_RELAY='127.0.0.1:") ||
		!strings.HasPrefix(info.ReadOnly.BrowserURL, "https://getcroc.com/#ssh?code=") {
		t.Fatalf("invitations = %+v", info)
	}
	if _, err := host.SSHHost(80, 24); err == nil {
		t.Fatal("a second shared terminal was started")
	}

	// a guest joins by pasting the printed command, types, and sees the shell
	guest, guestLog := newSSHTestApp(t)
	guest.settings.RelayAddress = "unused.example:9009" // the command names the relay
	if err := guest.SSHJoin(info.ReadWrite.Command, 100, 30); err != nil {
		t.Fatal(err)
	}
	guestLog.waitState(t, "connected")
	guest.SSHResize(120, 40)
	if err := guest.SSHInput("echo croc-ssh-$((6*7)) $(stty size)\n"); err != nil {
		t.Fatal(err)
	}
	guestLog.waitOutput(t, "croc-ssh-42")
	hostLog.waitOutput(t, "croc-ssh-42") // the host's own view shows it too

	// a read-only guest watches but cannot type
	watcher, watcherLog := newSSHTestApp(t)
	link := info.ReadOnly.BrowserURL
	watcher.settings.RelayAddress = host.settings.RelayAddress
	if err := watcher.SSHJoin(link, 80, 24); err != nil {
		t.Fatal(err)
	}
	watcherLog.waitState(t, "connected")
	_ = watcher.SSHInput("echo read-only-$((1+1))\n")
	if err := guest.SSHInput("echo after-watcher-$((2*2))\n"); err != nil {
		t.Fatal(err)
	}
	watcherLog.waitOutput(t, "after-watcher-4")
	guestLog.mu.Lock()
	leaked := strings.Contains(guestLog.output.String(), "read-only-2")
	guestLog.mu.Unlock()
	if leaked {
		t.Fatal("read-only input reached the shell")
	}

	// the guest leaves; the host stops sharing for everyone
	guest.SSHStop()
	if e := guestLog.waitEnded(t); e.Error != "" {
		t.Fatalf("guest ended with %q", e.Error)
	}
	host.SSHStop()
	hostLog.waitEnded(t)
	watcherLog.waitEnded(t)
	if s := host.GetSSHSession(); s.Mode != "" {
		t.Fatalf("session still open: %+v", s)
	}
}

func TestSSHRejectsUnsupportedRoutes(t *testing.T) {
	a, _ := newSSHTestApp(t)
	a.settings.Pake = "pq"
	if err := a.SSHJoin("x", 80, 24); err == nil || !strings.Contains(err.Error(), "post-quantum") {
		t.Fatalf("pq accepted: %v", err)
	}
	a.settings.Pake = "auto"
	if err := a.SSHJoin("not a code", 80, 24); err == nil || !strings.Contains(err.Error(), "invalid SSH code") {
		t.Fatalf("bad code accepted: %v", err)
	}
}

func TestParseSSHInput(t *testing.T) {
	code := "alpha-bravo-charlie-delta-echo-foxtrot"
	for _, c := range []struct{ in, code, relay, pass string }{
		{code, code, "", ""},
		{"CROC_SECRET='" + code + "' croc ssh", code, "", ""},
		{"CROC_SECRET='" + code + "' CROC_RELAY='r.example:9009' CROC_PASS='it'\\''s' croc ssh", code, "r.example:9009", "it's"},
		{`croc --relay "r.example:9009" --pass "p\"w" ssh ` + code, code, "r.example:9009", `p"w`},
		{"https://getcroc.com/#ssh?code=" + code, code, "", ""},
	} {
		gotCode, relay, pass := parseSSHInput(c.in)
		if gotCode != c.code || relay != c.relay || pass != c.pass {
			t.Errorf("parseSSHInput(%q) = %q %q %q", c.in, gotCode, relay, pass)
		}
	}
}

var sshCommandLine = regexp.MustCompile(`Read/write: (CROC_SECRET='[^\n]*croc ssh)`)

// The desktop and the upstream CLI join each other's shared terminals.
func TestOfficialCLISSHInterop(t *testing.T) {
	binary := os.Getenv("CROC_TEST_CLI")
	if binary == "" {
		t.Skip("set CROC_TEST_CLI to an upstream croc v11.7.2 binary")
	}
	if runtime.GOOS == "windows" {
		t.Skip("hosting is not supported on Windows")
	}
	t.Setenv("SHELL", "/bin/sh")

	t.Run("cli-joins-desktop", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		host, hostLog := newSSHTestApp(t)
		info, err := host.SSHHost(80, 24)
		if err != nil {
			t.Fatal(err)
		}
		_, relay, _ := parseSSHInput(info.ReadWrite.Command)
		// stdin stays open: EOF would end the shell for everyone
		stdin, typing := io.Pipe()
		out, _ := runCLIWithInput(t, ctx, binary, stdin, []string{
			"CROC_SECRET=" + info.ReadWrite.Code, "CROC_RELAY=" + relay, "CROC_PASS=pass123",
		}, "ssh", "--transport", "relay")
		// registered after runCLI's cleanup, so it runs before the kill+wait
		t.Cleanup(func() { _ = typing.Close() })
		go func() { _, _ = io.WriteString(typing, "echo cli-guest-$((6*7))\n") }()
		hostLog.waitOutput(t, "cli-guest-42")
		deadline := time.Now().Add(30 * time.Second)
		for !strings.Contains(out.String(), "cli-guest-42") {
			if time.Now().After(deadline) {
				t.Fatalf("CLI guest did not see the shell:\n%s", out)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	t.Run("desktop-joins-cli", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, _ := runCLI(t, ctx, binary, "", []string{"CROC_RELAY=127.0.0.1:" + testRelayPorts[0], "CROC_PASS=pass123"},
			"ssh", "--headless", "--dir", t.TempDir())
		var command string
		deadline := time.Now().Add(30 * time.Second)
		for command == "" {
			if m := sshCommandLine.FindStringSubmatch(out.String()); m != nil {
				command = m[1]
			} else if time.Now().After(deadline) {
				t.Fatalf("CLI host printed no invitation:\n%s", out)
			} else {
				time.Sleep(50 * time.Millisecond)
			}
		}
		guest, guestLog := newSSHTestApp(t)
		if err := guest.SSHJoin(command, 80, 24); err != nil {
			t.Fatal(err)
		}
		guestLog.waitState(t, "connected")
		if err := guest.SSHInput("echo desktop-guest-$((6*7))\n"); err != nil {
			t.Fatal(err)
		}
		guestLog.waitOutput(t, "desktop-guest-42")
	})
}
