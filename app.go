package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/denisbrodbeck/machineid"
	crocli "github.com/schollz/croc/v11/src/cli"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/storeclient"
	"github.com/skip2/go-qrcode"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// App is the Wails-bound backend service. All exported methods are callable
// from the frontend via generated bindings.
type App struct {
	tm  *transferManager
	rm  *relayManager
	hm  *historyManager
	lm  *logManager
	ssh *sshManager

	settingsMu sync.Mutex
	settings   Settings
	// settingsNotice reports a problem found while loading settings; it is
	// logged once the logger is wired up
	settingsNotice string

	emitMu sync.Mutex
	emit   func(event string, data interface{})
}

// eventSettings carries the saved Settings after every change, so views that
// hold a copy stay in step.
const eventSettings = "settings:changed"

func NewApp() *App {
	tm := newTransferManager()
	hm := newHistoryManager(historyPath())
	lm := newLogManager(logPath())
	rm := newRelayManager()
	tm.history = hm
	tm.logger = lm
	rm.logger = lm
	settings, notice := loadSettingsReport()
	return &App{
		tm:             tm,
		rm:             rm,
		hm:             hm,
		lm:             lm,
		ssh:            newSSHManager(),
		settings:       settings,
		settingsNotice: notice,
	}
}

// ServiceStartup wires managers to the Wails event bus. File drops are handled
// on the window in main.go.
func (a *App) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	a.wireEmit(func(event string, data interface{}) {
		if app := application.Get(); app != nil {
			app.Event.Emit(event, data)
		}
	})
	a.logInfo("app", "croc-desktop %s started", AppVersion)
	if a.settingsNotice != "" {
		a.logError("settings", "%s", a.settingsNotice)
	}
	if a.hm.loadErr != nil {
		a.logError("history", "history file was unreadable (%v); it was moved aside with a .corrupt suffix", a.hm.loadErr)
	}
	return nil
}

// ServiceShutdown cancels any in-flight transfer and stops a hosted relay.
func (a *App) ServiceShutdown() error {
	a.tm.cancelTransfer()
	a.rm.stop()
	a.ssh.stop()
	return nil
}

// wireEmit publishes frontend events; tests inject a capture sink instead.
func (a *App) wireEmit(emit func(event string, data interface{})) {
	a.emitMu.Lock()
	a.emit = emit
	a.emitMu.Unlock()
	a.tm.setEmit(emit)
	a.lm.setEmit(emit)
	a.rm.setEmit(emit)
	a.ssh.setEmit(emit)
}

// --- dialogs ---

func (a *App) PickFiles() ([]string, error) {
	app := application.Get()
	if app == nil {
		return nil, fmt.Errorf("application not ready")
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(true).
		SetTitle("Choose files to send").
		PromptForMultipleSelection()
}

func (a *App) PickDirectory() (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("application not ready")
	}
	return app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Choose a folder").
		PromptForSingleSelection()
}

// PathsIsDir reports which of the given paths are directories, so the UI can
// show folder icons for them.
func (a *App) PathsIsDir(paths []string) []string {
	var dirs []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			dirs = append(dirs, p)
		}
	}
	return dirs
}

// PathInfo describes a local path for the UI.
type PathInfo struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	IsDir  bool   `json:"isDir"`
	Size   int64  `json:"size"`
}

// StatPaths reports existence, kind and size of each path, in order, so the
// UI can show folder icons and skip previews that are too large.
func (a *App) StatPaths(paths []string) []PathInfo {
	out := make([]PathInfo, 0, len(paths))
	for _, p := range paths {
		info := PathInfo{Path: p}
		if st, err := os.Stat(p); err == nil {
			info.Exists = true
			info.IsDir = st.IsDir()
			if !info.IsDir {
				info.Size = st.Size()
			}
		}
		out = append(out, info)
	}
	return out
}

func (a *App) GetDefaultDownloadDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dl := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dl); err == nil && st.IsDir() {
		return dl, nil
	}
	return home, nil
}

// --- transfers ---

// StartSend begins sending the given files/folders and returns the code
// phrase the recipient should enter.
func (a *App) StartSend(paths []string) (string, error) {
	return a.StartSendWithCode(paths, "")
}

// StartSendWithCode sends with a custom code phrase (croc send --code); an
// empty code is generated like the CLI's.
func (a *App) StartSendWithCode(paths []string, code string) (string, error) {
	if len(paths) == 0 {
		return "", fmt.Errorf("no files selected")
	}
	return a.startSend(paths, "", code, nil)
}

const maxTextTransferBytes = 1 << 20

// StartSendText sends a text snippet; it is wrapped in a temp file, matching
// the CLI's --text behavior.
func (a *App) StartSendText(text string) (string, error) {
	return a.StartSendTextWithCode(text, "")
}

