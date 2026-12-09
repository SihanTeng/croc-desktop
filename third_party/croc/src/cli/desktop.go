package cli

// Embedder API for croc-desktop (not part of upstream croc).
//
// The desktop reuses the CLI's public-relay, code-phrase, receive-link and
// stored-transfer-receipt logic instead of copying it, so desktop and CLI peers
// keep finding each other. Each function follows the matching step of send,
// receive, sendStored or revokeStored; keep them in step when porting upstream.

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/schollz/croc/v11/internal/cli"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/storeclient"
	"github.com/schollz/croc/v11/src/storecrypto"
	"github.com/schollz/croc/v11/src/tcp"
)

// UsesPublicRelay reports whether options use the default relays, which the
// CLI replaces with a relay chosen from the public relay directory.
func UsesPublicRelay(options croc.Options) bool {
	return !options.OnlyLocal &&
		options.IP == "" &&
		options.RelayAddress == models.DEFAULT_RELAY &&
		options.RelayAddress6 == models.DEFAULT_RELAY6
}

// PrepareSend generates the code phrase when SharedSecret is empty and, for
// the default relays, selects the public relay the code maps to, as croc send
// does. generatedPublicCode must be passed to SendFinished.
func PrepareSend(ctx context.Context, options *croc.Options, letters bool) (generatedPublicCode bool, err error) {
	publicRelayMode := UsesPublicRelay(*options)
	var directory struct{ Addresses []string }
	if publicRelayMode {
		resolved, err := resolvePublicDirectory(ctx)
		if err != nil {
			return false, err
		}
		directory.Addresses = resolved.Addresses
	}
	generatedPublicCode = options.SharedSecret == "" && publicRelayMode
	if options.SharedSecret == "" {
		relayIndex := 0
		if publicRelayMode {
			relayIndex, err = selectPublicRelay(ctx, tcp.MeasureServerLatencyContext, directory.Addresses)
			if err != nil {
				return false, err
			}
		}
		options.SharedSecret, err = generateSendCode(letters, relayIndex, publicRelayMode, directory.Addresses)
		if err != nil {
			return false, err
		}
		if publicRelayMode {
			err = assignPublicRelay(options, relayIndex, directory.Addresses)
		}
		return generatedPublicCode, err
	}
	if publicRelayMode {
		err = assignPublicRelayForCode(options, directory.Addresses)
	}
	return false, err
}

// SendFinished forgets a cached public relay that could not be reached.
func SendFinished(generatedPublicCode bool, err error) {
	clearBestPublicRelayOnSendError(generatedPublicCode, err)
}

// PrepareReceive applies a pasted receive link in SharedSecret and selects
// the public relay for the code, as croc receive does. A custom relay or a
// fixed IP takes precedence over the link's relay, like an explicit --relay.
func PrepareReceive(ctx context.Context, options *croc.Options) error {
	options.SharedSecret = strings.TrimSpace(options.SharedSecret)
	if _, _, err := parseReceiveLink(options.SharedSecret); err != nil {
		return err
	}
	set := flag.NewFlagSet("croc-desktop", flag.ContinueOnError)
	set.String("relay", "", "")
	if !UsesPublicRelay(*options) {
		_ = set.Set("relay", options.RelayAddress)
	}
	c := cli.NewContext(nil, set, nil)
	c.Context = ctx
	if err := applyReceiveLink(c, options); err != nil {
		return err
	}
	if !UsesPublicRelay(*options) {
		return nil
	}
	directory, err := resolvePublicDirectory(ctx)
	if err != nil {
		return err
	}
	if err = assignPublicRelayForCode(options, directory.Addresses); err != nil {
		return err
	}
	options.RelayCandidates = directory.Candidates(options.SharedSecret)
	return nil
}

// ReceiveLinkCode returns the code phrase of a receive link, or "" when value
// is not a link.
func ReceiveLinkCode(value string) (string, error) {
	link, code, err := parseReceiveLink(value)
	if err != nil || link == nil {
		return "", err
	}
	return code, nil
}

