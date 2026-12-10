import { useEffect, useState } from "react";
import { App as Backend, AppInfo, PakeMode, Settings, ThemeSetting, TransportMode } from "../api";
import { errMsg } from "../errors";
import { rebaseDraft, saveSettings, useSettings } from "../settingsStore";
import { availableLanguages, useT } from "../i18n";

const CURVES = ["p256", "p384", "p521", "siec", "ed25519"];
const HASHES = ["xxhash", "imohash", "md5", "highway"];
const PAKES: PakeMode[] = ["auto", "pq", "spake2"];
const TRANSPORTS: TransportMode[] = ["auto", "relay", "derp"];

// display names for the language select, keyed by locale file name
const languageNames: Record<string, string> = {
  en: "English",
  "zh-CN": "简体中文",
  "zh-TW": "繁體中文",
  es: "Español",
  fr: "Français",
  de: "Deutsch",
  ja: "日本語",
};

interface Form {
  /** the saved settings the draft was started from */
  base: Settings;
  draft: Settings;
}

export default function SettingsView() {
  const t = useT();
  const saved = useSettings();
  const [form, setForm] = useState<Form | null>(null);
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [savedFlash, setSavedFlash] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Follow settings saved elsewhere (saved codes from Receive, another
  // window): untouched fields take the new values, fields being edited keep
  // the user's input. Adjusting state during render is React's pattern for
  // state derived from a changing input.
  if (saved && (!form || form.base !== saved)) {
    setForm({ base: saved, draft: form ? rebaseDraft(form.draft, form.base, saved) : saved });
  }

  useEffect(() => {
    Backend.GetAppInfo()
      .then(setInfo)
      .catch((e) => {
        console.warn("app info:", errMsg(e));
        setInfo(null);
      });
  }, []);

  if (!form) return <div className="view" />;
  const s = form.draft;

  const update = <K extends keyof Settings>(key: K, value: Settings[K]) => {
    setForm((f) => {
      if (!f) return f;
      const next = { ...f.draft, [key]: value };
      // croc refuses --overwrite with --rename
      if (key === "overwrite" && value) next.rename = false;
      if (key === "rename" && value) next.overwrite = false;
      return { ...f, draft: next };
    });
    setSavedFlash(false);
  };
  const num = (v: string) => (v.trim() === "" ? 0 : Number(v));
  const check = (key: keyof Settings, label: string) => (
    <label className="check" key={key}>
      <input
        type="checkbox"
        checked={Boolean(s[key])}
        onChange={(e) => update(key, e.target.checked as never)}
      />
      <span>{label}</span>
    </label>
  );

  const browseDir = async () => {
    try {
      const dir = await Backend.PickDirectory();
      if (dir) update("downloadDir", dir);
    } catch (e) {
      setError(errMsg(e));
    }
  };

  const save = async () => {
    setError(null);
    setSaving(true);
    try {
      const next = await saveSettings(s);
      // theme and language follow the store (see App)
      setForm({ base: next, draft: next });
      setSavedFlash(true);
      setTimeout(() => setSavedFlash(false), 1500);
    } catch (e) {
      setError(errMsg(e));
    } finally {
      setSaving(false);
    }
  };

  const relaySummary =
    [s.relayAddress, s.relayAddress6].filter((x) => x && x.trim()).join(" · ") || "—";

  return (
    <div className="view">
      <h2 className="view-title">{t("settings.title")}</h2>

      <section className="settings-section" aria-labelledby="settings-about">
        <h3 id="settings-about" className="settings-section-title">
          {t("settings.about")}
        </h3>
        <dl className="settings-meta">
          <div className="settings-meta-row">
            <dt>{t("settings.version")}</dt>
            <dd>
              <code>{info?.version ?? "…"}</code>
            </dd>
          </div>
          <div className="settings-meta-row">
            <dt>{t("settings.crocVersion")}</dt>
            <dd>
              <code>{info?.crocVersion ?? "…"}</code>
            </dd>
          </div>
          <div className="settings-meta-row">
            <dt>{t("settings.relayActive")}</dt>
            <dd className="settings-meta-relay" title={relaySummary}>
              {s.relayAddress?.trim() ? (
                <code>{s.relayAddress.trim()}</code>
              ) : (
                <span className="hint">—</span>
              )}
              {s.relayAddress6?.trim() ? (
                <code className="settings-meta-relay6">{s.relayAddress6.trim()}</code>
              ) : null}
            </dd>
          </div>
          {info?.defaultRelay ? (
            <div className="settings-meta-row">
              <dt>{t("settings.relayDefault")}</dt>
              <dd className="settings-meta-relay">
                <code>{info.defaultRelay}</code>
                {info.defaultRelay6 ? (
                  <code className="settings-meta-relay6">{info.defaultRelay6}</code>
                ) : null}
              </dd>
            </div>
          ) : null}
        </dl>
      </section>

      <section className="settings-section" aria-labelledby="settings-relay">
        <h3 id="settings-relay" className="settings-section-title">
          {t("settings.relaySection")}
        </h3>
        <p className="hint settings-section-hint">{t("settings.relayHint")}</p>
      </section>

      <div className="grid-2">
        <label className="field">
          <span className="field-label">{t("settings.relayV4")}</span>
          <input
            className="input"
            value={s.relayAddress}
            onChange={(e) => update("relayAddress", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.relayV6")}</span>
          <input
            className="input"
            value={s.relayAddress6}
            onChange={(e) => update("relayAddress6", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.relayPassword")}</span>
          <input
            className="input"
            type="password"
            value={s.relayPassword}
            onChange={(e) => update("relayPassword", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.downloadDir")}</span>
          <div className="input-row">
            <input
              className="input"
              value={s.downloadDir}
              onChange={(e) => update("downloadDir", e.target.value)}
            />
            <button className="btn btn-ghost" onClick={browseDir}>
              {t("common.browse")}
            </button>
          </div>
        </label>
        <label className="field">
          <span className="field-label">{t("settings.socks5")}</span>
          <input
            className="input"
            placeholder={t("settings.proxyPlaceholder")}
            value={s.socks5}
            onChange={(e) => update("socks5", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.httpProxy")}</span>
          <input
            className="input"
            placeholder={t("settings.proxyPlaceholder")}
            value={s.httpProxy}
            onChange={(e) => update("httpProxy", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.exclude")}</span>
          <input
            className="input"
            placeholder={t("settings.excludePlaceholder")}
            value={s.exclude}
            onChange={(e) => update("exclude", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.throttle")}</span>
          <input
            className="input"
            placeholder={t("settings.throttlePlaceholder")}
            value={s.throttleUpload}
            onChange={(e) => update("throttleUpload", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.ip")}</span>
          <input
            className="input"
            placeholder={t("settings.ipPlaceholder")}
            value={s.ip}
            onChange={(e) => update("ip", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.theme")}</span>
          <select
            className="input"
            value={s.theme}
            onChange={(e) => update("theme", e.target.value as ThemeSetting)}
          >
            <option value="system">{t("settings.themeSystem")}</option>
            <option value="light">{t("settings.themeLight")}</option>
            <option value="dark">{t("settings.themeDark")}</option>
          </select>
        </label>
        <label className="field">
          <span className="field-label">{t("settings.language")}</span>
          <select
            className="input"
            value={s.language}
            onChange={(e) => update("language", e.target.value)}
          >
            <option value="system">{t("settings.langSystem")}</option>
            {availableLanguages.map((l) => (
              <option key={l} value={l}>
                {languageNames[l] ?? l}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span className="field-label">{t("settings.hash")}</span>
          <select
            className="input"
            value={s.hashAlgorithm}
            onChange={(e) => update("hashAlgorithm", e.target.value)}
          >
            {HASHES.map((h) => (
              <option key={h} value={h}>
                {h}
              </option>
            ))}
          </select>
        </label>
      </div>

      <div className="checks">
        {check("onlyLocal", t("settings.onlyLocal"))}
        {check("disableLocal", t("settings.disableLocal"))}
        {check("noCompress", t("settings.noCompress"))}
        {check("overwrite", t("settings.overwrite"))}
        {check("rename", t("settings.rename"))}
        {check("zipFolder", t("settings.zipFolder"))}
        {check("gitIgnore", t("settings.gitIgnore"))}
        {check("letters", t("settings.letters"))}
      </div>

      <section className="settings-section" aria-labelledby="settings-security">
        <h3 id="settings-security" className="settings-section-title">
          {t("settings.securitySection")}
        </h3>
        <p className="hint settings-section-hint">{t("settings.securityHint")}</p>
      </section>
      <div className="grid-2">
        <label className="field">
          <span className="field-label">{t("settings.pake")}</span>
          <select
            className="input"
            value={s.pake}
            onChange={(e) => update("pake", e.target.value as PakeMode)}
          >
            {PAKES.map((p) => (
              <option key={p} value={p}>
                {t(`settings.pake.${p}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span className="field-label">{t("settings.curve")}</span>
          <select
            className="input"
            value={s.curve}
            disabled={s.pake !== "spake2"}
            title={s.pake !== "spake2" ? t("settings.curveHint") : undefined}
            onChange={(e) => update("curve", e.target.value)}
          >
            {CURVES.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="checks">
        {check("confirm", t("settings.confirm"))}
        {check("ask", t("settings.ask"))}
      </div>

      <section className="settings-section" aria-labelledby="settings-network">
        <h3 id="settings-network" className="settings-section-title">
          {t("settings.networkSection")}
        </h3>
      </section>
      <div className="grid-2">
        <label className="field">
          <span className="field-label">{t("settings.transport")}</span>
          <select
            className="input"
            value={s.transport}
            onChange={(e) => update("transport", e.target.value as TransportMode)}
          >
            {TRANSPORTS.map((m) => (
              <option key={m} value={m}>
                {t(`settings.transport.${m}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span className="field-label">{t("settings.multicast")}</span>
          <input
            className="input"
            value={s.multicast}
            onChange={(e) => update("multicast", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.relayPort")}</span>
          <input
            className="input"
            type="number"
            min={1}
            max={65535}
            value={s.relayPort || ""}
            onChange={(e) => update("relayPort", num(e.target.value))}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.relayTransfers")}</span>
          <input
            className="input"
            type="number"
            min={1}
            max={64}
            value={s.relayTransfers || ""}
            onChange={(e) => update("relayTransfers", num(e.target.value))}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.excludeFile")}</span>
          <input
            className="input"
            placeholder={t("settings.excludeFilePlaceholder")}
            value={s.excludeFile}
            onChange={(e) => update("excludeFile", e.target.value)}
          />
        </label>
      </div>
      <div className="checks">{check("noMultiplexing", t("settings.noMultiplexing"))}</div>

      <section className="settings-section" aria-labelledby="settings-web">
        <h3 id="settings-web" className="settings-section-title">
          {t("settings.webSection")}
        </h3>
        <p className="hint settings-section-hint">{t("settings.webHint")}</p>
      </section>
      <div className="grid-2">
        <label className="field">
          <span className="field-label">{t("settings.webUrl")}</span>
          <input
            className="input"
            value={s.webUrl}
            onChange={(e) => update("webUrl", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.storeUrl")}</span>
          <input
            className="input"
            value={s.storeUrl}
            onChange={(e) => update("storeUrl", e.target.value)}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.storeDownloads")}</span>
          <input
            className="input"
            type="number"
            min={1}
            value={s.storeDownloads || ""}
            onChange={(e) => update("storeDownloads", num(e.target.value))}
          />
        </label>
        <label className="field">
          <span className="field-label">{t("settings.storeExpiration")}</span>
          <input
            className="input"
            placeholder={t("settings.storeExpirationPlaceholder")}
            value={s.storeExpiration}
            onChange={(e) => update("storeExpiration", e.target.value)}
          />
        </label>
      </div>

      {error && <p className="error-text">{error}</p>}

      <button className="btn btn-primary btn-lg" onClick={save} disabled={saving}>
        {savedFlash ? t("settings.saved") : t("settings.save")}
      </button>
    </div>
  );
}
