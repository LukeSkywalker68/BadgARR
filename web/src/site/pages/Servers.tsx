import { useEffect, useRef, useState } from "react";
import { ago, copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { Icon } from "../../shared/icons";
import { api, useApp, useLoad } from "../state";
import type { ProfileSummary, Server } from "../types";
import { NeedUser } from "../App";

export const REPOSITORY_URL = "https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json";

type Loaded = { servers: Server[]; checkSeconds: number; secure: boolean; profiles: ProfileSummary[] };

/** Servers lists the user's Silo servers; embedded, it is a section of Settings. */
export function Servers({ embedded = false }: { embedded?: boolean }) {
  const { me } = useApp();
  const { data, error, reload } = useLoad<Loaded>(async () => {
    if (!me.user) return { servers: [], checkSeconds: 600, secure: true, profiles: [] };
    const [srv, p] = await Promise.all([
      api.get<Omit<Loaded, "profiles">>("/api/servers"),
      api.get<{ profiles: ProfileSummary[] }>("/api/profiles"),
    ]);
    return { ...srv, profiles: p.profiles };
  }, [me.user]);
  // While a server waits for Silo, look again every 10 s, while the tab is shown.
  const waiting = !!data?.servers.some((s) => !s.lastSeen || s.pending);
  useEffect(() => {
    if (!waiting) return;
    const t = window.setInterval(() => document.visibilityState === "visible" && reload(), 10_000);
    return () => window.clearInterval(t);
    // reload is new on every render, and any of them does
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);
  if (!me.user) return <NeedUser what="connect Silo servers" />;
  if (error) return <div className="empty">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  const seen = data.servers.filter((s) => s.lastSeen).map((s) => s.lastSeen!).sort();
  const failing = data.servers.filter((s) => s.report && !s.report.ok).length;
  const waitingN = data.servers.filter((s) => !s.lastSeen || s.pending).length;
  const inSync = data.servers.length - failing - waitingN;
  return (
    <>
      <div className="phead">
        <div className="grow">
          {embedded ? <h2 className="settings-h">Silo servers</h2> : <h1>Silo servers</h1>}
          <p>
            Each Silo server runs the BadgARR plug-in, which shows the profile you pick here. It checks for changes every
            {data.checkSeconds >= 120 ? ` ${Math.round(data.checkSeconds / 60)} minutes` : " minute"}, so a change reaches Silo within a minute or two.
          </p>
        </div>
      </div>
      {data.servers.length > 0 && (
        <div className="stats sync-sum" aria-label="Sync status">
          <div className="stat"><b>{data.servers.length}</b><span>{data.servers.length === 1 ? "server" : "servers"}</span></div>
          <div className="stat"><b className={inSync > 0 ? "ok" : ""}>{Math.max(0, inSync)}</b><span>in sync</span></div>
          <div className="stat"><b className={waitingN > 0 ? "wait" : ""}>{waitingN}</b><span>waiting</span></div>
          <div className="stat"><b className={failing > 0 ? "bad" : ""}>{failing}</b><span>with errors</span></div>
          <div className="stat"><b>{seen.length ? ago(seen.at(-1)) : "never"}</b><span>last check</span></div>
        </div>
      )}
      {!data.secure && (
        <div className="msg warn" style={{ marginBottom: 16 }}>
          BadgARR runs on plain <b>http</b>, so sync links travel unencrypted. That is fine on your home network; on the internet put BadgARR behind HTTPS
          (for example a Cloudflare Tunnel) first.
        </div>
      )}
      <div className="layout">
        <div className="stackp">
          {data.servers.length ? (
            data.servers.map((v) => <ServerCard key={v.id} v={v} profiles={data.profiles} reload={reload} />)
          ) : (
            <div className="empty">No Silo server yet. Connect one with the steps on the right.</div>
          )}
        </div>
        <aside className="sidecol">
          <AddWithKey profiles={data.profiles} reload={reload} />
          <Connect />
        </aside>
      </div>
    </>
  );
}

function CopyBox({ value, label }: { value: string; label: string }) {
  const { toast } = useApp();
  return (
    <div className="copybox">
      <input className="field mono" readOnly value={value} aria-label={label} onFocus={(e) => e.target.select()} />
      <button className="btn sm" type="button" onClick={() => copyText(value, toast, "Copied.")} title="Copy"><Icon name="copy" /></button>
    </div>
  );
}

function Connect() {
  const [code, setCode] = useState("");
  const digits = code.replace(/\D/g, "");
  return (
    <section className="panel">
      <div className="phd"><h2>Or connect by pairing</h2></div>
      <ol className="steps big">
        <li>
          In Silo, open <b>Admin › Plugins › Repositories</b>, add this repository and install <b>BadgARR</b>:
          <CopyBox value={REPOSITORY_URL} label="Plug-in repository" />
        </li>
        <li>Open <b>BadgARR</b> in Silo's admin menu, press <b>Connect to Silo</b> and <b>Approve</b>.</li>
        <li>
          Press <b>Pair with BadgARR</b> and enter this site's address:
          <CopyBox value={location.origin} label="This site's address" />
        </li>
        <li>
          Enter the code Silo shows:
          <form className="codeform" onSubmit={(e) => (e.preventDefault(), digits.length === 8 && (location.hash = "#/pair?code=" + digits))}>
            <input className="field code sm" inputMode="numeric" placeholder="1234-5678" maxLength={9} value={code} onChange={(e) => setCode(e.target.value)} aria-label="Code from Silo" />
            <button className="btn primary" type="submit" disabled={digits.length !== 8}>Continue</button>
          </form>
        </li>
      </ol>
    </section>
  );
}

/** AddWithKey makes a server and shows its BadgARR key: pasted once in the
 * plug-in's settings (with a Silo API key), Silo needs no sign-in and no
 * pairing. */
function AddWithKey({ profiles, reload }: { profiles: ProfileSummary[]; reload: () => void }) {
  const { toast } = useApp();
  const [name, setName] = useState("");
  const [profileId, setProfileId] = useState<string>(profiles[0] ? String(profiles[0].id) : "");
  const [locked, setLocked] = useState(true);
  const [key, setKey] = useState("");
  // One key at a time: a second click while one is being made is ignored.
  const adding = useRef(false);
  const [busy, setBusy] = useState(false);
  const add = async (e: React.FormEvent) => {
    e.preventDefault();
    if (adding.current) return;
    adding.current = true;
    setBusy(true);
    try {
      setKey((await api.post<{ link: string }>("/api/servers", { name, profileId: profileId ? +profileId : null, locked })).link);
    } catch (err) {
      toast(errText(err));
    } finally {
      adding.current = false;
      setBusy(false);
    }
  };
  return (
    <section className="panel">
      <div className="phd"><h2>Add a server with a key</h2><span className="tag hl">Set once</span></div>
      {!key ? (
        <>
          <p className="muted small" style={{ margin: "0 0 12px" }}>
            The quickest way: BadgARR makes a key for the server; paste it once in the plug-in's settings in Silo, together with a Silo API key. Silo then needs no sign-in and no pairing.
          </p>
          <form className="stack" onSubmit={add}>
            <input className="field" placeholder="Name, such as Living room" maxLength={60} required value={name} onChange={(e) => setName(e.target.value)} />
            <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
            <label className="toggle"><input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} /> Remove badge images Silo no longer uses</label>
            <button className="btn primary" type="submit" disabled={busy}>{busy ? "Making a key…" : "Make a key"}</button>
          </form>
        </>
      ) : (
        <KeyBox value={key}>
          <button className="btn sm" style={{ marginTop: 10 }} onClick={() => (setKey(""), setName(""), reload())}>Done</button>
        </KeyBox>
      )}
    </section>
  );
}

/** KeyBox shows a server's BadgARR key once, with where it goes. */
function KeyBox({ value, children }: { value: string; children?: React.ReactNode }) {
  return (
    <div className="linkbox">
      <b>BadgARR key</b>
      <span className="muted small">Copy it now: BadgARR shows it only this once.</span>
      <CopyBox value={value} label="BadgARR key" />
      <ol className="steps">
        <li>In Silo, make an API key for an administrator account.</li>
        <li>Open <b>Admin › Plugins › BadgARR</b> settings (<b>Set up once</b>).</li>
        <li>Paste this under <b>BadgARR key</b> and the Silo key under <b>Silo API key</b>, then save.</li>
        <li>The plug-in syncs within a minute; this page then shows <b>Synced</b>.</li>
      </ol>
      {children}
    </div>
  );
}

export function ProfileSelect({ profiles, value, onChange, id }: { profiles: ProfileSummary[]; value: string; onChange: (v: string) => void; id?: string }) {
  return (
    <select className="field" id={id} value={value} onChange={(e) => onChange(e.target.value)} aria-label="Profile">
      <option value="">No profile (change nothing)</option>
      {profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
    </select>
  );
}

function ServerCard({ v, profiles, reload }: { v: Server; profiles: ProfileSummary[]; reload: () => void }) {
  const { toast } = useApp();
  const [name, setName] = useState(v.name);
  const [profileId, setProfileId] = useState(v.profileId ? String(v.profileId) : "");
  const [locked, setLocked] = useState(v.locked);
  const [key, setKey] = useState("");
  const dirty = name !== v.name || profileId !== (v.profileId ? String(v.profileId) : "") || locked !== v.locked;
  const r = v.report;
  const save = async () => {
    try {
      await api.put("/api/servers/" + v.id, { name, profileId: profileId ? +profileId : null, locked });
      toast("Saved. Silo picks it up at its next check.");
      reload();
    } catch (e) {
      toast(errText(e));
    }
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
    } catch (e) {
      toast(errText(e));
    }
  };
  return (
    <section className="panel">
      <div className="srow">
        <input className="field" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} aria-label="Server name" />
        <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
      </div>
      <label className="toggle" style={{ marginTop: 10 }}>
        <input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} /> Remove badge images Silo no longer uses
      </label>
      <div className="sstat">
        {v.paused && <span className="pill-s wait">Paused</span>}
        {!v.lastSeen ? (
          <>
            <span className="pill-s wait">Waiting for Silo</span>
            <span className="muted small">The plug-in has not checked in yet. Paste the server's BadgARR key in the plug-in's settings (New key makes one), or pair from Silo and pick “Replace the link of {v.name}”.</span>
          </>
        ) : (
          <>
            {v.pending ? <span className="pill-s wait pulse">Waiting for Silo to apply the change</span> : r ? r.ok ? <span className="pill-s ok">Synced</span> : <span className="pill-s bad">Problem</span> : <span className="pill-s ok">Connected</span>}
            <span className="muted small">Last check {ago(v.lastSeen)}{r?.plugin ? ` · plug-in ${r.plugin}` : ""}</span>
            {r?.message && <div className={"rmsg" + (r.ok ? "" : " bad")}>{r.message}</div>}
            {r?.held && (
              <div className="row" style={{ gap: 8, marginTop: 8 }}>
                <button className="btn primary sm" onClick={approve}>Apply anyway</button>
                <span className="muted small">Lets this version of the profile through, removals and all.</span>
              </div>
            )}
          </>
        )}
      </div>
      <ServerControls v={v} reload={reload} />
      <div className="sbtns">
        <button className="btn primary sm" onClick={save} disabled={!dirty}>Save</button>
        <button className="btn sm" onClick={newKey}>New key</button>
        <button className="btn ghost sm" onClick={remove}>Remove</button>
      </div>
      {key && <KeyBox value={key} />}
    </section>
  );
}

