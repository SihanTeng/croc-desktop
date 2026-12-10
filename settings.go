package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/pakekey"
	storeapi "github.com/schollz/croc/v11/src/store"
	"github.com/schollz/croc/v11/src/utils"
	"github.com/schollz/pake/v3"
)

// SavedCode is a remembered receive code (favorite), managed from the
// Receive view.
type SavedCode struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// Settings holds the user-configurable options shown in the Settings view.
// It maps onto croc.Options; see buildCrocOptions. Field names follow the
// CLI flags they mirror.
type Settings struct {
	// Version is the settings schema; see migrateSettings.
	Version        int    `json:"version"`
	RelayAddress   string `json:"relayAddress"`
	RelayAddress6  string `json:"relayAddress6"`
	RelayPassword  string `json:"relayPassword"`
	RelayPort      int    `json:"relayPort"`      // --port
	RelayTransfers int    `json:"relayTransfers"` // --transfers
	Pake           string `json:"pake"`           // --pake: auto | pq | spake2
	Curve          string `json:"curve"`          // --curve, used with pake spake2
	HashAlgorithm  string `json:"hashAlgorithm"`
	Transport      string `json:"transport"` // --transport: auto | derp | relay
	OnlyLocal      bool   `json:"onlyLocal"`
	DisableLocal   bool   `json:"disableLocal"`
	NoMultiplexing bool   `json:"noMultiplexing"` // --no-multi
	Multicast      string `json:"multicast"`      // --multicast
	NoCompress     bool   `json:"noCompress"`
	Overwrite      bool   `json:"overwrite"`
	Rename         bool   `json:"rename"`  // --rename
	Confirm        bool   `json:"confirm"` // --confirm: compare verification words
	Ask            bool   `json:"ask"`     // --ask: confirm the recipient's machine
	Letters        bool   `json:"letters"` // --letters codes
	DownloadDir    string `json:"downloadDir"`
	Socks5         string `json:"socks5"`
	HttpProxy      string `json:"httpProxy"`
	ZipFolder      bool   `json:"zipFolder"`
	GitIgnore      bool   `json:"gitIgnore"` // --git
	Exclude        string `json:"exclude"`
	ExcludeFile    string `json:"excludeFile"` // --exclude-file
	ThrottleUpload string `json:"throttleUpload"`
	IP             string `json:"ip"`
	WebURL         string `json:"webUrl"` // --web-url
	// Stored transfers (croc send --store)
	StoreURL        string      `json:"storeUrl"`
	StoreDownloads  int         `json:"storeDownloads"`
	StoreExpiration string      `json:"storeExpiration"`
	Theme           string      `json:"theme"`    // system | light | dark
	Language        string      `json:"language"` // system | <locale>, e.g. en, zh-CN
	SavedCodes      []SavedCode `json:"savedCodes,omitempty"`
}

const (
	settingsVersion   = 2
	defaultWebURL     = "https://getcroc.com"
	defaultMulticast  = "239.255.255.250"
	defaultRelayPort  = 9009
	defaultTransfers  = 4
	defaultExpiration = "1d"
)

var settingsMu sync.Mutex

func defaultSettings() Settings {
	return Settings{
		Version:         settingsVersion,
		RelayAddress:    models.DEFAULT_RELAY,
		RelayAddress6:   models.DEFAULT_RELAY6,
		RelayPassword:   models.DEFAULT_PASSPHRASE,
		RelayPort:       defaultRelayPort,
		RelayTransfers:  defaultTransfers,
		Pake:            string(pakekey.ModeAuto),
		Curve:           pakekey.DefaultCurve,
		HashAlgorithm:   "xxhash",
		Transport:       string(croc.TransportAuto),
		Multicast:       defaultMulticast,
		WebURL:          defaultWebURL,
		StoreURL:        defaultWebURL,
		StoreDownloads:  1,
		StoreExpiration: defaultExpiration,
	}
}

// migrateSettings upgrades a settings file written by an older version.
func migrateSettings(s Settings) Settings {
	if s.Version < 2 {
		// v1 stored the old p256 default for everyone; croc 11.7 defaults to
		// p384 and an explicit curve now selects SPAKE2 over post-quantum.
		if s.Curve == "p256" || s.Curve == "" {
			s.Curve = pakekey.DefaultCurve
		}
		s.Version = 2
	}
	return s
}

func settingsFile() (string, error) {
	dir, err := utils.GetConfigDir(false)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "croc-desktop.json"), nil
}

func loadSettings() Settings {
	s, _ := loadSettingsReport()
	return s
}

