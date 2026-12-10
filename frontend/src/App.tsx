import { useEffect, useState } from "react";
import { App as Backend } from "./api";
import { warn } from "./errors";
import { useSettings } from "./settingsStore";
import { isLive } from "./transferState";
import { useTransfer } from "./useTransfer";
import { applyTheme } from "./theme";
import { setLanguage, useT } from "./i18n";
import SendView from "./views/SendView";
import ReceiveView from "./views/ReceiveView";
import HistoryView from "./views/HistoryView";
import LogsView from "./views/LogsView";
import RelayView from "./views/RelayView";
import TerminalView from "./views/TerminalView";
import SettingsView from "./views/SettingsView";
import { AcceptModal, ConfirmSendModal, OverwriteModal, SASModal } from "./components/Modals";
import Logo from "./components/Logo";

type Tab = "send" | "receive" | "terminal" | "history" | "logs" | "relay" | "settings";

const tabs: { id: Tab; labelKey: string; icon: string }[] = [
  { id: "send", labelKey: "app.send", icon: "send" },
  { id: "receive", labelKey: "app.receive", icon: "receive" },
  { id: "terminal", labelKey: "app.terminal", icon: "terminal" },
  { id: "history", labelKey: "app.history", icon: "history" },
  { id: "logs", labelKey: "app.logs", icon: "logs" },
  { id: "relay", labelKey: "app.relay", icon: "relay" },
  { id: "settings", labelKey: "app.settings", icon: "settings" },
];

function TabIcon({ name }: { name: string }) {
  // Compact monoline glyphs for the mobile bottom bar (24×24 viewBox).
  const common = {
    width: 22,
    height: 22,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.75,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true as const,
  };
  switch (name) {
    case "send":
      return (
        <svg {...common}>
          <path d="M12 19V5" />
          <path d="M5 12l7-7 7 7" />
        </svg>
      );
    case "receive":
      return (
        <svg {...common}>
          <path d="M12 5v14" />
          <path d="M19 12l-7 7-7-7" />
        </svg>
      );
    case "terminal":
      return (
        <svg {...common}>
          <rect x="3" y="5" width="18" height="14" rx="2" />
          <path d="M7 10l3 2-3 2" />
          <path d="M12 15h5" />
        </svg>
      );
    case "history":
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="8" />
          <path d="M12 8v4l3 2" />
        </svg>
      );
    case "logs":
      return (
        <svg {...common}>
          <path d="M8 6h12" />
          <path d="M8 12h12" />
          <path d="M8 18h12" />
          <path d="M4 6h.01" />
          <path d="M4 12h.01" />
          <path d="M4 18h.01" />
        </svg>
      );
    case "relay":
      return (
        <svg {...common}>
          <circle cx="6" cy="12" r="2.5" />
          <circle cx="18" cy="6" r="2.5" />
          <circle cx="18" cy="18" r="2.5" />
          <path d="M8.2 11l7.3-4" />
          <path d="M8.2 13l7.3 4" />
        </svg>
      );
    case "settings":
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="3" />
          <path d="M12 3v2.2M12 18.8V21M4.9 6.5l1.6 1.6M17.5 15.9l1.6 1.6M3 12h2.2M18.8 12H21M4.9 17.5l1.6-1.6M17.5 8.1l1.6-1.6" />
        </svg>
      );
    default:
      return null;
  }
}

/** typing into a field must never trigger app shortcuts */
function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

