import { useEffect, useState } from "react";
import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";
import { Avatar, NeedUser, useSignOut } from "../App";
import { AlertsSection } from "./Alerts";
import { BackupsSection } from "./Backups";
import { ConnectionsSection } from "./Connections";
import { InvitationsSection } from "./Invitations";
import { LogsSection } from "./Logs";
import { TwoStepPanel } from "./TwoStep";
import { PasswordPanel } from "./Password";
import { applyTheme, THEMES, useTheme } from "../theme";
import { DESIGNS, setDesign, useDesign } from "../design";
import type { ProfileSummary, Server } from "../types";

export type SettingsSection = "account" | "security" | "invitations" | "connections" | "alerts" | "logs" | "backups";

const SECTIONS: { id: SettingsSection; label: string; admin?: boolean }[] = [
  { id: "account", label: "Account" },
  { id: "security", label: "Security" },
  { id: "invitations", label: "Invitations", admin: true },
  { id: "connections", label: "Connections" },
  { id: "alerts", label: "Alerts" },
  { id: "logs", label: "Logs" },
  { id: "backups", label: "Backups", admin: true },
];

/** What each section is for, under the page's title. */
const ABOUT: Record<SettingsSection, string> = {
  account: "Your account, how BadgARR looks in this browser, and what is left to set up.",
  security: "Your password, two-step sign-in and the browsers signed in to your account.",
  invitations: "Who can make an account on this BadgARR: invite people with a link, an email or a code.",
  connections: "Your Silo servers and the services BadgARR works with. Nothing here needs Docker's settings.",
  alerts: "Where your Silo servers' troubles reach you, and which ones do.",
  logs: "What your Silo servers' plug-ins and this browser ran into. Keys, sign-in codes, sync links and email names are hidden.",
  backups: "Copies of BadgARR's data, and bringing one back.",
};

/** Settings: the account with the setup checklist, sign-in, connections,
 * alerts, logs and backups. #/account, #/connections, #/servers and #/logs
 * open their sections too. */
export function Settings({ section = "account" }: { section?: SettingsSection }) {
  const { me } = useApp();
  const shown = section;
  if (!me.user) return <NeedUser what={section === "connections" ? "connect Silo servers and services" : section === "logs" ? "see logs" : "see your settings"} />;
  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Settings</h1>
          <p>{ABOUT[shown]}</p>
        </div>
      </div>
      <nav className="stabs" aria-label="Settings sections">
        {SECTIONS.filter((s) => !s.admin || me.user!.isAdmin).map((s) => (
          <a key={s.id} href={s.id === "account" ? "#/settings" : "#/settings/" + s.id} className={shown === s.id ? "on" : ""} aria-current={shown === s.id ? "page" : undefined}>
            {s.label}
          </a>
        ))}
      </nav>
      {shown === "account" && <AccountSection />}
      {shown === "security" && <SecuritySection />}
      {shown === "invitations" && <InvitationsSection />}
      {shown === "connections" && <ConnectionsSection />}
      {shown === "alerts" && <AlertsSection />}
      {shown === "logs" && <LogsSection />}
      {shown === "backups" && <BackupsSection />}
    </>
  );
}