// loadSettingsReport loads the settings file and describes anything the user
// should know about it, such as a corrupt file that was set aside.
func loadSettingsReport() (Settings, string) {
	s := defaultSettings()
	f, err := settingsFile()
	if err != nil {
		return s, ""
	}
	source := f
	b, err := os.ReadFile(f)
	fromLegacy := false
	if err != nil {
		// fall back to the pre-rename settings file (croc-gui → croc-desktop)
		source = filepath.Join(filepath.Dir(f), "croc-gui.json")
		if b, err = os.ReadFile(source); err != nil {
			return s, ""
		}
		fromLegacy = true
	}
	// keep defaults for anything missing from the file
	s.Version = 0 // files without a version predate schema 2
	if err = json.Unmarshal(b, &s); err != nil {
		// Never replace an unreadable file with defaults: move it aside so
		// the relay password, proxies and saved codes can be recovered.
		s = defaultSettings()
		backup, mvErr := quarantineCorrupt(source)
		if mvErr != nil {
			return s, fmt.Sprintf("settings file %s is unreadable (%v); using defaults until it is fixed", source, err)
		}
		return s, fmt.Sprintf("settings file was unreadable (%v); it was moved to %s and defaults are in use", err, backup)
	}
	migrated := s.Version < settingsVersion
	s = migrateSettings(s)
	// one-shot migrate: persist under the current name so upgrades keep
	// working without relying on the legacy path forever
	if fromLegacy || migrated {
		_ = saveSettings(s)
	}
	return s, ""
}

// saveSettings writes the settings file atomically and private to the user:
// it holds the relay password, proxy credentials and saved codes.
func saveSettings(s Settings) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	// make sure the config directory exists
	if _, err := utils.GetConfigDir(true); err != nil {
		return err
	}
	f, err := settingsFile()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(f, b, 0o600)
}

// withProxySettings freezes routing for this transfer, including lingering
// cancelled dialers. Never mutate croc's CLI-oriented process-wide globals.
func withProxySettings(ctx context.Context, s Settings) context.Context {
	return comm.WithProxy(ctx, s.Socks5, s.HttpProxy)
}

// throttleRe matches croc's upload-limit syntax: a number with an optional
// k/m/g (kilobytes..gigabytes per second) suffix. croc panics on anything
// else, so invalid values are dropped here instead.
var throttleRe = regexp.MustCompile(`^\d+[kKmMgG]?$`)

func validThrottle(s string) bool {
	return s == "" || throttleRe.MatchString(strings.TrimSpace(s))
}