// StartSendTextWithCode sends text with a custom code phrase.
func (a *App) StartSendTextWithCode(text, code string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("no text to send")
	}
	if len(text) > maxTextTransferBytes {
		return "", fmt.Errorf("text exceeds 1 MiB; save it as a file and use Send files")
	}
	f, err := os.CreateTemp("", "croc-stdin-")
	if err != nil {
		return "", err
	}
	if _, err = f.WriteString(text); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	code, err = a.startSend([]string{f.Name()}, text, code, cleanup)
	if err != nil {
		cleanup()
	}
	return code, err
}

// minCodeLength is the CLI's minimum custom code length.
const minCodeLength = 6

func (a *App) startSend(paths []string, sendText, code string, cleanup func()) (string, error) {
	code = strings.TrimSpace(code)
	if code != "" && len(code) < minCodeLength {
		return "", fmt.Errorf("code is too short (must be at least %d characters)", minCodeLength)
	}
	ctx, err := a.tm.tryStart(true)
	if err != nil {
		return "", err
	}
	a.settingsMu.Lock()
	settings := a.settings
	a.settingsMu.Unlock()
	opts := buildCrocOptions(settings, true)
	ctx = withProxySettings(ctx, settings)
	opts.SharedSecret = code
	opts.SendingText = sendText != ""
	opts.VerifySAS = a.tm.verifySAS
	opts.Exclude = crocli.NormalizeExclusions(opts.Exclude)

	var zipped *zippedSend
	fail := func(err error) (string, error) {
		zipped.cleanup()
		a.tm.reset()
		a.logError("transfer", "send failed to start: %s", err)
		return "", err
	}
	if opts.Transport, _, err = croc.ResolveTransportMode(string(opts.Transport)); err != nil {
		return fail(err)
	}
	// Code and relay: the default relays map each code to a relay from the
	// public relay directory, exactly as croc send does.
	generatedPublicCode, err := crocli.PrepareSend(ctx, &opts, settings.Letters)
	if err != nil {
		return fail(fmt.Errorf("could not prepare the code: %w", err))
	}
	// Folders are zipped here rather than by croc, which would write the
	// archive into the (often read-only) working directory.
	if opts.ZipFolder {
		if paths, zipped, err = zipFoldersForSend(ctx, paths, opts.Exclude, opts.ExcludeFile); err != nil {
			return fail(err)
		}
	}
	filesInfo, emptyFolders, totalFolders, err := croc.GetFilesInfoWithExactExclusionsContext(ctx, paths, false, opts.GitIgnore, opts.Exclude, opts.ExcludeFile)
	if err != nil {
		return fail(err)
	}
	filesInfo, emptyFolders, totalFolders = crocli.ApplyExclusions(filesInfo, emptyFolders, totalFolders, opts.Exclude)
	if zipped != nil {
		zipped.markArchives(filesInfo)
	}
	if len(filesInfo) == 0 && len(emptyFolders) == 0 {
		zipped.cleanup()
		a.tm.reset()
		return "", fmt.Errorf("nothing to send")
	}
	var sendFiles []historyFile
	var sendTotalSize int64
	for _, f := range filesInfo {
		sendTotalSize += f.Size
		source := filepath.Join(f.FolderSource, f.Name)
		if zipped != nil {
			source = zipped.originalPath(source)
		}
		sendFiles = append(sendFiles, historyFile{
			Name: filepath.Join(f.FolderRemote, f.Name),
			Path: source,
			Size: f.Size,
		})
	}
	a.tm.setSendInfo(sendFiles, len(filesInfo), sendTotalSize, sendText)
	cr, err := croc.NewCtx(ctx, opts)
	if err != nil {
		return fail(err)
	}
	cr.SetHooks(a.tm.hooks())
	a.tm.setClient(cr)
	command, webURL := cr.ReceiveInstructions()
	a.tm.setShare(shareInfo{Code: opts.SharedSecret, Command: command, WebURL: webURL})
	if opts.SendingText {
		a.logInfo("transfer", "sending text, code %s via %s", redactCode(opts.SharedSecret), describeRoute(opts))
	} else {
		a.logInfo("transfer", "sending %d item(s), code %s via %s", len(paths), redactCode(opts.SharedSecret), describeRoute(opts))
	}
	go func() {
		err := cr.Send(filesInfo, emptyFolders, totalFolders)
		crocli.SendFinished(generatedPublicCode, err)
		zipped.cleanup()
		if cleanup != nil {
			cleanup()
		}
		a.tm.finish(err)
	}()
	return opts.SharedSecret, nil
}