// StoreReceipt is the sender-only record needed to revoke a stored transfer.
// The desktop shares the CLI's receipt file, so either can revoke.
type StoreReceipt struct {
	ID        string    `json:"id"`
	Origin    string    `json:"origin"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// SaveStoreReceipt records an upload's revoke capability.
func SaveStoreReceipt(result storeclient.UploadResult) error {
	return saveStoreReceipt(storeReceipt{
		ID:          result.Share.ID,
		Origin:      result.Share.Origin,
		UploadToken: result.UploadToken,
		ExpiresAt:   result.ExpiresAt,
	})
}

// StoreReceipts lists unexpired stored transfers that can still be revoked.
func StoreReceipts() ([]StoreReceipt, error) {
	receipts, err := readStoreReceipts()
	if err != nil {
		return nil, err
	}
	out := make([]StoreReceipt, 0, len(receipts))
	for _, r := range receipts {
		out = append(out, StoreReceipt{ID: r.ID, Origin: r.Origin, ExpiresAt: r.ExpiresAt})
	}
	return out, nil
}

// RevokeStored revokes a stored transfer from its local receipt, as
// croc --revoke does. A transfer already gone counts as revoked.
func RevokeStored(ctx context.Context, client *storeclient.Client, id string) error {
	id = strings.TrimSpace(id)
	receipts, err := readStoreReceipts()
	if err != nil {
		return err
	}
	var receipt *storeReceipt
	for i := range receipts {
		if receipts[i].ID == id {
			receipt = &receipts[i]
			break
		}
	}
	if receipt == nil {
		return errors.New("no unexpired local revoke receipt for " + id)
	}
	share := storecrypto.Share{Origin: receipt.Origin, ID: receipt.ID, MasterKey: make([]byte, storecrypto.KeySize)}
	err = client.Revoke(ctx, share, receipt.UploadToken)
	var httpErr *storeclient.HTTPError
	if err != nil && !(errors.As(err, &httpErr) &&
		(httpErr.StatusCode == http.StatusGone || httpErr.StatusCode == http.StatusNotFound)) {
		return err
	}
	return removeStoreReceipt(id)
}

// NormalizeExclusions prepares --exclude substrings like croc send.
func NormalizeExclusions(values []string) []string {
	out := []string{}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ApplyExclusions drops files and empty folders whose remote path contains an
// --exclude substring and recounts folders, as croc send does after
// GetFilesInfo (which applies them only when zipping).
func ApplyExclusions(files, emptyFolders []croc.FileInfo, totalFolders int, exclusions []string) ([]croc.FileInfo, []croc.FileInfo, int) {
	if len(exclusions) == 0 {
		return files, emptyFolders, totalFolders
	}
	excluded := func(f croc.FileInfo) bool {
		for _, exclusion := range exclusions {
			if strings.Contains(path.Join(strings.ToLower(f.FolderRemote), strings.ToLower(f.Name)), exclusion) {
				return true
			}
		}
		return false
	}
	keptFiles, keptFolders := []croc.FileInfo{}, []croc.FileInfo{}
	folders := map[string]bool{}
	for _, f := range files {
		if !excluded(f) {
			keptFiles = append(keptFiles, f)
			folders[f.FolderRemote] = true
		}
	}
	for _, f := range emptyFolders {
		if !excluded(f) {
			keptFolders = append(keptFolders, f)
			folders[f.FolderRemote] = true
		}
	}
	return keptFiles, keptFolders, len(folders)
}

// SSHJoinCommand is the join command croc ssh prints for a code.
func SSHJoinCommand(secret, relay, relayPassword string) string {
	return formatSSHJoinCommand(secret, relay, relayPassword, false)
}

// SSHBrowserURL is the browser join link croc ssh prints for a code.
func SSHBrowserURL(secret string) string {
	return sshBrowserURL(secret)
}
