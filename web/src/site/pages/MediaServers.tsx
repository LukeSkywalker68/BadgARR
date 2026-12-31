import { useEffect, useState } from "react";
import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { Icon, type IconName } from "../../shared/icons";
// © Silo Media L.L.C., unmodified; see assets/silo/NOTICE.
import siloIcon from "../../assets/silo/silo-project-icon.svg";
import { api, useApp, useLoad } from "../state";
import type { ProfileSummary, Server } from "../types";
import { AddWithKey, Connect, KeyBox, ProfileSelect, SignInToSilo } from "./Servers";

type Loaded = { servers: Server[]; checkSeconds: number; secure: boolean; profiles: ProfileSummary[] };

/** SiloIcon: Silo's official project icon, shown as supplied (Silo's brand
 * guidelines allow it where a project lists Silo as a server type). */
export function SiloIcon({ size = 44, label = "" }: { size?: number; label?: string }) {
  return <img src={siloIcon} width={size} height={size} alt={label} className="silo-ico" draggable={false} />;
}

type State = { label: string; tone: "ok" | "wait" | "bad" };

function stateOf(v: Server): State {
  if (!v.lastSeen) return { label: "Waiting for Silo", tone: "wait" };
  if (v.paused) return { label: "Paused", tone: "wait" };
  if (v.report && !v.report.ok) return { label: v.report.held ? "Held back by the guard" : "Problem", tone: "bad" };
  if (v.pending) return { label: "Applying a change", tone: "wait" };
  return { label: "Connected", tone: "ok" };
}

/** MediaServers (Connections): a tile for each Silo server, and one to add
 * another; each opens its configuration window. */
