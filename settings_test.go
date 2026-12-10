package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/pakekey"
)

func TestSettingsRoundTrip(t *testing.T) {
	t.Setenv("CROC_CONFIG_DIR", t.TempDir())

	// missing file → defaults
	s := loadSettings()
	if s.RelayAddress != models.DEFAULT_RELAY || s.Curve != pakekey.DefaultCurve || s.Pake != "auto" ||
		s.HashAlgorithm != "xxhash" || s.Version != settingsVersion || s.WebURL != "https://getcroc.com" {
		t.Fatalf("unexpected defaults: %+v", s)
	}

	s.DownloadDir = filepath.Join(t.TempDir(), "dl")
	s.Socks5 = "user:pass@proxy.local:1080"
	s.HttpProxy = "http://proxy.local:8080"
	s.OnlyLocal = true
	if err := saveSettings(s); err != nil {
		t.Fatalf("saveSettings: %v", err)
	}

	got := loadSettings()
	if !reflect.DeepEqual(got, s) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, s)
	}
}

// Upgrades from the pre-rename config file must keep working and migrate
// onto croc-desktop.json so later loads do not depend on the legacy path.
func TestSettingsLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CROC_CONFIG_DIR", dir)

	legacy := filepath.Join(dir, "croc-gui.json")
	if err := os.WriteFile(legacy, []byte(`{"curve":"p384","theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	s := loadSettings()
	if s.Curve != "p384" || s.Theme != "dark" {
		t.Fatalf("legacy settings not loaded: %+v", s)
	}
	// current name should now exist
	current := filepath.Join(dir, "croc-desktop.json")
	if _, err := os.Stat(current); err != nil {
		t.Fatalf("expected migration write to %s: %v", current, err)
	}
	// loading again should not require the legacy file
	_ = os.Remove(legacy)
	s2 := loadSettings()
	if s2.Curve != "p384" || s2.Theme != "dark" {
		t.Fatalf("post-migration load failed: %+v", s2)
	}
}

func TestBuildCrocOptions(t *testing.T) {
	// defaults are filled in when fields are empty
	opts := buildCrocOptions(Settings{}, true)
	if opts.RelayPassword != models.DEFAULT_PASSPHRASE {
		t.Errorf("relay password default: got %q", opts.RelayPassword)
	}
	if opts.Curve != pakekey.DefaultCurve || opts.PAKE != pakekey.ModeAuto || opts.HashAlgorithm != "xxhash" {
		t.Errorf("crypto defaults: got %q / %q", opts.Curve, opts.HashAlgorithm)
	}
	if !opts.IsSender || !opts.NoPrompt || !opts.DisableClipboard {
		t.Errorf("flags not wired: %+v", opts)
	}

	// a custom IPv4 relay disables the default IPv6 counterpart (CLI logic)
	opts = buildCrocOptions(Settings{RelayAddress: "relay.example.com:9009"}, false)
	if opts.RelayAddress6 != "" {
		t.Errorf("custom v4 relay should clear v6, got %q", opts.RelayAddress6)
	}
	if opts.IsSender {
		t.Error("IsSender should be false for receives")
	}

	// a custom IPv6 relay disables the IPv4 one
	opts = buildCrocOptions(Settings{
		RelayAddress:  models.DEFAULT_RELAY,
		RelayAddress6: "relay6.example.com:9009",
	}, false)
	if opts.RelayAddress != "" {
		t.Errorf("custom v6 relay should clear v4, got %q", opts.RelayAddress)
	}
}

func TestProxySettingsBelongToTransfer(t *testing.T) {
	oldSocks, oldHTTP := comm.Socks5Proxy, comm.HttpProxy
	ctx := withProxySettings(context.Background(), Settings{Socks5: "first-transfer://proxy"})
	other := withProxySettings(context.Background(), Settings{Socks5: "second-transfer://proxy"})
	for _, tc := range []struct {
		ctx    context.Context
		scheme string
	}{{ctx, "first-transfer"}, {other, "second-transfer"}, {ctx, "first-transfer"}} {
		_, err := comm.NewConnectionContext(tc.ctx, "unresolvable.invalid:9009")
		if err == nil || !strings.Contains(err.Error(), tc.scheme) {
			t.Fatalf("wrong proxy selected: %v", err)
		}
	}
	if comm.Socks5Proxy != oldSocks || comm.HttpProxy != oldHTTP {
		t.Fatal("per-transfer settings changed process-wide routing")
	}
}

func TestBuildCrocOptionsTransferFlags(t *testing.T) {
	opts := buildCrocOptions(Settings{
		ZipFolder:      true,
		Exclude:        " *.log, node_modules ,,tmp",
		IP:             "10.0.0.1:9009",
		ThrottleUpload: "2m",
	}, true)
	if !opts.ZipFolder {
		t.Error("ZipFolder not mapped")
	}
	if len(opts.Exclude) != 3 || opts.Exclude[0] != "*.log" || opts.Exclude[2] != "tmp" {
		t.Errorf("Exclude not split/trimmed: %+v", opts.Exclude)
	}
	if opts.IP != "10.0.0.1:9009" {
		t.Errorf("IP not mapped: %q", opts.IP)
	}
	if opts.ThrottleUpload != "2m" {
		t.Errorf("ThrottleUpload not mapped: %q", opts.ThrottleUpload)
	}

	// invalid throttle values are dropped rather than panicking inside croc
	opts = buildCrocOptions(Settings{ThrottleUpload: "fast"}, true)
	if opts.ThrottleUpload != "" {
		t.Errorf("invalid throttle should be dropped, got %q", opts.ThrottleUpload)
	}
}

func TestValidThrottle(t *testing.T) {
	for _, ok := range []string{"", "500", "500k", "2M", "1g"} {
		if !validThrottle(ok) {
			t.Errorf("validThrottle(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"fast", "1.5m", "10 kb", "-5k", "k"} {
		if validThrottle(bad) {
			t.Errorf("validThrottle(%q) = true, want false", bad)
		}
	}
}

// Version 1 files stored the old p256 default for everyone; croc 11.7 uses
// p384 and treats an explicit curve as a SPAKE2 choice.
func TestSettingsMigratesV1Curve(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CROC_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "croc-desktop.json"), []byte(`{"curve":"p256","theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadSettings()
	if s.Curve != pakekey.DefaultCurve || s.Version != settingsVersion || s.Theme != "dark" || s.StoreDownloads != 1 {
		t.Fatalf("v1 settings not migrated: %+v", s)
	}
}

func TestBuildCrocOptionsMirrorsCLIFlags(t *testing.T) {
	s := defaultSettings()
	s.Pake, s.Curve = "spake2", "p521"
	s.RelayPort, s.RelayTransfers = 9100, 2
	s.Rename, s.Confirm, s.Ask, s.GitIgnore, s.NoMultiplexing = true, true, true, true, true
	s.ExcludeFile = "build/out.bin, ./node_modules ,"
	s.Transport = "derp"
	opts := buildCrocOptions(s, true)
	if opts.PAKE != pakekey.ModeSPAKE2 || opts.Curve != "p521" {
		t.Errorf("pake/curve = %v/%v", opts.PAKE, opts.Curve)
	}
	if !reflect.DeepEqual(opts.RelayPorts, []string{"9100", "9101", "9102"}) {
		t.Errorf("ports = %v", opts.RelayPorts)
	}
	if !opts.Rename || !opts.Confirm || !opts.Ask || !opts.GitIgnore || !opts.NoMultiplexing || opts.Transport != "derp" {
		t.Errorf("flags not wired: %+v", opts)
	}
	if !reflect.DeepEqual(opts.ExcludeFile, []string{"build/out.bin", "node_modules"}) {
		t.Errorf("exclude-file = %v", opts.ExcludeFile)
	}
	// a curve alone does not opt out of post-quantum key exchange
	s.Pake = "auto"
	if opts = buildCrocOptions(s, false); opts.Curve != pakekey.DefaultCurve || opts.Ask || opts.Transport != "auto" {
		t.Errorf("receiver options: curve %v ask %v transport %v", opts.Curve, opts.Ask, opts.Transport)
	}
}

func TestValidateSettings(t *testing.T) {
	ok := defaultSettings()
	if err := validateSettings(ok); err != nil {
		t.Fatalf("defaults rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Settings){
		"pake":             func(s *Settings) { s.Pake = "rsa" },
		"transport":        func(s *Settings) { s.Transport = "carrier-pigeon" },
		"overwrite+rename": func(s *Settings) { s.Overwrite, s.Rename = true, true },
		"derp+proxy":       func(s *Settings) { s.Transport, s.Socks5 = "derp", "127.0.0.1:1080" },
		"curve":            func(s *Settings) { s.Pake, s.Curve = "spake2", "p999" },
		"expiration":       func(s *Settings) { s.StoreExpiration = "forever" },
		"ports":            func(s *Settings) { s.RelayPort = 70000 },
	} {
		s := defaultSettings()
		mutate(&s)
		if validateSettings(s) == nil {
			t.Errorf("%s: invalid settings accepted", name)
		}
	}
}

func TestCorruptSettingsAreKept(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CROC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "croc-desktop.json")
	if err := os.WriteFile(path, []byte(`{"relayPassword": "secret", `), 0o600); err != nil {
		t.Fatal(err)
	}
	s, notice := loadSettingsReport()
	if notice == "" {
		t.Fatal("a corrupt settings file must be reported")
	}
	if s.RelayAddress != models.DEFAULT_RELAY {
		t.Fatalf("expected defaults, got %+v", s)
	}
	b, err := os.ReadFile(path + ".corrupt")
	if err != nil || !strings.Contains(string(b), "secret") {
		t.Fatalf("corrupt file not preserved: %v %q", err, b)
	}
}

func TestSettingsFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CROC_CONFIG_DIR", dir)
	if err := saveSettings(defaultSettings()); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "croc-desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtimeGOOS() != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode %v, want 0600", st.Mode().Perm())
	}
}