function AccountSection() {
  const { me, favorites, reloadMe, toast } = useApp();
  const signOut = useSignOut();
  const u = me.user!;
  const [name, setName] = useState(u.name);
  const [username, setUsername] = useState(u.username || "");
  const [busy, setBusy] = useState(false);
  const dirty = name !== u.name || username !== (u.username || "");
  const save = async () => {
    setBusy(true);
    try {
      await api.put("/api/account", { name, username });
      await reloadMe();
      toast("Saved.");
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const since = u.created && !u.created.startsWith("0001-") ? new Date(u.created).toLocaleDateString(undefined, { year: "numeric", month: "long", day: "numeric" }) : "";
  return (
    <>
      <SetupChecklist />
      <section className="panel acct" aria-label="Account">
        <div className="acct-head">
          <Avatar user={u} size={56} />
          <div className="grow">
            <b>{u.name || u.username || u.email}</b>
            <span>{u.username ? `@${u.username} · ` : ""}{u.email}</span>
          </div>
          <button className="btn ghost" onClick={() => void signOut()}>Sign out</button>
        </div>
        <div className="acct-edit">
          <label>
            <span>Name</span>
            <input className="field" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} placeholder="Shown to you" />
          </label>
          <label>
            <span>Username</span>
            <input className="field" value={username} maxLength={30} autoCapitalize="none" spellCheck={false} onChange={(e) => setUsername(e.target.value.trim())} placeholder="Signs in like your email" />
          </label>
          <button className="btn primary sm" onClick={save} disabled={!dirty || busy}>Save</button>
        </div>
        <p className="muted small" style={{ margin: "0 0 14px" }}>A username is 3 to 30 letters, digits, dots, dashes or underscores, unique on this BadgARR. You can sign in with it instead of your email; the code still goes to your email.</p>
        <dl className="acct-facts">
          <div><dt>Email</dt><dd>{u.email}</dd></div>
          <div><dt>Role</dt><dd>{u.isAdmin ? "Admin" : "Member"}</dd></div>
          {since && <div><dt>Member since</dt><dd>{since}</dd></div>}
          <div><dt>Favorites</dt><dd><a href="#/favorites">{favorites.size} {favorites.size === 1 ? "pack" : "packs"}</a></dd></div>
          <div><dt>BadgARR</dt><dd>{me.version}</dd></div>
        </dl>
      </section>
      <Appearance />
    </>
  );
}

/** Appearance: the design, and light or dark or as this device is set; kept in this browser. */
function Appearance() {
  const [theme, setTheme] = useTheme();
  const design = useDesign();
  return (
    <section className="panel" aria-label="Appearance">
      <div className="phd"><h2>Appearance</h2><span className="sub">For this browser</span></div>
      <div className="sctl-row">
        <span className="sctl-l">Design</span>
        <div className="seg" role="group" aria-label="Design">
          {DESIGNS.map((d) => (
            <button key={d.id} className={design === d.id ? "on" : ""} aria-pressed={design === d.id} onClick={() => void setDesign(d.id).then(() => applyTheme())}>{d.label}</button>
          ))}
        </div>
        <span className="muted small">{design === "new" ? "Packs shown like films, and a preview beside what you edit." : ""}</span>
      </div>
      <div className="sctl-row">
        <span className="sctl-l">Theme</span>
        <div className="seg" role="group" aria-label="Theme">
          {THEMES.map((t) => (
            <button key={t.id} className={theme === t.id ? "on" : ""} aria-pressed={theme === t.id} onClick={() => setTheme(t.id)}>{t.label}</button>
          ))}
        </div>
        <span className="muted small">{theme === "device" ? "Light or dark, as this device is set." : ""}</span>
      </div>
    </section>
  );
}

/** newer says whether release version a (0.9.22, v0.9.22) is after b. */
function newer(a: string, b: string): boolean {
  const parse = (v: string) => /^v?(\d+)\.(\d+)\.(\d+)/.exec(v)?.slice(1).map(Number);
  const x = parse(a), y = parse(b);
  if (!x || !y) return false;
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] > y[i];
  return false;
}

/** SetupChecklist: pack → profile → Silo server → first sync, and a note
 * for each server whose plug-in is older than this BadgARR. */
