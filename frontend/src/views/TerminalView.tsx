import { useCallback, useEffect, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import {
  App as Backend,
  SSHEnded,
  SSHHostInfo,
  SSHInvite,
  SSHParticipants,
  SSHState,
  copyToClipboard,
  onEvent,
} from "../api";
import { formatExpiry } from "../components/CodeDisplay";
import { useT } from "../i18n";

type Phase = "idle" | "starting" | "active" | "ended";

function errMsg(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function decode(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

// TerminalView hosts or joins a croc ssh shared terminal.
export default function TerminalView() {
  const t = useT();
  const [phase, setPhase] = useState<Phase>("idle");
  const [mode, setMode] = useState<"host" | "join" | null>(null);
  const [host, setHost] = useState<SSHHostInfo | null>(null);
  const [state, setState] = useState<SSHState | null>(null);
  const [attached, setAttached] = useState(0);
  const [ended, setEnded] = useState<SSHEnded | null>(null);
  const [joinInput, setJoinInput] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [canHost, setCanHost] = useState(true);
  const boxRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);

  // one terminal for the view's lifetime; sessions reuse it
  useEffect(() => {
    const term = new Terminal({
      cursorBlink: true,
      // prompt themes often use Powerline/Nerd Font glyphs
      fontFamily:
        "'JetBrains Mono', 'MesloLGS NF', 'Symbols Nerd Font Mono', ui-monospace, Menlo, Consolas, monospace",
      fontSize: 13,
      scrollback: 5000,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    if (boxRef.current) term.open(boxRef.current);
    termRef.current = term;
    fitRef.current = fit;
    const input = term.onData((data) => {
      Backend.SSHInput(data).catch(() => {});
    });
    const resize = term.onResize(({ cols, rows }) => {
      Backend.SSHResize(cols, rows).catch(() => {});
    });
    // refit whenever the panel becomes visible or changes size
    const observer = new ResizeObserver(() => {
      if (boxRef.current && boxRef.current.offsetParent !== null) {
        try {
          fit.fit();
        } catch {
          /* not measurable yet */
        }
      }
    });
    if (boxRef.current) observer.observe(boxRef.current);
    const offs = [
      onEvent<string>("ssh:output", (b64) => term.write(decode(b64))),
      onEvent<SSHState>("ssh:state", setState),
      onEvent<SSHParticipants>("ssh:participants", (p) => setAttached(p.attachments)),
      onEvent<SSHEnded>("ssh:ended", (e) => {
        setEnded(e);
        setPhase("ended");
      }),
    ];
    // restore after a reload of the page
    Backend.GetSSHSession()
      .then((s) => {
        if (s?.mode) {
          setMode(s.mode);
          setHost(s.host ?? null);
          setPhase("active");
        }
      })
      .catch(() => {});
    Backend.SSHHostSupported()
      .then(setCanHost)
      .catch(() => {});
    return () => {
      offs.forEach((off) => off());
      observer.disconnect();
      input.dispose();
      resize.dispose();
      term.dispose();
    };
  }, []);

  // measure the (now visible) terminal and return its size in cells
  const measure = useCallback((): { cols: number; rows: number } => {
    const term = termRef.current;
    try {
      fitRef.current?.fit();
    } catch {
      /* keep the default size */
    }
    return { cols: term?.cols ?? 80, rows: term?.rows ?? 24 };
  }, []);

  const begin = (next: "host" | "join") => {
    termRef.current?.reset();
    setError(null);
    setEnded(null);
    setState(null);
    setAttached(0);
    setHost(null);
    setMode(next);
    setPhase("starting");
  };

  // start once the panel has rendered, so the terminal can be measured
  useEffect(() => {
    if (phase !== "starting" || !mode) return;
    let live = true;
    const frame = requestAnimationFrame(async () => {
      const { cols, rows } = measure();
      try {
        if (mode === "host") {
          const info = await Backend.SSHHost(cols, rows);
          if (live) setHost(info);
        } else {
          await Backend.SSHJoin(joinInput, cols, rows);
        }
        if (live) {
          setPhase("active");
          termRef.current?.focus();
        }
      } catch (e) {
        if (live) {
          setError(errMsg(e));
          setPhase("idle");
          setMode(null);
        }
      }
    });
    return () => {
      live = false;
      cancelAnimationFrame(frame);
    };
  }, [phase, mode, joinInput, measure]);

  const close = () => {
    termRef.current?.reset();
    setPhase("idle");
    setMode(null);
    setHost(null);
    setEnded(null);
  };

  const showTerminal = phase !== "idle";

  return (
    <div className="view">
      <h2 className="view-title">{t("terminal.title")}</h2>

      {phase === "idle" && (
        <>
          <section className="card terminal-card">
            <h3 className="settings-section-title">{t("terminal.hostTitle")}</h3>
            <p className="hint">{t("terminal.hostHint")}</p>
            {canHost ? (
              <button className="btn btn-primary" onClick={() => begin("host")}>
                {t("terminal.host")}
              </button>
            ) : (
              <p className="hint">{t("terminal.hostUnsupported")}</p>
            )}
          </section>
          <section className="card terminal-card">
            <h3 className="settings-section-title">{t("terminal.joinTitle")}</h3>
            <div className="input-row">
              <input
                className="input terminal-join-input"
                placeholder={t("terminal.joinPlaceholder")}
                value={joinInput}
                onChange={(e) => setJoinInput(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && joinInput.trim() && begin("join")}
                spellCheck={false}
                autoComplete="off"
              />
              <button
                className="btn btn-primary"
                disabled={!joinInput.trim()}
                onClick={() => begin("join")}
              >
                {t("terminal.join")}
              </button>
            </div>
          </section>
          {error && <p className="error-text">{error}</p>}
        </>
      )}

      {phase !== "idle" && mode === "host" && host && (
        <div className="code-display terminal-invites">
          <Invite label={t("terminal.readWrite")} invite={host.readWrite} />
          <Invite label={t("terminal.readOnly")} invite={host.readOnly} />
          <p className="hint">
            {t("terminal.expires", { date: formatExpiry(host.expiresAt) })} ·{" "}
            {t("terminal.participants", { n: attached })}
          </p>
          <p className="hint">{t("terminal.warning")}</p>
        </div>
      )}

      {phase !== "idle" && (
        <div className="terminal-status">
          <span className="status">
            {phase === "ended"
              ? ended?.error || t(ended?.detached ? "terminal.endedDetached" : "terminal.ended")
              : mode === "join"
                ? describeState(t, state)
                : state?.state === "detached"
                  ? t("terminal.state.detached")
                  : t("terminal.sharing")}
          </span>
          {phase === "ended" ? (
            <button className="btn btn-ghost btn-sm" onClick={close}>
              {t("terminal.close")}
            </button>
          ) : (
            <button
              className="btn btn-ghost btn-sm"
              onClick={() => Backend.SSHStop().catch(() => {})}
            >
              {mode === "host" ? t("terminal.stop") : t("terminal.leave")}
            </button>
          )}
        </div>
      )}

      <div
        className={`terminal-box ${showTerminal ? "" : "hidden"}`}
        ref={boxRef}
        onClick={() => termRef.current?.focus()}
      />
    </div>
  );
}

function describeState(t: ReturnType<typeof useT>, state: SSHState | null): string {
  if (!state || state.state === "connecting") return t("terminal.state.connecting");
  if (state.state === "connected") {
    return t("terminal.state.connected", {
      role: t(state.role === "read-only" ? "terminal.readOnly" : "terminal.readWrite"),
    });
  }
  if (state.state === "reconnecting") {
    return state.retryInSeconds
      ? t("terminal.state.retrying", { n: state.retryInSeconds, attempt: state.attempt ?? 1 })
      : t("terminal.state.reconnecting");
  }
  return state.error || t("terminal.state.disconnected");
}

function Invite({ label, invite }: { label: string; invite: SSHInvite }) {
  const t = useT();
  const [copied, setCopied] = useState<string | null>(null);
  const copy = async (what: string, text: string) => {
    await copyToClipboard(text);
    setCopied(what);
    setTimeout(() => setCopied(null), 1500);
  };
  return (
    <div className="terminal-invite">
      <span className="field-label">{label}</span>
      <code className="code-command break-all">{invite.command}</code>
      <div className="btn-row">
        <button className="btn btn-ghost-dark btn-sm" onClick={() => copy("code", invite.code)}>
          {copied === "code" ? t("code.copied") : t("code.copy")}
        </button>
        <button
          className="btn btn-ghost-dark btn-sm"
          onClick={() => copy("command", invite.command)}
        >
          {copied === "command" ? t("code.copied") : t("code.copyCommand")}
        </button>
        <button
          className="btn btn-ghost-dark btn-sm"
          onClick={() => copy("link", invite.browserUrl)}
        >
          {copied === "link" ? t("code.copied") : t("code.copyLink")}
        </button>
      </div>
    </div>
  );
}
