package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	crocli "github.com/schollz/croc/v11/src/cli"
	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/sshshare"
	"github.com/schollz/croc/v11/src/tcp"
)

// Shared terminals (croc ssh): the desktop hosts its own shell for others to
// join, or joins someone else's, in an embedded terminal view. Sessions run
// independently of file transfers.

const (
	eventSSHOutput       = "ssh:output"       // base64 terminal bytes
	eventSSHState        = "ssh:state"        // sshState
	eventSSHParticipants = "ssh:participants" // sshParticipants
	eventSSHEnded        = "ssh:ended"        // sshEnded

	// sshHostLifetime matches croc ssh --duration.
	sshHostLifetime = 12 * time.Hour
	// sshReconnectWindow matches croc ssh --reconnect-window.
	sshReconnectWindow = 2 * time.Minute
)

// sshInvite is one role's join instructions, as croc ssh prints them.
type sshInvite struct {
	Code       string `json:"code"`
	Command    string `json:"command"`
	BrowserURL string `json:"browserUrl"`
}

// sshHostInfo describes a hosted shared terminal.
type sshHostInfo struct {
	ReadWrite sshInvite `json:"readWrite"`
	ReadOnly  sshInvite `json:"readOnly"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// sshState reports a guest connection's progress.
type sshState struct {
	State     string `json:"state"`
	Role      string `json:"role,omitempty"`
	Transport string `json:"transport,omitempty"`
	Attempt   int    `json:"attempt,omitempty"`
	RetryIn   int    `json:"retryInSeconds,omitempty"`
	Error     string `json:"error,omitempty"`
}

// sshParticipants reports who is attached to a hosted terminal.
type sshParticipants struct {
	Role        string `json:"role"`
	Connected   bool   `json:"connected"`
	Attachments int    `json:"attachments"`
}

// sshEnded reports why a session stopped.
type sshEnded struct {
	Detached bool   `json:"detached"`
	Error    string `json:"error,omitempty"`
}

// SSHSessionInfo lets the terminal view restore itself.
type SSHSessionInfo struct {
	Mode string       `json:"mode"` // "", "host" or "join"
	Host *sshHostInfo `json:"host,omitempty"`
}

type sshManager struct {
	mu      sync.Mutex
	emit    func(event string, data interface{})
	session *sshSession
}

type sshSession struct {
	mode    string
	cancel  context.CancelFunc
	input   *termInput
	resizes chan sshshare.WindowSize
	size    sshshare.WindowSize
	host    *sshshare.Host
	info    *sshHostInfo
}

func newSSHManager() *sshManager { return &sshManager{} }

func (m *sshManager) setEmit(emit func(event string, data interface{})) {
	m.mu.Lock()
	m.emit = emit
	m.mu.Unlock()
}

func (m *sshManager) emitEvent(event string, data interface{}) {
	m.mu.Lock()
	emit := m.emit
	m.mu.Unlock()
	if emit != nil {
		emit(event, data)
	}
}

// begin registers a new session, refusing a second one.
func (m *sshManager) begin(s *sshSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session != nil {
		return errors.New("a shared terminal is already open")
	}
	m.session = s
	return nil
}

// end clears s (if still current) and reports why it stopped.
func (m *sshManager) end(s *sshSession, err error) {
	m.mu.Lock()
	if m.session == s {
		m.session = nil
	}
	m.mu.Unlock()
	s.cancel()
	s.input.Close()
	if s.host != nil {
		_ = s.host.Close()
	}
	ended := sshEnded{Detached: errors.Is(err, sshshare.ErrDetached)}
	if err != nil && !ended.Detached && !errors.Is(err, context.Canceled) {
		ended.Error = friendlySSHError(err)
	}
	m.emitEvent(eventSSHEnded, ended)
}

func (m *sshManager) current() *sshSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.session
}

func (m *sshManager) stop() {
	if s := m.current(); s != nil {
		s.cancel()
		if s.host != nil {
			_ = s.host.Close()
		}
	}
}

// sshRoute returns the relay and password croc ssh would use: "" selects the
// public relay directory for the default relays, as in croc ssh.
func sshRoute(s Settings) (relay, password string, err error) {
	if s.Pake == "pq" {
		return "", "", errors.New("post-quantum key exchange covers file and text transfers, not shared terminals; choose Auto in Settings")
	}
	opts := buildCrocOptions(s, true)
	if s.OnlyLocal {
		return "", "", errors.New("shared terminals need a relay; turn off Local network only")
	}
	if !crocli.UsesPublicRelay(opts) {
		relay = opts.RelayAddress
		if relay == "" {
			relay = opts.RelayAddress6
		}
	}
	return relay, opts.RelayPassword, nil
}

func sshTransport(s Settings) sshshare.TransportMode {
	// Tailcat's data path bypasses croc's proxy dialer
	if s.Transport == "relay" || usesProxy(s) {
		return sshshare.TransportModeRelay
	}
	return sshshare.TransportModeAuto
}

func (a *App) currentSettings() Settings {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings
}

// SSHHostSupported reports whether this platform can host (Windows can join).
func (a *App) SSHHostSupported() bool {
	return runtime.GOOS != "windows"
}

// SSHHost starts sharing a shell from the home folder and attaches it to the
// terminal view. Others join with the read-write or read-only invitation.
func (a *App) SSHHost(cols, rows int) (*sshHostInfo, error) {
	if !a.SSHHostSupported() {
		return nil, errors.New("hosting a shared terminal is not supported on Windows; you can still join one")
	}
	settings := a.currentSettings()
	relay, password, err := sshRoute(settings)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	size := sshshare.WindowSize{Width: cols, Height: rows}
	ctx, cancel := context.WithTimeout(withProxySettings(context.Background(), settings), sshHostLifetime)
	s := &sshSession{mode: "host", cancel: cancel, input: newTermInput(), resizes: make(chan sshshare.WindowSize, 1), size: size}
	if err = a.ssh.begin(s); err != nil {
		cancel()
		return nil, err
	}
	host, err := sshshare.StartHost(ctx, sshshare.HostConfig{
		RelayAddress:  relay,
		RelayPassword: password,
		Directory:     home,
		InitialSize:   size,
		OnEvent: func(e sshshare.HostEvent) {
			a.logInfo("ssh", "%s participant %s (%d attached)", e.Role, map[bool]string{true: "joined", false: "left"}[e.Connected], e.Attachments)
			a.ssh.emitEvent(eventSSHParticipants, sshParticipants{Role: string(e.Role), Connected: e.Connected, Attachments: e.Attachments})
		},
		Logf: func(format string, args ...any) { a.logDebug("ssh", format, args...) },
	})
	if err != nil {
		// the ended event carries the reason too, whichever reaches the UI first
		a.ssh.end(s, err)
		return nil, errors.New(friendlySSHError(err))
	}
	s.host = host
	invite := func(role sshshare.Role) sshInvite {
		code := host.Code(role)
		return sshInvite{Code: code, Command: crocli.SSHJoinCommand(code, relay, password), BrowserURL: crocli.SSHBrowserURL(code)}
	}
	s.info = &sshHostInfo{ReadWrite: invite(sshshare.RoleReadWrite), ReadOnly: invite(sshshare.RoleReadOnly), ExpiresAt: time.Now().Add(sshHostLifetime)}
	a.logInfo("ssh", "sharing a terminal via %s", orDefault(relay, "the public relays"))
	out := newTermOutput(func(b []byte) { a.ssh.emitEvent(eventSSHOutput, base64.StdEncoding.EncodeToString(b)) })
	go func() {
		err := host.AttachLocal(ctx, s.input, out, size, s.resizes)
		out.Flush()
		if errors.Is(err, sshshare.ErrDetached) {
			// the local view left; the shell keeps running for the others
			a.ssh.emitEvent(eventSSHState, sshState{State: "detached"})
			err = host.Wait()
		}
		a.ssh.end(s, err)
	}()
	return s.info, nil
}

// SSHJoin connects the terminal view to someone's shared terminal. The input
// may be the code, the join command croc ssh prints, or its browser link.
func (a *App) SSHJoin(input string, cols, rows int) error {
	settings := a.currentSettings()
	relay, password, err := sshRoute(settings)
	if err != nil {
		return err
	}
	code, linkRelay, linkPassword := parseSSHInput(input)
	if _, err = codephrase.ParseSSH(code); err != nil {
		return err
	}
	if linkRelay != "" {
		relay = linkRelay
	}
	if linkPassword != "" {
		password = linkPassword
	}
	curve := buildCrocOptions(settings, false).Curve
	size := sshshare.WindowSize{Width: cols, Height: rows}
	ctx, cancel := context.WithCancel(withProxySettings(context.Background(), settings))
	s := &sshSession{mode: "join", cancel: cancel, input: newTermInput(), resizes: make(chan sshshare.WindowSize, 1), size: size}
	if err = a.ssh.begin(s); err != nil {
		cancel()
		return err
	}
	out := newTermOutput(func(b []byte) { a.ssh.emitEvent(eventSSHOutput, base64.StdEncoding.EncodeToString(b)) })
	a.ssh.emitEvent(eventSSHState, sshState{State: string(sshshare.JoinStateConnecting)})
	go func() {
		err := sshshare.Join(ctx, sshshare.ClientConfig{
			Code:            code,
			RelayAddress:    relay,
			RelayPassword:   password,
			Curve:           curve,
			Input:           s.input,
			Output:          out,
			ErrorOutput:     out,
			InitialSize:     size,
			Reconnect:       true,
			ReconnectWindow: sshReconnectWindow,
			TransportMode:   sshTransport(settings),
			Resizes:         s.resizes,
			OnEvent: func(e sshshare.JoinEvent) {
				state := sshState{State: string(e.State), Role: string(e.Role), Transport: string(e.Transport), Attempt: e.Attempt, RetryIn: int(e.RetryIn.Round(time.Second) / time.Second)}
				if e.Err != nil {
					state.Error = friendlySSHError(e.Err)
				}
				if e.State == sshshare.JoinStateConnected {
					a.logInfo("ssh", "joined with %s access via %s", e.Role, e.Transport)
					// a reconnected session starts at the initial size
					a.ssh.resendSize(s)
				}
				a.ssh.emitEvent(eventSSHState, state)
			},
			Logf: func(format string, args ...any) { a.logDebug("ssh", format, args...) },
		})
		out.Flush()
		a.ssh.end(s, err)
	}()
	return nil
}

// SSHInput sends keystrokes from the terminal view.
func (a *App) SSHInput(data string) error {
	s := a.ssh.current()
	if s == nil {
		return errors.New("no shared terminal is open")
	}
	return s.input.Send([]byte(data))
}

// SSHResize reports the terminal view's size in character cells.
func (a *App) SSHResize(cols, rows int) {
	if s := a.ssh.current(); s != nil {
		a.ssh.resize(s, sshshare.WindowSize{Width: cols, Height: rows})
	}
}

func (m *sshManager) resendSize(s *sshSession) {
	m.mu.Lock()
	size := s.size
	m.mu.Unlock()
	m.resize(s, size)
}

func (m *sshManager) resize(s *sshSession, size sshshare.WindowSize) {
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	m.mu.Lock()
	s.size = size
	m.mu.Unlock()
	// keep only the latest size
	select {
	case <-s.resizes:
	default:
	}
	select {
	case s.resizes <- size:
	default:
	}
}

// SSHStop ends the session: a host stops sharing for everyone, a guest leaves.
func (a *App) SSHStop() {
	a.ssh.stop()
}

// GetSSHSession describes the open session, if any.
func (a *App) GetSSHSession() SSHSessionInfo {
	s := a.ssh.current()
	if s == nil {
		return SSHSessionInfo{}
	}
	return SSHSessionInfo{Mode: s.mode, Host: s.info}
}

var (
	sshAssignment = regexp.MustCompile(`\b(CROC_SECRET|CROC_RELAY|CROC_PASS)='((?:[^']|'\\'')*)'`)
	sshWindowsArg = regexp.MustCompile(`--(relay|pass) "((?:[^"\\]|\\.)*)"`)
)

