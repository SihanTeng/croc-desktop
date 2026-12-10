package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	crocli "github.com/schollz/croc/v11/src/cli"
	"github.com/schollz/croc/v11/src/croc"
	storeapi "github.com/schollz/croc/v11/src/store"
	"github.com/schollz/croc/v11/src/storeclient"
	"github.com/schollz/croc/v11/src/storecrypto"
)

// Stored transfers (croc send --store): files are encrypted locally, uploaded
// for a limited lifetime or number of downloads, and received later from a
// browser link or a croc-store-v1 token. Revoke receipts share the CLI's file,
// so either can revoke an upload.

// storedResult is shown after an upload.
type storedResult struct {
	ID         string    `json:"id"`
	BrowserURL string    `json:"browserUrl"`
	Token      string    `json:"token"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Downloads  int       `json:"downloads"`
}

// storeClient builds a stored-transfer client that uses the desktop's proxy
// settings; storeclient's default reads the CLI's process-wide proxy globals.
// A proxy setting that does not parse is an error rather than a silent
// direct connection, which would reveal the user's address.
func storeClient(s Settings) (*storeclient.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxy, err := proxyURL(s.Socks5, "socks5")
	if err != nil {
		return nil, fmt.Errorf("invalid SOCKS5 proxy: %w", err)
	}
	if proxy == nil {
		if proxy, err = proxyURL(s.HttpProxy, "http"); err != nil {
			return nil, fmt.Errorf("invalid HTTP proxy: %w", err)
		}
	}
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	return &storeclient.Client{HTTP: &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("stored-transfer redirects are not allowed")
		},
	}}, nil
}

// storedProgress adapts storeclient progress to the transfer progress event.
func (a *App) storedProgress() storeclient.Callbacks {
	var started sync.Once
	return storeclient.Callbacks{
		Progress: func(p storeclient.Progress) {
			if p.TotalSize == 0 {
				return
			}
			started.Do(func() { a.tm.emitEvent(eventState, "transferring") })
			a.tm.progress.offer(croc.ProgressEvent{
				Filename: p.FileName, BytesDone: p.FileBytes, BytesTotal: p.FileSize,
				FilesDone: p.FileIndex, FilesTotal: p.FileCount,
			})
		},
	}
}

// StartStoredSend encrypts and uploads regular files as a stored transfer.
// The share link and token arrive in a transfer:stored event.
func (a *App) StartStoredSend(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no files selected")
	}
	var files []historyFile
	var total int64
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("stored transfers send regular files only; %s is a folder — zip it first", filepath.Base(p))
		}
		files = append(files, historyFile{Name: filepath.Base(p), Path: p, Size: st.Size()})
		total += st.Size()
	}
	a.settingsMu.Lock()
	settings := a.settings
	a.settingsMu.Unlock()
	downloads := settings.StoreDownloads
	if downloads < 1 {
		downloads = 1
	}
	expiration, err := storeapi.ParseExpiration(orDefault(settings.StoreExpiration, defaultExpiration), false)
	if err != nil {
		return fmt.Errorf("invalid stored-transfer lifetime: %w", err)
	}
	client, err := storeClient(settings)
	if err != nil {
		return err
	}
	ctx, err := a.tm.tryStart(true)
	if err != nil {
		return err
	}
	ctx = withProxySettings(ctx, settings)
	a.tm.setSendInfo(files, len(files), total, "")
	a.tm.emitEvent(eventState, "connecting")
	origin := strings.TrimSpace(orDefault(settings.StoreURL, defaultWebURL))
	a.logInfo("transfer", "uploading %d file(s) as a stored transfer to %s", len(files), origin)
	go func() {
		result, err := client.UploadWithOptions(ctx, origin, paths,
			storeclient.UploadOptions{Downloads: downloads, Expiration: expiration}, a.storedProgress())
		if err == nil {
			err = a.publishStored(result)
		}
		a.tm.finish(err)
	}()
	return nil
}

func (a *App) publishStored(result storeclient.UploadResult) error {
	browserURL, err := result.Share.BrowserURL()
	if err != nil {
		return err
	}
	token, err := result.Share.CLIToken()
	if err != nil {
		return err
	}
	if err = crocli.SaveStoreReceipt(result); err != nil {
		return fmt.Errorf("save stored-transfer revoke receipt: %w", err)
	}
	a.tm.emitEvent(eventStored, storedResult{
		ID: result.Share.ID, BrowserURL: browserURL, Token: token,
		ExpiresAt: result.ExpiresAt, Downloads: result.Downloads,
	})
	return nil
}

// startStoredReceive downloads a stored transfer after the user accepts it,
// asking before replacing existing files like croc's stored receive.
func (a *App) startStoredReceive(value, outDir string) error {
	share, err := storecrypto.ParseShare(value)
	if err != nil {
		return err
	}
	a.settingsMu.Lock()
	settings := a.settings
	a.settingsMu.Unlock()
	client, err := storeClient(settings)
	if err != nil {
		return err
	}
	absDir, err := a.prepareReceiveDir(outDir)
	if err != nil {
		return err
	}
	ctx, err := a.tm.tryStart(false)
	if err != nil {
		return err
	}
	ctx = withProxySettings(ctx, settings)
	a.tm.setReceiveDir(absDir)
	a.tm.emitEvent(eventState, "connecting")
	a.logInfo("transfer", "receiving stored transfer %s into %s", share.ID, absDir)
	go func() {
		a.tm.finish(a.receiveStored(ctx, client, share, absDir, settings.Overwrite))
	}()
	return nil
}

func (a *App) receiveStored(ctx context.Context, client *storeclient.Client, share storecrypto.Share, dir string, overwrite bool) error {
	manifest, expires, err := client.Inspect(ctx, share)
	if err != nil {
		return err
	}
	hooks := a.tm.hooks()
	request := croc.AcceptRequest{SenderID: storedSender(expires)}
	for _, f := range manifest.Files {
		folder, name := path.Split(f.Name)
		request.Files = append(request.Files, croc.FileInfo{Name: name, FolderRemote: strings.TrimSuffix(folder, "/"), Size: f.Size})
		request.TotalSize += f.Size
	}
	if !hooks.OnAcceptRequest(request) {
		return ctx.Err()
	}
	for _, f := range manifest.Files {
		destination := filepath.Join(dir, filepath.FromSlash(f.Name))
		if _, statErr := os.Stat(destination); statErr == nil && !overwrite {
			if !hooks.OnOverwriteRequest(f.Name, 100) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errors.New("stored transfer refused: " + f.Name + " already exists")
			}
		}
	}
	return client.Receive(ctx, share, manifest, dir, a.storedProgress())
}

// storedSender labels a stored offer in the accept prompt.
func storedSender(expires time.Time) string {
	if expires.IsZero() {
		return "stored transfer"
	}
	return "stored transfer, expires " + expires.Local().Format(time.RFC1123)
}

// GetStoredTransfers lists this machine's unexpired uploads that can still
// be revoked (shared with the croc CLI).
func (a *App) GetStoredTransfers() ([]crocli.StoreReceipt, error) {
	return crocli.StoreReceipts()
}

// RevokeStoredTransfer deletes an upload before it is downloaded.
func (a *App) RevokeStoredTransfer(id string) error {
	a.settingsMu.Lock()
	settings := a.settings
	a.settingsMu.Unlock()
	client, err := storeClient(settings)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(withProxySettings(context.Background(), settings), time.Minute)
	defer cancel()
	if err := crocli.RevokeStored(ctx, client, id); err != nil {
		return err
	}
	a.logInfo("transfer", "revoked stored transfer %s", id)
	return nil
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