func TestSaveSettingsKeepsSavedCodes(t *testing.T) {
	t.Setenv("CROC_CONFIG_DIR", t.TempDir())
	a := NewApp()
	var events []string
	a.wireEmit(func(event string, _ interface{}) { events = append(events, event) })
	if _, err := a.SetSavedCodes([]SavedCode{{Code: " 1234-a-b-c "}, {Code: "1234-a-b-c"}, {Code: ""}}); err != nil {
		t.Fatal(err)
	}
	if got := a.GetSettings().SavedCodes; len(got) != 1 || got[0].Code != "1234-a-b-c" || got[0].Name != "1234-a-b-c" {
		t.Fatalf("saved codes not cleaned: %+v", got)
	}
	// a stale copy from the Settings view must not undo the saved code
	stale := a.GetSettings()
	stale.SavedCodes = nil
	stale.RelayPassword = "changed"
	if err := a.SaveSettings(stale); err != nil {
		t.Fatal(err)
	}
	got := loadSettings()
	if len(got.SavedCodes) != 1 || got.RelayPassword != "changed" {
		t.Fatalf("save lost data: %+v", got)
	}
	n := 0
	for _, e := range events {
		if e == eventSettings {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("want 2 %s events, got %v", eventSettings, events)
	}
}

func TestValidateProxyAndRelay(t *testing.T) {
	s := defaultSettings()
	s.Socks5 = "socks5://"
	if err := validateSettings(s); err == nil {
		t.Fatal("a proxy without a host must be rejected")
	}
	s.Socks5 = "ftp://proxy:21"
	if err := validateSettings(s); err == nil {
		t.Fatal("an unsupported proxy scheme must be rejected")
	}
	s.Socks5 = "user:pass@proxy.local:1080"
	if err := validateSettings(s); err != nil {
		t.Fatalf("valid proxy rejected: %v", err)
	}
	s = defaultSettings()
	s.RelayAddress, s.RelayAddress6 = "", ""
	if err := validateSettings(s); err == nil {
		t.Fatal("no relay at all must be rejected unless local-only")
	}
	s.OnlyLocal = true
	if err := validateSettings(s); err != nil {
		t.Fatalf("local-only without relay rejected: %v", err)
	}
	if _, err := storeClient(Settings{Socks5: "socks5://"}); err == nil {
		t.Fatal("stored transfers must not connect directly when the proxy is invalid")
	}
}

func TestClearedIPv4RelayKeepsIPv6(t *testing.T) {
	s := defaultSettings()
	s.RelayAddress = ""
	s.RelayAddress6 = "[2001:db8::1]:9009"
	opts := buildCrocOptions(s, true)
	if opts.RelayAddress6 != "[2001:db8::1]:9009" {
		t.Fatalf("IPv6 relay dropped: %+v", opts.RelayAddress6)
	}
}

func runtimeGOOS() string { return runtime.GOOS }