const CHECK_EVERY = [
  { s: 60, label: "1 minute" }, { s: 300, label: "5 minutes" }, { s: 900, label: "15 minutes" }, { s: 3600, label: "1 hour" },
];

/** ServerControls: pause syncing, how often the plug-in checks, and the
 * removal guard (plug-in 0.9.23 or later). Each change is saved at once. */
function ServerControls({ v, reload }: { v: Server; reload: () => void }) {
  const { toast } = useApp();
  const set = async (patch: Partial<Pick<Server, "paused" | "checkSeconds" | "guard">>) => {
    const next = { paused: !!v.paused, checkSeconds: v.checkSeconds || 60, guard: v.guard !== false, ...patch };
    try {
      await api.put(`/api/servers/${v.id}/controls`, next);
      toast(patch.paused !== undefined ? (next.paused ? `${v.name} is paused: Silo keeps its badges as they are.` : `${v.name} syncs again.`) : "Saved.");
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const every = v.checkSeconds || 60;
  return (
    <div className="sctl">
      <div className="sctl-row">
        <span className="sctl-l">Syncing</span>
        <div className="seg" role="group" aria-label={`Syncing for ${v.name}`}>
          <button className={!v.paused ? "on" : ""} aria-pressed={!v.paused} onClick={() => v.paused && set({ paused: false })}>On</button>
          <button className={v.paused ? "on" : ""} aria-pressed={!!v.paused} onClick={() => !v.paused && set({ paused: true })}>Paused</button>
        </div>
      </div>
      <div className="sctl-row">
        <span className="sctl-l">Check BadgARR every</span>
        <select className="field" value={every} onChange={(e) => void set({ checkSeconds: +e.target.value })} aria-label={`How often ${v.name} checks`}>
          {CHECK_EVERY.map((c) => <option key={c.s} value={c.s}>{c.label}</option>)}
        </select>
      </div>
      <label className="toggle small sctl-row" title="When a sync would take away more than half of the badge images Silo shows (from 10 up), the plug-in waits for Apply anyway here.">
        <input type="checkbox" checked={v.guard !== false} onChange={(e) => void set({ guard: e.target.checked })} /> Removal guard: hold back a sync that would remove more than half of this server's badge images
      </label>
      {v.report?.plugin && /^0\.(\d+)\.(\d+)/.test(v.report.plugin) && olderThan(v.report.plugin, "0.9.23") && (
        <p className="muted small" style={{ margin: 0 }}>Pause and the guard need the BadgARR plug-in 0.9.23 or later; this server runs {v.report.plugin}.</p>
      )}
    </div>
  );
}

function olderThan(a: string, b: string): boolean {
  const x = a.split(/[.-]/).map(Number), y = b.split(".").map(Number);
  for (let i = 0; i < 3; i++) if ((x[i] || 0) !== y[i]) return (x[i] || 0) < y[i];
  return false;
}
