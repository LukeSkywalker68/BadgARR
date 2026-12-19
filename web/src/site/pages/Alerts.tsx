import { useState } from "react";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";

type Channel = { id: number; kind: string; label: string };
type Prefs = { quietMinutes: number; quiet: boolean; failed: boolean; back: boolean; update: boolean };
type Loaded = { channels: Channel[]; prefs: Prefs };

const KINDS: { id: string; name: string; fields: { key: "url" | "topic" | "token" | "user"; label: string; placeholder: string; secret?: boolean; optional?: boolean }[] }[] = [
  { id: "ntfy", name: "ntfy", fields: [
    { key: "url", label: "Server", placeholder: "https://ntfy.sh", optional: true },
    { key: "topic", label: "Topic", placeholder: "badgarr-alerts" },
    { key: "token", label: "Access token", placeholder: "For a protected topic", secret: true, optional: true },
  ] },
  { id: "pushover", name: "Pushover", fields: [
    { key: "user", label: "User key", placeholder: "Your user key", secret: true },
    { key: "token", label: "App token", placeholder: "An application's API token", secret: true },
  ] },
  { id: "discord", name: "Discord", fields: [{ key: "url", label: "Webhook address", placeholder: "https://discord.com/api/webhooks/…", secret: true }] },
  { id: "webhook", name: "Webhook (JSON)", fields: [{ key: "url", label: "Address", placeholder: "https://…", secret: true }] },
  { id: "healthchecks", name: "Healthchecks", fields: [{ key: "url", label: "Ping address", placeholder: "https://hc-ping.com/…", secret: true }] },
];
const NAME: Record<string, string> = Object.fromEntries(KINDS.map((k) => [k.id, k.name]));

/** AlertsSection (Settings › Alerts): where your Silo servers' troubles
 * reach you, and which ones do. */
export function AlertsSection() {
  const { toast } = useApp();
  const { data, error, reload } = useLoad<Loaded>(() => api.get<Loaded>("/api/alerts"), []);
  const [kind, setKind] = useState("");
  const [form, setForm] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  if (error) return <div className="msg bad">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  const add = async () => {
    setBusy(true);
    try {
      await api.post("/api/alerts/channels", { kind, config: form });
      toast(`${NAME[kind]} added. Press Test to try it.`);
      setKind("");
      setForm({});
      reload();
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const test = async (c: Channel) => {
    try {
      toast((await api.post<{ message: string }>(`/api/alerts/channels/${c.id}/test`, {})).message);
    } catch (e) {
      toast(errText(e));
    }
  };
  const remove = async (c: Channel) => {
    if (!confirm(`Remove ${NAME[c.kind]} (${c.label})?`)) return;
    try {
      await api.del(`/api/alerts/channels/${c.id}`);
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const setPrefs = async (patch: Partial<Prefs>) => {
    try {
      await api.put("/api/alerts/prefs", { ...data.prefs, ...patch });
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const k = KINDS.find((x) => x.id === kind);
  const p = data.prefs;
  return (
    <>
      <section className="panel">
        <div className="phd"><h2>Where alerts go</h2><span className="sub">Each alert goes to every channel here</span></div>
        {data.channels.length === 0 && <p className="muted small" style={{ margin: "0 0 12px" }}>No channel yet: add one to get alerts.</p>}
        {data.channels.length > 0 && (
          <div className="sess-list" style={{ marginBottom: 12 }}>
            {data.channels.map((c) => (
              <div key={c.id} className="sess">
                <div className="grow"><b>{NAME[c.kind] || c.kind}</b> <span className="muted small">{c.label}</span></div>
                <button className="btn sm" onClick={() => test(c)}>Test</button>
                <button className="btn ghost sm" onClick={() => remove(c)}>Remove</button>
              </div>
            ))}
          </div>
        )}
        <div className="row" style={{ gap: 10, alignItems: "center" }}>
          <select className="field" style={{ width: 240 }} value={kind} onChange={(e) => (setKind(e.target.value), setForm({}))} aria-label="Add a channel">
            <option value="">Add a channel…</option>
            {KINDS.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
          </select>
        </div>
        {k && (
          <div className="alert-form">
            {k.fields.map((f) => (
              <label key={f.key}>
                <span>{f.label}{f.optional ? " (optional)" : ""}</span>
                <input className="field" type={f.secret ? "password" : "text"} autoComplete="off" placeholder={f.placeholder} value={form[f.key] || ""}
                  onChange={(e) => setForm({ ...form, [f.key]: e.target.value.trim() })} />
              </label>
            ))}
            <div className="row" style={{ gap: 8 }}>
              <button className="btn primary sm" onClick={add} disabled={busy}>Add</button>
              <button className="btn ghost sm" onClick={() => setKind("")}>Cancel</button>
            </div>
          </div>
        )}
        <p className="muted small" style={{ margin: "12px 0 0" }}>Tokens and addresses are kept in BadgARR's database and never shown again.</p>
      </section>
      <section className="panel" style={{ marginTop: 18 }}>
        <div className="phd"><h2>When to alert</h2><span className="sub">For your Silo servers</span></div>
        <div className="alert-prefs">
          <label className="toggle">
            <input type="checkbox" checked={p.quiet} onChange={(e) => void setPrefs({ quiet: e.target.checked })} /> A server stops checking in for
            <select className="field" value={p.quietMinutes} onChange={(e) => void setPrefs({ quietMinutes: +e.target.value })} aria-label="Minutes">
              {[5, 10, 30, 60].map((m) => <option key={m} value={m}>{m} minutes</option>)}
            </select>
          </label>
          <label className="toggle"><input type="checkbox" checked={p.failed} onChange={(e) => void setPrefs({ failed: e.target.checked })} /> A sync fails, or the removal guard holds it back</label>
          <label className="toggle"><input type="checkbox" checked={p.back} onChange={(e) => void setPrefs({ back: e.target.checked })} /> A server checks in again after going quiet</label>
          <label className="toggle"><input type="checkbox" checked={p.update} onChange={(e) => void setPrefs({ update: e.target.checked })} /> A newer BadgARR plug-in is out for a server</label>
        </div>
        <p className="muted small" style={{ margin: "10px 0 0" }}>A paused server never counts as quiet. Each trouble alerts once.</p>
      </section>
    </>
  );
}
