# Pinned croc engine

This directory contains the `src` and `internal` library trees, module files,
license and third-party notices from **schollz/croc v11.7.2**, commit
`b58e88b7ef34d6cc4549fa431653212916c54988`, plus the repository-root files
that upstream's tests read (`README.md`, `testdata/` and two GitHub workflow
files, which are never run from this nested directory).
The exact module checksums and copied paths are in `UPSTREAM.json`.

Upstream does not expose the acceptance, overwrite and progress callbacks the
desktop requires. The Go module replacement uses this checked-in snapshot so a
clean checkout builds without an unpublished fork or a modified module cache.
The small diff from upstream is reviewable in `../../patches/croc-desktop.patch`.

The patch adds:

- `Hooks` installed before a transfer, for validated acceptance, overwrite/resume,
  send confirmation, state, progress and text delivery.
- A progress metadata snapshot under the existing progress lock, so callbacks
  do not read mutable file metadata from data-worker goroutines.
- Text delivery to a callback instead of stdout. Upstream still validates the
  offer, generates a safe temporary name, reads the payload and owns cleanup.
- `comm.WithProxy`, an immutable per-transfer context setting. Desktop transfers
  do not rewrite the CLI proxy globals while asynchronous dialers are active.
- `Options.DisableTailcat`, set by the desktop to preserve its existing
  LAN/relay/proxy network routing. Unmodified CLI behavior is the default when
  this option is false and no hooks are installed.
- A 30-second client deadline on relay authentication and room admission
  (`tcp.ErrRelayHandshakeTimeout`). Upstream waits up to three hours for a relay
  that accepts TCP but never replies, such as a dead relay reached through a
  fake-IP proxy (Clash, Surge) that completes every connect.
- A warm-up launch in upstream's `TestExecutableVersion`, whose 5s limit
  otherwise includes a new executable's first-launch cost under a full run.
- `src/cli/desktop.go`, an embedder API over private CLI flow: code and relay
  preparation (`PrepareSend`, `PrepareReceive`, `SendFinished`), receive links
  (`ReceiveLinkCode`), exclusions (`NormalizeExclusions`, `ApplyExclusions`),
  stored-transfer receipts and revocation, and `croc ssh` join strings. It
  mirrors `cli.go` step by step, so it is the part most likely to drift: re-read
  the CLI's send/receive/ssh paths on every update and keep
  `cli_parity_test.go` and the official-CLI interop tests green.
- `Client.ReceiveInstructions`, the receive command and web link `croc send`
  prints, for the desktop's share panel.
- `sshshare`: a `Resizes` channel for the embedded terminal's window size, and
  closing the host cleanly when its PTY closes.

## Known issues in the pinned engine

These are reported here rather than patched; the desktop works around them
where it can.

- `hookPrompt` ignores `Question.Required` and the prompt context. The desktop
  always installs every prompt hook, so offers are never auto-answered, but a
  hook-less embedder with `NoPrompt` would read stdin. Desktop: hooks are set
  before every transfer (covered by `TestDeclineTransfer`).
- Progress callbacks fire per chunk from every worker, unthrottled, and
  `emitBundleProgress` calls the hook while holding the bundle lock. Desktop:
  `progress.go` throttles to 10 updates a second without blocking.
- `progressMetadata` labels the one-byte progress of empty files and folders
  with the current file's name and size.
- `AcceptRequest.Files` includes files croc will skip (absolute symlink
  targets); their skip reason is unexported, so the accept prompt lists them.
- A declined or interrupted text message leaves its empty reserved
  `croc-stdin-*` file in the receive folder. Desktop: removed after the receive.
- Receive links from sites other than getcroc.com fetch `/config.js` with a
  plain HTTP client that ignores the configured proxy. Desktop: such links are
  refused while a proxy is set.
- `tcp.relayHandshakeTimeout` is a mutable package variable that tests change;
  parallel tests could race on it.
- Test-only race in `src/comm`: `TestComm` leaves its listener goroutine
  running, and `TestDirectoryTXTUsesSOCKSProxyWithoutLocalDNS` then replaces
  `net.DefaultResolver`, which that goroutine reads (about one run in three
  under `-race`). CI runs that test in its own process.

Receive-path, archive, hash, handshake and overwrite validation are retained.
Callbacks run after validation and do not bypass the overwrite eligibility gate.

## Verify and update

From the desktop repository root:

```sh
python3 scripts/check-croc-source.py
```

This downloads the exact upstream module through Go's checksum verification and
compares every included file with the reviewed patch. CI runs this check and the
upstream receive/security regression tests; nested-module tests are not included
automatically in the desktop's `go test ./...`. The full upstream suite also
passes from this directory with `go test ./...` (about four minutes).

For an engine update, update the root requirement and `UPSTREAM.json`, copy the
listed paths from the checksum-verified module, and port the existing patch.
Review all upstream changes around acceptance, file creation, progress and text
cleanup before regenerating the patch with `--write-patch`. Run desktop unit,
race, browser and official-CLI interoperability tests, plus the upstream security
tests. Keep the upstream license and notices. A future upstream callback API can
replace this snapshot with the official module directly.