// describeRoute names the relay and transport for the log.
func describeRoute(o croc.Options) string {
	relay := o.RelayAddress
	if relay == "" {
		relay = o.RelayAddress6
	}
	if o.OnlyLocal {
		relay = "local network"
	}
	return fmt.Sprintf("%s (transport %s)", relay, o.Transport)
}

// GetShareInfo returns the receive instructions of the running send.
func (a *App) GetShareInfo() *shareInfo {
	return a.tm.currentShare()
}

// StartReceive connects with the given code phrase, receive link or stored
// transfer token and receives into outDir. Progress and prompts arrive as
// events.
func (a *App) StartReceive(code string, outDir string) error {
	code = strings.TrimSpace(code)
	if storeclient.IsStoredValue(code) {
		return a.startStoredReceive(code, outDir)
	}
	if linkCode, err := crocli.ReceiveLinkCode(code); err != nil {
		return err
	} else if linkCode == "" && len(code) < minCodeLength {
		return fmt.Errorf("code is too short (must be at least %d characters)", minCodeLength)
	}
	absDir, err := a.prepareReceiveDir(outDir)
	if err != nil {
		return err
	}
	ctx, err := a.tm.tryStart(false)
	if err != nil {
		return err
	}
	a.settingsMu.Lock()
	settings := a.settings
	a.settingsMu.Unlock()
	opts := buildCrocOptions(settings, false)
	ctx = withProxySettings(ctx, settings)
	opts.SharedSecret = code
	opts.VerifySAS = a.tm.verifySAS
	if err := checkReceiveLinkProxy(code, settings, opts); err != nil {
		a.tm.reset()
		return err
	}
	// croc resolves every receive path against OutDir. Never chdir: the
	// AppImage's WebKit finds its helper programs relative to the working
	// directory (build/linux/appimage/build-appimage.sh).
	opts.OutDir = absDir

	fail := func(err error) error {
		a.tm.reset()
		a.logError("transfer", "receive failed to start: %s", err)
		return err
	}
	// Receive links and the public relay directory, as croc receive does.
	if err = crocli.PrepareReceive(ctx, &opts); err != nil {
		return fail(err)
	}
	cr, err := croc.NewCtx(ctx, opts)
	if err != nil {
		return fail(err)
	}
	cr.SetHooks(a.tm.hooks())
	a.tm.setClient(cr)
	a.tm.setReceiveDir(absDir)
	a.logInfo("transfer", "receiving with code %s into %s via %s", redactCode(opts.SharedSecret), absDir, describeRoute(opts))
	leftovers := textArtifacts(absDir)
	go func() {
		err := cr.Receive()
		// croc reserves an empty croc-stdin-* file in the receive folder for
		// a text message before asking; it stays behind when the message is
		// declined or the transfer stops before any text arrives
		if cr.Options.SendingText || len(cr.FilesToTransfer) == 0 {
			removeEmptyTextArtifacts(absDir, leftovers)
		}
		a.tm.setReceivedFiles(cr.FilesToTransfer)
		a.tm.finish(err)
	}()
	return nil
}

