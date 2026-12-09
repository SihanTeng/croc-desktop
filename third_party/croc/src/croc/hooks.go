package croc

import (
	"context"
	"path"
	"strings"

	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/pakekey"
	"github.com/schollz/croc/v11/src/receivefs"
	"github.com/schollz/croc/v11/src/utils"
	"github.com/schollz/progressbar/v3"
)

// Hooks bridges an embedded client to a GUI. Install before Send or Receive;
// callbacks may run on transfer goroutines. Nil callbacks retain CLI behavior.
// Receive metadata is validated before any acceptance callback is invoked.
// The question callbacks are answered through upstream's Options.Prompt.
type Hooks struct {
	OnProgress          func(ProgressEvent)
	OnStateChange       func(string)
	OnAcceptRequest     func(AcceptRequest) bool
	OnOverwriteRequest  func(path string, resumePct float64) bool
	OnConfirmSendToPeer func(machineID string) bool
	// OnText receives the validated text instead of printing it to stdout.
	// Croc still owns and removes the temporary receive file.
	OnText func(string)
}

type ProgressEvent struct {
	Filename   string `json:"filename"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	FilesDone  int    `json:"filesDone"`
	FilesTotal int    `json:"filesTotal"`
}

type AcceptRequest struct {
	Files        []FileInfo
	TotalSize    int64
	TotalFolders int
	SenderID     string
	IsText       bool
}

// SetHooks installs h. Unless the caller set Options.Prompt itself, croc's
// yes/no questions are routed to the accept, overwrite and send callbacks.
func (c *Client) SetHooks(h *Hooks) {
	c.hooks = h
	if h != nil && c.Options.Prompt == nil &&
		(h.OnAcceptRequest != nil || h.OnOverwriteRequest != nil || h.OnConfirmSendToPeer != nil) {
		c.Options.Prompt = c.hookPrompt
	}
}

func (c *Client) hookPrompt(ctx context.Context, q Question) (bool, error) {
	h := c.hooks
	switch q.Kind {
	case QuestionAccept:
		if h == nil || h.OnAcceptRequest == nil {
			return terminalAnswer(ctx, true)
		}
		var total int64
		for _, f := range q.Files {
			if f.skipReason == nil {
				total += f.Size
			}
		}
		accepted := h.OnAcceptRequest(AcceptRequest{
			Files: q.Files, TotalSize: total, TotalFolders: c.TotalNumberFolders,
			SenderID: q.Name, IsText: c.Options.SendingText,
		})
		return accepted, ctx.Err()
	case QuestionSend:
		if h == nil || h.OnConfirmSendToPeer == nil {
			return terminalAnswer(ctx, true)
		}
		return h.OnConfirmSendToPeer(q.Name), ctx.Err()
	case QuestionOverwrite:
		// Non-empty folders and zip members; files ask through
		// hookReceiveOverwrite with their resume percentage.
		if h == nil || h.OnOverwriteRequest == nil {
			return terminalAnswer(ctx, false)
		}
		return h.OnOverwriteRequest(q.Name, 100), ctx.Err()
	}
	return false, nil
}

// terminalAnswer reads stdin like the CLI when a callback is not installed.
func terminalAnswer(ctx context.Context, defaultYes bool) (bool, error) {
	choice, err := utils.GetInputContext(ctx, "")
	if err != nil {
		return false, err
	}
	choice = strings.ToLower(strings.TrimSpace(choice))
	return choice == "y" || choice == "yes" || (defaultYes && choice == ""), nil
}

func (c *Client) emitState(state string) {
	if c.hooks != nil && c.hooks.OnStateChange != nil {
		c.hooks.OnStateChange(state)
	}
}

// Snapshot metadata when the control loop installs a bar. Data workers must
// not read the control loop's mutable file index or completion map.
func (c *Client) progressMetadata() ProgressEvent {
	event := ProgressEvent{FilesDone: c.FilesToTransferCurrentNum, FilesTotal: len(c.FilesToTransfer)}
	if i := c.FilesToTransferCurrentNum; i >= 0 && i < len(c.FilesToTransfer) {
		event.Filename = c.FilesToTransfer[i].Name
		event.BytesTotal = c.FilesToTransfer[i].Size
	}
	return event
}

func (c *Client) emitProgress(bar *progressbar.ProgressBar) {
	if c.hooks == nil || c.hooks.OnProgress == nil || bar == nil {
		return
	}
	c.barMu.RLock()
	event, current := c.guiProgress, c.bar == bar
	c.barMu.RUnlock()
	if !current {
		return
	}
	event.BytesDone = int64(bar.State().CurrentBytes)
	c.hooks.OnProgress(event)
}

// hookReceiveOverwrite asks the GUI about an existing destination file,
// reporting how much of it a resume would keep. handled is false without hooks.
func (c *Client) hookReceiveOverwrite(ctx context.Context, root *receivefs.Root, fileInfo FileInfo, resumable bool) (accepted, handled bool, err error) {
	if c.hooks == nil || c.hooks.OnOverwriteRequest == nil {
		return false, false, nil
	}
	percent := float64(100)
	destination := path.Join(fileInfo.FolderRemote, fileInfo.Name)
	if resumable {
		var missing []int64 // nil counts every chunk as missing
		if existing, openErr := root.Open(destination); openErr == nil {
			missing = utils.MissingChunksFile(existing, fileInfo.Size, models.TCP_BUFFER_SIZE/2)
			existing.Close()
		}
		missingBytes := utils.ChunkRangesBytes(missing, fileInfo.Size, models.TCP_BUFFER_SIZE/2)
		percent = 100 - float64(missingBytes)/float64(fileInfo.Size)*100
	}
	accepted = c.hooks.OnOverwriteRequest(destination, percent)
	return accepted, true, ctx.Err()
}

// emitBundleProgress reports a file inside a negotiated bundle, which has no
// per-file progress bar of its own.
func (c *Client) emitBundleProgress(index int, done, size int64) {
	if c.hooks == nil || c.hooks.OnProgress == nil {
		return
	}
	c.hooks.OnProgress(ProgressEvent{
		Filename: c.FilesToTransfer[index].Name, BytesDone: done, BytesTotal: size,
		FilesDone: index, FilesTotal: len(c.FilesToTransfer),
	})
}

// textReceiveName reserves the received text's random name in the receive
// folder. utils.RandomFileName creates it in the process working directory,
// which ignores Options.OutDir and is often read-only for a desktop app.
func (c *Client) textReceiveName() (string, error) {
	if c.Options.OutDir == "" {
		return utils.RandomFileName()
	}
	root, err := c.receiveFilesystem()
	if err != nil {
		return "", err
	}
	f, name, err := root.CreateTemp(".", "croc-stdin-", 0o600)
	if err != nil {
		return "", err
	}
	_ = f.Close()
	return path.Base(name), nil
}

// ReceiveInstructions returns what croc send prints for the recipient: the
// receive command and the web receive link ("" for DERP-only transfers).
// Call after the options are final.
func (c *Client) ReceiveInstructions() (command, webURL string) {
	b := &strings.Builder{}
	if !c.Options.PublicRelay && c.Options.RelayAddress != models.DEFAULT_RELAY && !c.Options.OnlyLocal {
		b.WriteString("--relay " + shellQuote(c.Options.RelayAddress) + " ")
	}
	if c.Options.RelayPassword != models.DEFAULT_PASSPHRASE {
		b.WriteString("--pass " + shellQuote(c.Options.RelayPassword) + " ")
	}
	if c.Options.PAKE == pakekey.ModePQ {
		b.WriteString("--pake pq ")
	}
	if c.Options.Transport != TransportDERP {
		relayHint := c.Options.RelayAddress
		if c.Options.PublicRelay {
			relayHint = ""
		}
		webURL = webReceiveURL(c.Options.WebOrigin, c.Options.SharedSecret, relayHint)
		if c.Options.PAKE == pakekey.ModePQ {
			webURL += "&pake=pq"
		}
	}
	return "croc " + b.String() + shellQuote(c.Options.SharedSecret), webURL
}