// parseSSHInput accepts a bare code, the join command croc ssh prints (POSIX
// or Windows form), or the browser join link.
func parseSSHInput(input string) (code, relay, password string) {
	input = strings.TrimSpace(input)
	if i := strings.Index(input, "#ssh?"); i >= 0 {
		if q, err := url.ParseQuery(input[i+len("#ssh?"):]); err == nil {
			return strings.TrimSpace(q.Get("code")), "", ""
		}
	}
	if matches := sshAssignment.FindAllStringSubmatch(input, -1); len(matches) > 0 {
		for _, m := range matches {
			value := strings.ReplaceAll(m[2], `'\''`, "'")
			switch m[1] {
			case "CROC_SECRET":
				code = value
			case "CROC_RELAY":
				relay = value
			case "CROC_PASS":
				password = value
			}
		}
		return code, relay, password
	}
	if strings.HasPrefix(input, "croc ") && strings.Contains(input, " ssh ") {
		for _, m := range sshWindowsArg.FindAllStringSubmatch(input, -1) {
			value := strings.ReplaceAll(m[2], `\"`, `"`)
			if m[1] == "relay" {
				relay = value
			} else {
				password = value
			}
		}
		return strings.TrimSpace(input[strings.LastIndex(input, " ssh ")+len(" ssh "):]), relay, password
	}
	return input, "", ""
}