// splitExclude turns the comma-separated exclude setting into patterns.
func splitExclude(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// validateSettings rejects values croc would refuse or panic on.
func validateSettings(s Settings) error {
	if !validThrottle(s.ThrottleUpload) {
		return fmt.Errorf("invalid upload limit %q — use a number with an optional k/m/g suffix, e.g. 500k or 2m", s.ThrottleUpload)
	}
	mode, err := pakekey.ParseMode(s.Pake)
	if err != nil {
		return err
	}
	if _, err = croc.ParseTransportMode(s.Transport); err != nil {
		return err
	}
	if !s.OnlyLocal && strings.TrimSpace(s.RelayAddress) == "" && strings.TrimSpace(s.RelayAddress6) == "" {
		return fmt.Errorf("set a relay address (IPv4 or IPv6), or turn on Local network only")
	}
	if s.Overwrite && s.Rename {
		return fmt.Errorf("choose either overwrite or rename for existing files")
	}
	if _, err = proxyURL(s.Socks5, "socks5"); err != nil {
		return fmt.Errorf("invalid SOCKS5 proxy: %w", err)
	}
	if _, err = proxyURL(s.HttpProxy, "http"); err != nil {
		return fmt.Errorf("invalid HTTP proxy: %w", err)
	}
	if s.Transport == string(croc.TransportDERP) && usesProxy(s) {
		return fmt.Errorf("the derp transport cannot use a proxy — choose auto or relay")
	}
	if s.Transport == string(croc.TransportDERP) && s.OnlyLocal {
		return fmt.Errorf("the transport must be auto for local-only transfers")
	}
	if mode == pakekey.ModeSPAKE2 && s.Curve != "" && !validCurve(s.Curve) {
		return fmt.Errorf("unsupported curve %q", s.Curve)
	}
	if s.RelayPort < 0 || s.RelayPort > 65535-s.RelayTransfers || s.RelayTransfers < 0 || s.RelayTransfers > 64 {
		return fmt.Errorf("invalid relay ports")
	}
	if s.StoreDownloads < 0 {
		return fmt.Errorf("stored-transfer downloads cannot be negative")
	}
	if s.StoreExpiration != "" {
		if _, err = storeapi.ParseExpiration(s.StoreExpiration, false); err != nil {
			return fmt.Errorf("invalid stored-transfer lifetime: %w", err)
		}
	}
	return nil
}

// proxyURL parses a proxy setting the way croc does: a bare host:port gets
// the default scheme. An empty setting returns nil.
func proxyURL(raw, defaultScheme string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if !strings.Contains(raw, "://") {
		raw = defaultScheme + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("%q has no host", raw)
	}
	switch u.Scheme {
	case "socks5", "socks5h", "http", "https":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", u.Scheme)
	}
	return u, nil
}

func validCurve(curve string) bool {
	for _, c := range pake.AvailableCurves() {
		if c == curve {
			return true
		}
	}
	return false
}

// relayPorts lists the relay's base port and transfer ports, like the CLI's
// --port/--transfers.
func relayPorts(s Settings) []string {
	base, n := s.RelayPort, s.RelayTransfers
	if base == 0 {
		base = defaultRelayPort
	}
	if n == 0 {
		n = defaultTransfers
	}
	ports := make([]string, n+1)
	for i := range ports {
		ports[i] = strconv.Itoa(base + i)
	}
	return ports
}

// usesProxy reports whether transfers must go through a configured proxy.
// Tailcat's DERP data path does not use croc's proxy dialer.
func usesProxy(s Settings) bool {
	return strings.TrimSpace(s.Socks5) != "" || strings.TrimSpace(s.HttpProxy) != ""
}

// buildCrocOptions maps Settings onto croc.Options, mirroring the CLI wiring
// in src/cli/cli.go (send and receive).
func buildCrocOptions(s Settings, isSender bool) croc.Options {
	mode, _ := pakekey.ParseMode(s.Pake)
	curve := s.Curve
	if mode != pakekey.ModeSPAKE2 || curve == "" {
		// the CLI only applies a curve when SPAKE2 is chosen
		curve = pakekey.DefaultCurve
	}
	opts := croc.Options{
		IsSender:         isSender,
		RelayAddress:     s.RelayAddress,
		RelayAddress6:    s.RelayAddress6,
		RelayPorts:       relayPorts(s),
		RelayPassword:    s.RelayPassword,
		Curve:            curve,
		PAKE:             mode,
		HashAlgorithm:    s.HashAlgorithm,
		OnlyLocal:        s.OnlyLocal,
		DisableLocal:     s.DisableLocal,
		NoMultiplexing:   s.NoMultiplexing,
		MulticastAddress: s.Multicast,
		NoCompress:       s.NoCompress,
		Overwrite:        s.Overwrite,
		Rename:           s.Rename,
		Confirm:          s.Confirm,
		ZipFolder:        s.ZipFolder,
		GitIgnore:        s.GitIgnore,
		Exclude:          splitExclude(s.Exclude),
		ExcludeFile:      splitExcludeFile(s.ExcludeFile),
		IP:               s.IP,
		WebOrigin:        s.WebURL,
		NoPrompt:         true,
		DisableClipboard: true,
		NoUpdateCheck:    true,
		Transport:        croc.TransportAuto,
		// Tailcat's data path bypasses croc's proxy dialer, so a configured
		// proxy keeps transfers on the relay like before.
		DisableTailcat: usesProxy(s),
	}
	if isSender {
		opts.Ask = s.Ask
		if t, err := croc.ParseTransportMode(s.Transport); err == nil && !usesProxy(s) {
			opts.Transport = t
		}
	}
	if opts.MulticastAddress == "" {
		opts.MulticastAddress = defaultMulticast
	}
	if validThrottle(s.ThrottleUpload) {
		opts.ThrottleUpload = s.ThrottleUpload
	}
	if opts.RelayPassword == "" {
		opts.RelayPassword = models.DEFAULT_PASSPHRASE
	}
	if opts.HashAlgorithm == "" {
		opts.HashAlgorithm = "xxhash"
	}
	if opts.WebOrigin == "" {
		opts.WebOrigin = defaultWebURL
	}
	// same relay selection logic as the CLI: a custom relay disables the
	// counterpart address of the other IP family. An emptied field is not a
	// custom relay: clearing the IPv4 relay must not also drop the IPv6 one.
	if opts.RelayAddress != models.DEFAULT_RELAY && opts.RelayAddress != "" {
		opts.RelayAddress6 = ""
	} else if opts.RelayAddress6 != models.DEFAULT_RELAY6 && opts.RelayAddress6 != "" {
		opts.RelayAddress = ""
	}
	return opts
}

// splitExcludeFile normalizes --exclude-file paths like the CLI.
func splitExcludeFile(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = utils.NormalizeRelativePath(strings.TrimSpace(p))
		if p != "" && p != "." {
			out = append(out, p)
		}
	}
	return out
}