export default function App() {
  const [tab, setTab] = useState<Tab>("send");
  const [crocVersion, setCrocVersion] = useState("");
  const transfer = useTransfer();
  const settings = useSettings();
  const t = useT();

  // apply the saved theme and language, and follow later changes
  const theme = settings?.theme;
  const language = settings?.language;
  useEffect(() => {
    if (theme !== undefined) applyTheme(theme);
  }, [theme]);
  useEffect(() => {
    if (language !== undefined) setLanguage(language);
  }, [language]);

  useEffect(() => {
    Backend.GetAppInfo()
      .then((info) => setCrocVersion(info.crocVersion))
      .catch(warn("app info"));
  }, []);

  // Esc cancels an in-flight transfer from anywhere in the app — but not
  // while typing (IME composition or any editable field), and not when an
  // overlay (prompt modal, camera scanner) is open: those own the key.
  const { phase, starting, cancel } = transfer;
  useEffect(() => {
    if (!starting && !isLive(phase)) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || e.defaultPrevented) return;
      if (isEditable(e.target)) return;
      if (document.querySelector('[aria-modal="true"]')) return;
      cancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [phase, starting, cancel]);

  const respond = (what: string, call: () => Promise<void>) => {
    call().catch(warn(what));
  };

  const navButtons = tabs.map((item) => (
    <button
      key={item.id}
      type="button"
      className={`rail-item ${tab === item.id ? "rail-item-active" : ""}`}
      onClick={() => setTab(item.id)}
      aria-current={tab === item.id ? "page" : undefined}
    >
      <span className="rail-indicator" aria-hidden="true" />
      <span className="nav-icon" aria-hidden="true">
        <TabIcon name={item.icon} />
      </span>
      <span className="rail-label">{t(item.labelKey)}</span>
    </button>
  ));

  return (
    <div className="app">
      {/* Desktop: N3 side-rail. Mobile: hidden — bottom-nav takes over. */}
      <aside className="rail" aria-label={t("app.nav")}>
        <div className="rail-logo">
          <Logo />
        </div>
        <nav className="rail-nav">{navButtons}</nav>
        <div className="rail-foot">croc{crocVersion ? ` ${crocVersion}` : ""}</div>
      </aside>

      <main className="content">
        <header className="mobile-top">
          <Logo />
        </header>
        {/* views stay mounted (hidden) so their local state survives tab switches */}
        <div className={tab === "send" ? "" : "hidden"}>
          <SendView transfer={transfer} visible={tab === "send"} />
        </div>
        <div className={tab === "receive" ? "" : "hidden"}>
          <ReceiveView transfer={transfer} />
        </div>
        <div className={tab === "terminal" ? "" : "hidden"}>
          <TerminalView />
        </div>
        <div className={tab === "history" ? "" : "hidden"}>
          <HistoryView />
        </div>
        <div className={tab === "logs" ? "" : "hidden"}>
          <LogsView visible={tab === "logs"} />
        </div>
        <div className={tab === "relay" ? "" : "hidden"}>
          <RelayView />
        </div>
        <div className={tab === "settings" ? "" : "hidden"}>
          <SettingsView />
        </div>
      </main>

      {/* Mobile bottom tab bar (phone / narrow tablet / Wails mobile). */}
      <nav className="bottom-nav" aria-label={t("app.nav")}>
        {tabs.map((item) => (
          <button
            key={item.id}
            type="button"
            className={`bottom-nav-item ${tab === item.id ? "bottom-nav-item-active" : ""}`}
            onClick={() => setTab(item.id)}
            aria-current={tab === item.id ? "page" : undefined}
          >
            <span className="nav-icon" aria-hidden="true">
              <TabIcon name={item.icon} />
            </span>
            <span className="bottom-nav-label">{t(item.labelKey)}</span>
          </button>
        ))}
      </nav>

      {/* prompt modals are app-level so they surface on any tab */}
      {transfer.accept && (
        <AcceptModal
          payload={transfer.accept}
          onRespond={(ok) => {
            respond("respond accept", () => Backend.RespondAccept(ok));
            transfer.clearAccept();
            if (!ok) transfer.reset();
          }}
        />
      )}
      {transfer.overwrite && (
        <OverwriteModal
          payload={transfer.overwrite}
          onRespond={(ok) => {
            respond("respond overwrite", () => Backend.RespondOverwrite(ok));
            transfer.clearOverwrite();
          }}
        />
      )}
      {transfer.sas && (
        <SASModal
          payload={transfer.sas}
          onRespond={(ok) => {
            respond("respond verification", () => Backend.RespondSAS(ok));
            transfer.clearSas();
          }}
        />
      )}
      {transfer.confirm && (
        <ConfirmSendModal
          payload={transfer.confirm}
          onRespond={(ok) => {
            respond("respond ask", () => Backend.RespondConfirm(ok));
            transfer.clearConfirm();
          }}
        />
      )}
    </div>
  );
}
