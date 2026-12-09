package cli

import (
	"context"
	"testing"

	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/models"
	"github.com/schollz/croc/v11/src/publicrelay"
	"github.com/stretchr/testify/require"
)

func desktopDefaults(sender bool) croc.Options {
	return croc.Options{IsSender: sender, RelayAddress: models.DEFAULT_RELAY, RelayAddress6: models.DEFAULT_RELAY6}
}

// A desktop sender and a desktop (or CLI) receiver on the default relays must
// meet on the public relay the code maps to.
func TestDesktopPublicRelayRendezvous(t *testing.T) {
	t.Setenv("CROC_CONFIG_DIR", t.TempDir())
	relays := []string{"relay-a.example:9009", "relay-b.example:9009", "relay-c.example:9009"}
	oldResolve := resolvePublicDirectory
	resolvePublicDirectory = func(context.Context) (publicrelay.Directory, error) {
		return publicrelay.Directory{Addresses: relays}, nil
	}
	t.Cleanup(func() { resolvePublicDirectory = oldResolve })
	// a cached best relay stands in for the latency probe
	require.NoError(t, saveBestPublicRelay(relays[2]))

	for _, letters := range []bool{false, true} {
		send := desktopDefaults(true)
		generated, err := PrepareSend(context.Background(), &send, letters)
		require.NoError(t, err)
		require.True(t, generated)
		require.True(t, send.PublicRelay)
		require.Equal(t, relays[2], send.RelayAddress)
		require.Empty(t, send.RelayAddress6)
		index, err := codephrase.RelayIndex(send.SharedSecret, len(relays))
		require.NoError(t, err)
		require.Equal(t, 2, index, "code %q must name its relay", send.SharedSecret)

		receive := desktopDefaults(false)
		receive.SharedSecret = send.SharedSecret
		require.NoError(t, PrepareReceive(context.Background(), &receive))
		require.Equal(t, send.RelayAddress, receive.RelayAddress)
		require.NotEmpty(t, receive.RelayCandidates)
	}

	// a custom code maps to its own relay on both sides
	custom := desktopDefaults(true)
	custom.SharedSecret = "stylus-timothy-tomorrow"
	generated, err := PrepareSend(context.Background(), &custom, false)
	require.NoError(t, err)
	require.False(t, generated)
	index, err := codephrase.RelayIndex(custom.SharedSecret, len(relays))
	require.NoError(t, err)
	require.Equal(t, relays[index], custom.RelayAddress)
}

func TestDesktopReceiveLinksAndCustomRelays(t *testing.T) {
	t.Setenv("CROC_CONFIG_DIR", t.TempDir())
	oldResolve := resolvePublicDirectory
	resolvePublicDirectory = func(context.Context) (publicrelay.Directory, error) {
		return publicrelay.Directory{Addresses: publicrelay.FallbackRelays()}, nil
	}
	t.Cleanup(func() { resolvePublicDirectory = oldResolve })

	// a getcroc.com link with a relay hint
	o := desktopDefaults(false)
	o.SharedSecret = "https://getcroc.com/?code=stylus-timothy-tomorrow&relay=relay.example:9009"
	require.NoError(t, PrepareReceive(context.Background(), &o))
	require.Equal(t, "stylus-timothy-tomorrow", o.SharedSecret)
	require.Equal(t, "relay.example:9009", o.RelayAddress)

	// a custom relay setting wins over the link, like an explicit --relay
	o = croc.Options{RelayAddress: "mine.example:9009", SharedSecret: "https://getcroc.com/?code=stylus-timothy-tomorrow&relay=relay.example:9009"}
	require.NoError(t, PrepareReceive(context.Background(), &o))
	require.Equal(t, "stylus-timothy-tomorrow", o.SharedSecret)
	require.Equal(t, "mine.example:9009", o.RelayAddress)
	require.False(t, o.PublicRelay)

	// custom relays keep their address for sends too
	s := croc.Options{IsSender: true, RelayAddress: "mine.example:9009"}
	generated, err := PrepareSend(context.Background(), &s, false)
	require.NoError(t, err)
	require.False(t, generated)
	require.NotEmpty(t, s.SharedSecret)
	require.Equal(t, "mine.example:9009", s.RelayAddress)

	code, err := ReceiveLinkCode("https://getcroc.com/?code=stylus-timothy-tomorrow")
	require.NoError(t, err)
	require.Equal(t, "stylus-timothy-tomorrow", code)
	code, err = ReceiveLinkCode("stylus-timothy-tomorrow")
	require.NoError(t, err)
	require.Empty(t, code)
}

func TestDesktopApplyExclusions(t *testing.T) {
	files := []croc.FileInfo{
		{Name: "keep.txt", FolderRemote: "./"},
		{Name: "debug.LOG", FolderRemote: "./"},
		{Name: "x.js", FolderRemote: "node_modules/pkg/"},
	}
	folders := []croc.FileInfo{{FolderRemote: "node_modules/empty/"}, {FolderRemote: "docs/"}}
	kept, keptFolders, total := ApplyExclusions(files, folders, 4, NormalizeExclusions([]string{" .log", "NODE_MODULES", ""}))
	require.Len(t, kept, 1)
	require.Equal(t, "keep.txt", kept[0].Name)
	require.Len(t, keptFolders, 1)
	require.Equal(t, 2, total)
}