function SetupChecklist() {
  const { me } = useApp();
  const { data } = useLoad(async () => {
    const [p, s] = await Promise.all([api.get<{ profiles: ProfileSummary[] }>("/api/profiles"), api.get<{ servers: Server[] }>("/api/servers")]);
    return { profiles: p.profiles, servers: s.servers };
  }, []);
  if (!data) return null;
  const { profiles, servers } = data;
  const first = profiles[0];
  const synced = servers.find((s) => s.report?.ok);
  const steps = [
    { done: profiles.length > 0, label: "Pick a badge pack", note: first?.packName, href: "#/" },
    { done: profiles.length > 0, label: "Make a profile", note: first && `${first.name} · ${first.badges} badge values`, href: "#/profiles" },
    { done: servers.length > 0, label: "Connect a Silo server", note: servers.map((s) => s.name).join(", "), href: "#/settings/connections" },
    { done: !!synced, label: "First sync", note: synced?.report?.at && ago(synced.report.at), href: "#/settings/logs" },
  ];
  const done = steps.filter((s) => s.done).length;
  const behind = servers.filter((s) => s.report?.plugin && newer(me.version, s.report.plugin));
  return (
    <section className="panel setup" aria-label="Setup">
      <div className="phd"><h2>Setup</h2><span className="sub">{done === steps.length ? "All set" : `${done} of ${steps.length} done`}</span></div>
      <ol className="setup-steps">
        {steps.map((s) => (
          <li key={s.label} className={s.done ? "done" : ""}>
            <span className="setup-dot" aria-hidden="true">{s.done ? "✓" : ""}</span>
            {s.done ? <span>{s.label}</span> : <a href={s.href}>{s.label}</a>}
            {s.done && s.note && <span className="muted small">{s.note}</span>}
          </li>
        ))}
      </ol>
      {behind.map((s) => (
        <div key={s.id} className="msg warn" style={{ marginTop: 10 }}>
          Plug-in update: <b>{s.name}</b> runs {s.report!.plugin}; {me.version.replace(/^v/, "")} is out. Silo updates it by itself when "Update automatically" is on, or under Silo › Plug-ins.
        </div>
      ))}
    </section>
  );
}

type Session = { id: string; browser: string; created: string; lastSeen: string; current: boolean };

/** SecuritySection: the browsers signed in to this account. */
function SecuritySection() {
  const { toast } = useApp();
  const [list, setList] = useState<Session[] | null>(null);
  const [error, setError] = useState("");
  const load = () => api.get<{ sessions: Session[] }>("/api/sessions").then((r) => (setList(r.sessions), setError("")), (e) => setError(errText(e)));
  useEffect(() => {
    void load();
  }, []);
  const end = async (s: Session) => {
    try {
      await api.del("/api/sessions/" + s.id);
      toast(`Signed out ${s.browser}.`);
      void load();
    } catch (e) {
      toast(errText(e));
    }
  };
  const others = async () => {
    try {
      toast((await api.post<{ message: string }>("/api/sessions/others/sign-out", {})).message);
      void load();
    } catch (e) {
      toast(errText(e));
    }
  };
  return (
    <>
    <PasswordPanel />
    <TwoStepPanel />
    <section className="panel" aria-label="Signed-in browsers">
      <div className="phd"><h2>Signed-in browsers</h2><span className="sub">Every browser where this account is signed in</span></div>
      {error && <div className="msg bad">{error}</div>}
      {!list && !error && <p className="muted">Loading…</p>}
      {list && (
        <div className="sess-list">
          {list.map((s) => (
            <div key={s.id} className="sess">
              <div className="grow">
                <b>{s.browser}</b>{s.current && <span className="muted"> · this browser</span>}
                <div className="muted small">Signed in {ago(s.created)} · {s.current ? "active now" : `active ${ago(s.lastSeen)}`}</div>
              </div>
              {!s.current && <button className="btn ghost sm" onClick={() => end(s)}>Sign out</button>}
            </div>
          ))}
        </div>
      )}
      {list && list.length > 1 && <button className="btn sm" style={{ marginTop: 12 }} onClick={others}>Sign out everywhere else</button>}
      <p className="muted small" style={{ margin: "12px 0 0" }}>A sign-in lasts 30 days. Lost a device? Sign it out here; it has to sign in again with a code.</p>
    </section>
    </>
  );
}
