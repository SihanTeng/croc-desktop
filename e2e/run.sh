#!/usr/bin/env bash
# Run the browser E2E suite.
#
# - If a Wails server-mode backend already answers at $E2E_APP_URL (default
#   http://localhost:34125; its /health endpoint must return {"status":"ok"}),
#   the tests run against it (transfers go over the public croc relay). The
#   default deliberately differs from the Vite dev port (34115): a dev server
#   or `wails3 dev` gives external browsers no /wails bridge.
#   The global teardown does NOT clear history/logs of such an instance.
# - Otherwise a hermetic sandbox is booted: a local relay, an isolated
#   CROC_CONFIG_DIR, and the app in Wails v3 *server mode* (headless HTTP+WS,
#   no webview/X). This is the mode CI uses.
set -euo pipefail
cd "$(dirname "$0")"

URL="${E2E_APP_URL:-http://localhost:34125}"
export E2E_APP_URL="$URL"
APP_PORT="$(node -e 'process.stdout.write(new URL(process.argv[1]).port || "80")' "$URL")"
RELAY_BASE="${E2E_RELAY_BASE:-29309}"

APP_PID=""
RELAY_PID=""
SANDBOX=""
cleanup() {
  [ -n "$APP_PID" ] && kill "$APP_PID" 2>/dev/null || true
  [ -n "$RELAY_PID" ] && kill "$RELAY_PID" 2>/dev/null || true
  [ -n "$SANDBOX" ] && rm -rf "$SANDBOX" || true
}
trap cleanup EXIT

# A real backend, not just anything listening on the port: Wails server mode
# serves /health itself; a Vite dev server would answer with index.html.
backend_up() {
  curl -sf --max-time 5 "$URL/health" 2>/dev/null | grep -q '"status":"ok"'
}

if backend_up; then
  echo ">> using the running app at $URL (its history/logs are left untouched)"
else
  if curl -s -o /dev/null --max-time 5 "$URL" 2>/dev/null; then
    echo "!! something is listening at $URL but it is not a croc-desktop server-mode backend"
    echo "!! (no /health). Stop it, or point E2E_APP_URL at a free port."
    exit 1
  fi
  echo ">> no app at $URL; booting a sandboxed instance"
  SANDBOX="$(mktemp -d)"
  export E2E_RELAY="127.0.0.1:$RELAY_BASE"
  mkdir -p "$SANDBOX/config"
  # settings file name matches settings.go (croc-desktop.json); the load
  # path still accepts legacy croc-gui.json for upgraded installs
  cat > "$SANDBOX/config/croc-desktop.json" <<JSON
{"relayAddress":"127.0.0.1:$RELAY_BASE","relayPassword":"pass123","disableLocal":true,"hashAlgorithm":"xxhash"}
JSON
  (cd .. && go build -o "$SANDBOX/peers" ./e2e/peers)
  "$SANDBOX/peers" relay "$RELAY_BASE" &
  RELAY_PID=$!
  # the app binary boots in ~1s; give the relay a moment to bind before any
  # test transfer tries to dial it
  echo ">> waiting for the sandbox relay"
  relay_up=0
  for _ in $(seq 1 60); do
    if (echo > "/dev/tcp/127.0.0.1/$RELAY_BASE") 2>/dev/null; then relay_up=1; break; fi
    sleep 1
  done
  [ "$relay_up" = 1 ] || { echo "!! relay never came up"; exit 1; }

  # Wails v3 dev mode has no bridge for external browsers (the webview
  # intercepts /wails natively), so the sandbox runs the app built with
  # -tags server: it serves the embedded frontend plus the /wails HTTP
  # transport (calls) and WebSocket (events) itself. CGO off — no
  # gtk/webkit/wails3 CLI/xvfb needed.
  [ -f ../frontend/dist/index.html ] || {
    echo "!! build the frontend first: npm --prefix frontend ci && npm --prefix frontend run build"
    exit 1
  }
  (cd .. && CGO_ENABLED=0 go build -tags server -o "$SANDBOX/croc-desktop-server" .)
  CROC_CONFIG_DIR="$SANDBOX/config" WAILS_SERVER_PORT="$APP_PORT" \
    "$SANDBOX/croc-desktop-server" &
  APP_PID=$!
  # tells teardown.mjs it may wipe history/logs: this instance is ours
  export E2E_SANDBOX=1

  echo ">> waiting for the app (first build can take a few minutes)"
  for _ in $(seq 1 240); do
    backend_up && break
    sleep 1
  done
  backend_up || { echo "!! app never came up"; exit 1; }
fi

npm ci --no-audit --no-fund
# the bundled browser is only needed when no system Chrome is configured
# (CI); local runs use the system Chrome (see playwright.config.js)
if [ "${CI:-}" = "true" ]; then
  npx playwright install chromium
fi
npx playwright test "$@"