func friendlySSHError(err error) string {
	switch {
	case errors.Is(err, tcp.ErrAdmissionLimited):
		return "The relay is rate limiting connections; try again in a moment"
	case strings.Contains(err.Error(), "password mismatch"), strings.Contains(err.Error(), "bad password"):
		return "The relay rejected the connection (password mismatch); check the relay password in Settings"
	}
	return err.Error()
}

// termInput buffers keystrokes so the UI never blocks on a busy session.
type termInput struct {
	data   chan []byte
	done   chan struct{}
	once   sync.Once
	buffer []byte
}

func newTermInput() *termInput {
	return &termInput{data: make(chan []byte, 1024), done: make(chan struct{})}
}

func (t *termInput) Send(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	select {
	case <-t.done:
		return errors.New("the shared terminal has ended")
	default:
	}
	select {
	case t.data <- append([]byte(nil), b...):
		return nil
	default:
		return fmt.Errorf("terminal input is backed up")
	}
}

func (t *termInput) Read(p []byte) (int, error) {
	if len(t.buffer) == 0 {
		select {
		case b := <-t.data:
			t.buffer = b
		case <-t.done:
			return 0, io.EOF
		}
	}
	n := copy(p, t.buffer)
	t.buffer = t.buffer[n:]
	return n, nil
}

func (t *termInput) Close() { t.once.Do(func() { close(t.done) }) }

// termOutput coalesces terminal output into frames for the event bus.
type termOutput struct {
	emitMu sync.Mutex // serializes frames so output stays in order
	mu     sync.Mutex
	buf    []byte
	timer  *time.Timer
	emit   func([]byte)
}

const termFrame = 10 * time.Millisecond

func newTermOutput(emit func([]byte)) *termOutput { return &termOutput{emit: emit} }

func (o *termOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	o.buf = append(o.buf, p...)
	if o.timer == nil {
		o.timer = time.AfterFunc(termFrame, o.Flush)
	}
	o.mu.Unlock()
	return len(p), nil
}

func (o *termOutput) Flush() {
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	o.mu.Lock()
	data := o.buf
	o.buf = nil
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
	o.mu.Unlock()
	if len(data) > 0 {
		o.emit(data)
	}
}