// checkReceiveLinkProxy refuses a receive link whose relay settings croc
// would fetch from the link's own website: that request does not go through
// the configured proxy and would reveal the user's address to that site.
func checkReceiveLinkProxy(code string, s Settings, opts croc.Options) error {
	if !usesProxy(s) || opts.OnlyLocal || opts.IP != "" || !crocli.UsesPublicRelay(opts) {
		return nil
	}
	if linkCode, err := crocli.ReceiveLinkCode(code); err != nil || linkCode == "" {
		return nil
	}
	u, err := url.Parse(code)
	if err != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	defaultPort := u.Port() == "" || (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80")
	if (host == "getcroc.com" || host == "www.getcroc.com") && defaultPort {
		return nil
	}
	return fmt.Errorf("receive links from %s can't be used through a proxy; enter just the code, or set that site's relay in Settings", u.Host)
}

// redactCode keeps a code phrase out of the logs: the log file outlives the
// transfer and is often attached to bug reports. The first word is kept so
// entries can still be told apart.
func redactCode(code string) string {
	if code == "" {
		return ""
	}
	if i := strings.IndexByte(code, '-'); i > 0 && i <= 8 {
		return code[:i] + "-…"
	}
	return "…"
}

// prepareReceiveDir resolves and creates the receive folder.
func (a *App) prepareReceiveDir(outDir string) (string, error) {
	if outDir == "" {
		var err error
		if outDir, err = a.GetDefaultDownloadDir(); err != nil {
			return "", err
		}
	}
	absDir, err := filepath.Abs(outDir)
	if err != nil {
		return "", err
	}
	return absDir, os.MkdirAll(absDir, 0o755)
}

func (a *App) CancelTransfer() {
	a.logWarn("transfer", "cancel requested")
	a.tm.cancelTransfer()
}

// IsTransferRunning reports whether a transfer is in progress; used by the
// E2E harness to wait for the backend to settle between tests.
func (a *App) IsTransferRunning() bool {
	a.tm.mu.Lock()
	defer a.tm.mu.Unlock()
	return a.tm.running
}

func (a *App) RespondAccept(accept bool) {
	a.tm.respondAccept(accept)
}

func (a *App) RespondOverwrite(overwrite bool) {
	a.tm.respondOverwrite(overwrite)
}

// RespondSAS answers whether both people see the same verification words.
func (a *App) RespondSAS(match bool) {
	a.tm.respondSAS(match)
}

// RespondConfirm answers the Ask prompt to send to a recipient machine.
func (a *App) RespondConfirm(send bool) {
	a.tm.respondConfirm(send)
}

// GetMachineID returns this machine's croc ID, which peers see with --ask.
func (a *App) GetMachineID() string {
	id, err := machineid.ID()
	if err != nil {
		return ""
	}
	return id
}

// GetQrPng returns a base64-encoded PNG QR code for the given text.
func (a *App) GetQrPng(text string) (string, error) {
	png, err := qrcode.Encode(text, qrcode.Medium, 256)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(png), nil
}

// maxPreviewBytes caps how much data GetFileDataURL loads into memory and
// pushes across the bridge; larger files are listed without a preview.
const maxPreviewBytes = 64 << 20 // 64 MiB

// GetFileDataURL reads a local file and returns it as a data: URL so the
// frontend can preview received media without a local file server.
func (a *App) GetFileDataURL(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s is a directory", path)
	}
	if st.Size() > maxPreviewBytes {
		return "", fmt.Errorf("file is too large to preview")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	// extension-based types cover markup/media the sniffer can't identify
	// (e.g. SVG); fall back to sniffing the content otherwise
	mimeType := mime.TypeByExtension(filepath.Ext(path))
	if mimeType == "" {
		mimeType = http.DetectContentType(b)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// --- history ---

// GetHistory returns the recorded transfer history, newest first.
func (a *App) GetHistory() []historyItem {
	return a.hm.list()
}

// ClearHistory removes all recorded history entries.
func (a *App) ClearHistory() {
	a.hm.clear()
}

// --- logs ---

// GetLogs returns the buffered log entries, oldest first.
func (a *App) GetLogs() []logEntry {
	return a.lm.list()
}

// ClearLogs empties the log buffer.
func (a *App) ClearLogs() {
	a.lm.clear()
}

// --- settings ---

func (a *App) GetSettings() Settings {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings
}

// SaveSettings validates and stores the Settings view's options. Saved codes
// are owned by the Receive view (SetSavedCodes) and are kept as they are, so
// a stale copy in one view can never undo the other's changes.
func (a *App) SaveSettings(s Settings) error {
	if err := validateSettings(s); err != nil {
		return err
	}
	a.settingsMu.Lock()
	s.Version = settingsVersion
	s.SavedCodes = a.settings.SavedCodes
	if err := saveSettings(s); err != nil {
		a.settingsMu.Unlock()
		return err
	}
	a.settings = s
	a.settingsMu.Unlock()
	a.logDebug("settings", "settings saved")
	a.emitEvent(eventSettings, s)
	return nil
}

// SetSavedCodes replaces only the remembered receive codes and returns the
// updated settings.
func (a *App) SetSavedCodes(codes []SavedCode) (Settings, error) {
	clean := make([]SavedCode, 0, len(codes))
	seen := map[string]bool{}
	for _, c := range codes {
		c.Code = strings.TrimSpace(c.Code)
		c.Name = strings.TrimSpace(c.Name)
		if c.Code == "" || seen[c.Code] {
			continue
		}
		if c.Name == "" {
			c.Name = c.Code
		}
		seen[c.Code] = true
		clean = append(clean, c)
	}
	a.settingsMu.Lock()
	s := a.settings
	s.SavedCodes = clean
	if err := saveSettings(s); err != nil {
		a.settingsMu.Unlock()
		return Settings{}, err
	}
	a.settings = s
	a.settingsMu.Unlock()
	a.emitEvent(eventSettings, s)
	return s, nil
}

func (a *App) emitEvent(event string, data interface{}) {
	a.emitMu.Lock()
	emit := a.emit
	a.emitMu.Unlock()
	if emit != nil {
		emit(event, data)
	}
}

// --- relay ---

func (a *App) StartRelay(ports []string, password string) error {
	return a.rm.start(ports, password)
}

func (a *App) StopRelay() {
	a.rm.stop()
}

func (a *App) GetRelayState() relayState {
	return a.rm.state()
}