export function MediaServers() {
  const { me } = useApp();
  const { data, error, reload } = useLoad<Loaded>(async () => {
    const [srv, p] = await Promise.all([api.get<Omit<Loaded, "profiles">>("/api/servers"), api.get<{ profiles: ProfileSummary[] }>("/api/profiles")]);
    return { ...srv, profiles: p.profiles };
  }, [me.user]);
  const [open, setOpen] = useState<number | "add" | null>(null);
  // While a server waits for Silo, look again every 10 s, while the tab is shown.
  const waiting = !!data?.servers.some((s) => !s.lastSeen || s.pending);
  useEffect(() => {
    if (!waiting) return;
    const t = window.setInterval(() => document.visibilityState === "visible" && reload(), 10_000);
    return () => window.clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);
  if (!data) return error ? <div className="msg bad">{error.message}</div> : <p className="muted">Loading…</p>;
  const profileName = (id: number | null) => data.profiles.find((p) => p.id === id)?.name;
  const shown = typeof open === "number" ? data.servers.find((s) => s.id === open) : undefined;
  return (
    <section className="panel ms">
      <div className="phd"><h2>Media servers</h2><span className="sub">Your Silo servers, each running the BadgARR plug-in</span></div>
      {error && <div className="msg bad">{error.message}</div>}
      {!data.secure && (
        <div className="msg warn" style={{ marginBottom: 12 }}>
          BadgARR runs on plain <b>http</b>, so sync links travel unencrypted. That is fine on your home network; on the internet put BadgARR behind HTTPS first.
        </div>
      )}
      <div className="ms-tiles">
        {data.servers.map((v) => {
          const st = stateOf(v);
          return (
            <button key={v.id} className="ms-tile" onClick={() => setOpen(v.id)}>
              <SiloIcon />
              <span className="ms-text">
                <b>{v.name}</b>
                <span className={"ms-st " + st.tone}><i />{st.label}</span>
                <span className="muted small">{[profileName(v.profileId) || "No profile", v.report?.plugin && `plug-in ${v.report.plugin}`, v.lastSeen && `checked ${ago(v.lastSeen)}`].filter(Boolean).join(" · ")}</span>
              </span>
              <span className="ms-chev" aria-hidden="true">›</span>
            </button>
          );
        })}
        <button className="ms-tile add" onClick={() => setOpen("add")}>
          <span className="ms-plus"><Icon name="plus" /></span>
          <span className="ms-text"><b>Add a Silo server</b><span className="muted small">With a key, or by pairing from Silo</span></span>
          <span className="ms-chev" aria-hidden="true">→</span>
        </button>
      </div>
      {shown && <ServerWindow key={shown.id} v={shown} profiles={data.profiles} reload={reload} onClose={() => setOpen(null)} />}
      {open === "add" && <AddWindow profiles={data.profiles} reload={reload} onClose={() => setOpen(null)} />}
    </section>
  );
}

type Section = "connection" | "profile" | "syncing" | "activity";
const SECTIONS: { id: Section; title: string; sub: string; icon: IconName }[] = [
  { id: "connection", title: "Connection", sub: "Its name, key and pairing", icon: "link" },
  { id: "profile", title: "Profile", sub: "The badges it shows", icon: "profiles" },
  { id: "syncing", title: "Syncing", sub: "Pause, check interval, removal guard", icon: "sync" },
  { id: "activity", title: "Activity", sub: "Last sync and its plug-in's lines", icon: "logs" },
];
const CHECK_EVERY = [
  { s: 60, label: "1 minute" }, { s: 300, label: "5 minutes" }, { s: 900, label: "15 minutes" }, { s: 3600, label: "1 hour" },
];

/** ServerWindow: one Silo server's configuration. Changes are kept until
 * Save changes; Remove server and New key act at once. */
function ServerWindow({ v, profiles, reload, onClose }: { v: Server; profiles: ProfileSummary[]; reload: () => void; onClose: () => void }) {
  const { toast } = useApp();
  const [section, setSection] = useState<Section>("connection");
  const [name, setName] = useState(v.name);
  const [profileId, setProfileId] = useState(v.profileId ? String(v.profileId) : "");
  const [locked, setLocked] = useState(v.locked);
  const [paused, setPaused] = useState(!!v.paused);
  const [every, setEvery] = useState(v.checkSeconds || 60);
  const [guard, setGuard] = useState(v.guard !== false);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const dirty = name !== v.name || profileId !== (v.profileId ? String(v.profileId) : "") || locked !== v.locked ||
    paused !== !!v.paused || every !== (v.checkSeconds || 60) || guard !== (v.guard !== false);
  const st = stateOf(v);
  const r = v.report;
  const save = async () => {
    setBusy(true);
    try {
      await api.put("/api/servers/" + v.id, { name, profileId: profileId ? +profileId : null, locked });
      await api.put(`/api/servers/${v.id}/controls`, { paused, checkSeconds: every, guard });
      toast("Saved. Silo picks it up at its next check.");
      reload();
      onClose();
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const newKey = async () => {
    if (!confirm("Make a new BadgARR key for this server? Its current key or pairing stops working, so paste the new key in the plug-in's settings.")) return;
    try {
      setKey((await api.post<{ link: string }>(`/api/servers/${v.id}/link`)).link);
    } catch (e) {
      toast(errText(e));
    }
  };
  const approve = async () => {
    try {
      toast((await api.post<{ message: string }>(`/api/servers/${v.id}/approve`, {})).message);
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const remove = async () => {
    if (!confirm(`Remove "${v.name}"? Its plug-in stops getting changes (pair it again to reconnect); Silo keeps the badges it has.`)) return;
    try {
      await api.del("/api/servers/" + v.id);
      toast("Removed.");
      reload();
      onClose();
    } catch (e) {
      toast(errText(e));
    }
  };
  const old = !!r?.plugin && /^\d+\.\d+\.\d+/.test(r.plugin) && older(r.plugin, "0.9.23");
  return (
    <ConfigWindow
      icon={<SiloIcon size={48} label="Silo" />} title={v.name} sub={`Silo server · ${st.label}${r?.plugin ? ` · plug-in ${r.plugin}` : ""}`} onClose={onClose}
      nav={SECTIONS.map((s) => ({ ...s, on: section === s.id, onClick: () => setSection(s.id) }))}
      footer={
        <>
          <button className="btn danger" onClick={remove}>Remove server</button>
          <span className="grow" />
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={save} disabled={!dirty || busy}>{busy ? "Saving…" : "Save changes"}</button>
        </>
      }
    >
      {section === "connection" && (
        <>
          <div className={"cfg-card " + st.tone}>
            <b>{st.label}</b>
            <span className="muted small">{v.lastSeen ? `Last check ${ago(v.lastSeen)}` : "The plug-in has not checked in yet."}{r?.plugin ? ` · plug-in ${r.plugin}` : ""}</span>
          </div>
          <label className="cfg-field">
            <span>Name</span>
            <input className="field" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} />
          </label>
          <div className="cfg-block">
            <b>BadgARR key</b>
            <p className="muted small">The plug-in syncs through this server's key, pasted in its settings in Silo, or through pairing. A new key replaces the old one, which stops working at once.</p>
            {key ? <KeyBox value={key} /> : <button className="btn sm" onClick={newKey}>Make a new key</button>}
          </div>
          <div className="cfg-block">
            <b>Pair again from Silo</b>
            <p className="muted small">In Silo, open BadgARR and press <b>Pair with BadgARR</b>. Enter the code under <b>Add a Silo server › By pairing</b>, then pick <b>Replace the link of “{v.name}”</b> when you approve it.</p>
          </div>
        </>
      )}
      {section === "profile" && (
        <>
          <label className="cfg-field">
            <span>Profile it shows</span>
            <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
          </label>
          {profileId && <a className="small" href={`#/profile/${profileId}`} onClick={onClose}>Edit this profile</a>}
          <label className="toggle" style={{ marginTop: 6 }}>
            <input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} /> Remove badge images Silo no longer uses
          </label>
          <p className="muted small">Keeps Silo's badge images from filling up with ones from packs you used before.</p>
        </>
      )}
      {section === "syncing" && (
        <>
          <div className="sctl-row">
            <span className="sctl-l">Syncing</span>
            <div className="seg" role="group" aria-label="Syncing">
              <button className={!paused ? "on" : ""} aria-pressed={!paused} onClick={() => setPaused(false)}>On</button>
              <button className={paused ? "on" : ""} aria-pressed={paused} onClick={() => setPaused(true)}>Paused</button>
            </div>
            <span className="muted small">Paused: Silo keeps its badges as they are.</span>
          </div>
          <div className="sctl-row">
            <span className="sctl-l">Check BadgARR every</span>
            <select className="field" value={every} onChange={(e) => setEvery(+e.target.value)} aria-label="Check interval">
              {CHECK_EVERY.map((c) => <option key={c.s} value={c.s}>{c.label}</option>)}
            </select>
          </div>
          <label className="toggle">
            <input type="checkbox" checked={guard} onChange={(e) => setGuard(e.target.checked)} /> Removal guard: hold back a sync that would remove more than half of this server's badge images
          </label>
          {r?.held && (
            <div className="msg warn">
              {r.message}
              <div className="row" style={{ gap: 8, marginTop: 8 }}><button className="btn primary sm" onClick={approve}>Apply anyway</button></div>
            </div>
          )}
          {old && <p className="muted small">Pause and the guard need the BadgARR plug-in 0.9.23 or later; this server runs {r!.plugin}.</p>}
        </>
      )}
      {section === "activity" && <Activity v={v} />}
    </ConfigWindow>
  );
}

function older(a: string, b: string): boolean {
  const x = a.split(/[.-]/).map(Number), y = b.split(".").map(Number);
  for (let i = 0; i < 3; i++) if ((x[i] || 0) !== y[i]) return (x[i] || 0) < y[i];
  return false;
}

type Entry = { time: string; level: string; msg: string };

/** Activity: the server's last sync and the newest lines its plug-in sent. */
function Activity({ v }: { v: Server }) {
  const { data } = useLoad(() => api.get<{ servers: { id: number; entries: Entry[] }[] }>("/api/logs"), [v.id]);
  const lines = (data?.servers.find((s) => s.id === v.id)?.entries || []).slice(-12).reverse();
  return (
    <>
      {v.report ? (
        <div className={"cfg-card " + (v.report.ok ? "ok" : "bad")}>
          <b>Last sync · {ago(v.report.at)}</b>
          <span style={{ whiteSpace: "pre-wrap", fontSize: 13.5 }}>{v.report.message}</span>
        </div>
      ) : (
        <p className="muted">No sync yet.</p>
      )}
      <b style={{ marginTop: 8 }}>Its plug-in's lines</b>
      {!data ? <p className="muted small">Loading…</p> : lines.length === 0 ? <p className="muted small">None sent yet (plug-in 0.9.21 or later sends them).</p> : (
        <div className="log-list">
          {lines.map((e, i) => (
            <div key={i} className={"log-row lv-" + e.level}>
              <span className="log-time">{new Date(e.time).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })}</span>
              <span className="log-lv">{e.level.toUpperCase()}</span>
              <span className="log-msg">{e.msg}</span>
            </div>
          ))}
        </div>
      )}
      <a className="small" href="#/settings/logs">All logs</a>
    </>
  );
}

/** AddWindow: add a Silo server with a key, or by pairing from Silo. */
function AddWindow({ profiles, reload, onClose }: { profiles: ProfileSummary[]; reload: () => void; onClose: () => void }) {
  const [section, setSection] = useState<"signin" | "key" | "pair">("signin");
  return (
    <ConfigWindow
      icon={<SiloIcon size={48} label="Silo" />} title="Add a Silo server" sub="Connect the BadgARR plug-in in Silo to this site" onClose={onClose}
      nav={[
        { id: "signin", title: "Sign in to Silo", sub: "With a code or your Silo password · easiest", icon: "user", on: section === "signin", onClick: () => setSection("signin") },
        { id: "key", title: "With a key", sub: "Paste a key in the plug-in's settings", icon: "key", on: section === "key", onClick: () => setSection("key") },
        { id: "pair", title: "By pairing", sub: "Sign in to Silo and enter a code", icon: "pair", on: section === "pair", onClick: () => setSection("pair") },
      ]}
      footer={<><span className="grow" /><button className="btn" onClick={() => (reload(), onClose())}>Close</button></>}
    >
      {section === "signin" ? <SignInToSilo profiles={profiles} reload={reload} /> : section === "key" ? <AddWithKey profiles={profiles} reload={reload} /> : <Connect />}
    </ConfigWindow>
  );
}

type NavItem = { id: string; title: string; sub: string; icon: IconName; on: boolean; onClick: () => void };

/** ConfigWindow: a configuration window with its sections on the left.
 * Behind the section shown: Silo's three-bar motif in its colors, which
 * Silo's brand page offers for plug-in interfaces (siloserver.org/brand,
 * "Logo palette"); the logo itself is only ever shown as supplied. */
function ConfigWindow({ icon, title, sub, nav, footer, onClose, children }: {
  icon: React.ReactNode; title: string; sub: string; nav: NavItem[]; footer: React.ReactNode; onClose: () => void; children: React.ReactNode;
}) {
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [onClose]);
  return (
    <div className="modal" role="dialog" aria-modal="true" aria-label={title} onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="cfg">
        <div className="cfg-head">
          {icon}
          <div className="grow"><h2>{title}</h2><span className="muted">{sub}</span></div>
          <button className="btn ghost cfg-x" onClick={onClose} aria-label="Close">✕</button>
        </div>
        <div className="cfg-body">
          <nav className="cfg-nav">
            {nav.map((n) => (
              <button key={n.id} className={"cfg-item" + (n.on ? " on" : "")} onClick={n.onClick} aria-current={n.on ? "page" : undefined}>
                <span className="cfg-ico"><Icon name={n.icon} /></span>
                <span className="cfg-t"><b>{n.title}</b><span>{n.sub}</span></span>
                <span aria-hidden="true">›</span>
              </button>
            ))}
          </nav>
          <div className="cfg-stage">
            <div className="cfg-art" aria-hidden="true"><i><b /><b /><b /></i></div>
            <div className="cfg-main">{children}</div>
          </div>
        </div>
        <div className="cfg-foot">{footer}</div>
      </div>
    </div>
  );
}
