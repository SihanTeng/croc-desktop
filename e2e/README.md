# Browser E2E tests

End-to-end tests that drive the real app UI in Chromium while throwaway croc
peers (`peers/`) play the other end of each transfer. Specs call
`window.go.main.App` / `window.runtime`, which the frontend exposes as a thin
compatibility bridge over v3 bindings.

## Run

```sh
./run.sh           # from this directory
```

- If a croc-desktop **server-mode** backend already answers at
  `$E2E_APP_URL` (default http://localhost:34125 — deliberately not the Vite
  dev port 34115), the tests use it and transfers go over the public croc
  relay (internet required). `run.sh` checks the backend's `/health`
  endpoint, so a Vite dev server or `wails3 dev` on that port is rejected
  (the webview intercepts `/wails/*` natively there, so an external browser's
  bound calls never reach the backend).
- Otherwise `run.sh` boots a hermetic sandbox: a local relay (`peers relay`),
  an isolated `CROC_CONFIG_DIR`, and the app built with `-tags server`
  (Wails v3 server mode — headless HTTP+WS, no webview/xvfb). This is the
  mode CI uses.

Tests are serialized (one transfer at a time). Fixtures (`.e2e-tmp/`) are
always deleted. The global teardown clears history/logs **only** for the
sandbox instance `run.sh` started (`E2E_SANDBOX=1`); an already-running app is
never wiped, so its history may keep entries the tests created.

## Layout

- `peers/` — Go test peers: `send`, `recv` (auto-accept), `relay`
- `*.spec.js` — playwright suites (send text, custom code and stored mode,
  receive file, decline, Esc cancel, history & logs)
- `helpers.mjs` — page reset, peer spawning, fixtures, unique code phrases
