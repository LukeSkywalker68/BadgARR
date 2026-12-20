import { useEffect, useRef, useState } from "react";
import { copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { Icon } from "../../shared/icons";
import { api, useApp } from "../state";
import type { ProfileSummary } from "../types";

export const REPOSITORY_URL = "https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json";

export function CopyBox({ value, label }: { value: string; label: string }) {
  const { toast } = useApp();
  return (
    <div className="copybox">
      <input className="field mono" readOnly value={value} aria-label={label} onFocus={(e) => e.target.select()} />
      <button className="btn sm" type="button" onClick={() => copyText(value, toast, "Copied.")} title="Copy"><Icon name="copy" /></button>
    </div>
  );
}

export function Connect() {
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
export function AddWithKey({ profiles, reload }: { profiles: ProfileSummary[]; reload: () => void }) {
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

type CodeStart = { id: string; userCode: string; verifyUrl: string; qr: string; expiresAt: string; interval: number };
type SignInAnswer = { status: "pending" | "connected" | "denied" | "expired"; opened?: boolean; message?: string };

const SILO_ADDRESS = "badgarr.siloAddress";

/** SignInToSilo connects a server the way Silo's apps sign in (Moonfin,
 * Silo's TV apps): a code approved on Silo's /activate page, or the Silo
 * account's password. BadgARR then sets the BadgARR plug-in up (its
 * BadgARR key and a Silo API key, as Set up once does by hand) and signs
 * out of Silo (silosignin.go). */
export function SignInToSilo({ profiles, reload }: { profiles: ProfileSummary[]; reload: () => void }) {
  const [silo, setSilo] = useState(() => localStorage.getItem(SILO_ADDRESS) || "");
  const [name, setName] = useState("");
  const [profileId, setProfileId] = useState<string>(profiles[0] ? String(profiles[0].id) : "");
  const [locked, setLocked] = useState(true);
  const [how, setHow] = useState<"code" | "password">("code");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState<CodeStart | null>(null);
  const [wait, setWait] = useState<SignInAnswer | null>(null);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [busy, setBusy] = useState(false);
  const waiting = useRef<string>("");
  // The page reloads its list now and then; the wait goes on regardless.
  const reloadRef = useRef(reload);
  reloadRef.current = reload;

  const form = () => ({ silo, name, profileId: profileId ? +profileId : null, locked });
  const remember = () => localStorage.setItem(SILO_ADDRESS, silo.trim());

  // Waits for the code's approval at the pace Silo asks for.
  useEffect(() => {
    if (!code) return;
    waiting.current = code.id;
    let gone = false;
    let timer = 0;
    const tick = async () => {
      try {
        const r = await api.post<SignInAnswer>("/api/silo/signin/poll", { id: code.id });
        if (gone) return;
        if (r.status === "pending") {
          setWait(r);
          timer = window.setTimeout(tick, code.interval * 1000);
          return;
        }
        waiting.current = "";
        setCode(null);
        if (r.status === "connected") {
          setDone(r.message || "Connected.");
          reloadRef.current();
        } else setError(r.message || "The code expired: get a new one.");
      } catch (e) {
        if (gone) return;
        waiting.current = "";
        setCode(null);
        setError(errText(e));
      }
    };
    timer = window.setTimeout(tick, code.interval * 1000);
    return () => {
      gone = true;
      window.clearTimeout(timer);
    };
  }, [code]);
  // Closing the window stops a code that is still waiting.
  useEffect(() => () => {
    if (waiting.current) void api.post("/api/silo/signin/cancel", { id: waiting.current }).catch(() => undefined);
  }, []);

  const getCode = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    setWait(null);
    try {
      setCode(await api.post<CodeStart>("/api/silo/signin/code", form()));
      remember();
    } catch (err) {
      setError(errText(err));
    } finally {
      setBusy(false);
    }
  };
  const cancel = async () => {
    const id = waiting.current;
    waiting.current = "";
    setCode(null);
    setWait(null);
    if (id) await api.post("/api/silo/signin/cancel", { id }).catch(() => undefined);
  };
  const signIn = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await api.post<SignInAnswer>("/api/silo/signin/password", { ...form(), username, password });
      setPassword("");
      remember();
      setDone(r.message || "Connected.");
      reload();
    } catch (err) {
      setError(errText(err));
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <section className="panel">
        <div className="phd"><h2>Sign in to Silo</h2></div>
        <div className="cfg-card ok">
          <b>{done}</b>
          <span className="muted small">BadgARR signed out of Silo again. The plug-in now has its own BadgARR key and Silo API key, as Set up once gives it; this page shows Synced once it has checked in.</span>
        </div>
        <button className="btn sm" style={{ marginTop: 10, alignSelf: "flex-start" }} onClick={() => (setDone(""), setName(""))}>Connect another</button>
      </section>
    );
  }
  const fields = (
    <>
      <input className="field" type="text" inputMode="url" placeholder="Silo's address, such as https://silo.example.com" required value={silo} onChange={(e) => setSilo(e.target.value)} aria-label="Silo's address" />
      <input className="field" placeholder="Name, such as Living room" maxLength={60} required value={name} onChange={(e) => setName(e.target.value)} aria-label="Name" />
      <ProfileSelect profiles={profiles} value={profileId} onChange={setProfileId} />
      <label className="toggle"><input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} /> Remove badge images Silo no longer uses</label>
    </>
  );
  return (
    <section className="panel">
      <div className="phd"><h2>Sign in to Silo</h2><span className="tag hl">Easiest</span></div>
      <p className="muted small" style={{ margin: "0 0 12px" }}>
        Like Silo's apps: approve a code in Silo, or use your Silo administrator's username and password. BadgARR then sets up the BadgARR plug-in in Silo
        (its BadgARR key and a Silo API key) and signs out. It keeps neither your password nor Silo's sign-in. Install the plug-in in Silo first:
      </p>
      <CopyBox value={REPOSITORY_URL} label="Plug-in repository" />
      <div className="seg ss-how" role="group" aria-label="How to sign in">
        <button type="button" className={how === "code" ? "on" : ""} aria-pressed={how === "code"} onClick={() => (setHow("code"), setError(""))} disabled={!!code}>Sign in with a code</button>
        <button type="button" className={how === "password" ? "on" : ""} aria-pressed={how === "password"} onClick={() => (setHow("password"), setError(""))} disabled={!!code}>Password</button>
      </div>
      {how === "code" ? (
        <form className="stack" onSubmit={getCode}>
          {!code && fields}
          {!code ? (
            <button className="btn primary" type="submit" disabled={busy}>{busy ? "Asking Silo…" : "Get a code"}</button>
          ) : (
            <div className="ss-code">
              <span className="muted small">
                Scan the QR code with your phone, or open Silo's activate page on any device where you are signed in to Silo, and enter this code. It
                connects <b>{name}</b> at {silo}.
              </span>
              <b className="ss-digits" aria-label={"Code " + code.userCode}>{code.userCode}</b>
              {code.qr && <img className="ss-qr" src={"data:image/svg+xml;charset=utf-8," + encodeURIComponent(code.qr)} alt="QR code for Silo's activate page" width={168} height={168} />}
              <a className="btn" href={code.verifyUrl} target="_blank" rel="noopener noreferrer">Open Silo's activate page</a>
              <span className="muted small"><span className="spin" />{wait?.opened ? "The code was opened in Silo: waiting for Approve…" : "Waiting for approval in Silo…"}</span>
              <button className="btn sm" type="button" onClick={() => void cancel()}>Cancel</button>
            </div>
          )}
        </form>
      ) : (
        <form className="stack" onSubmit={signIn} autoComplete="off">
          {fields}
          <input className="field" name="silo-username" placeholder="Silo username" required value={username} onChange={(e) => setUsername(e.target.value)} aria-label="Silo username" autoComplete="off" />
          <input className="field" name="silo-password" type="password" placeholder="Silo password" required value={password} onChange={(e) => setPassword(e.target.value)} aria-label="Silo password" autoComplete="new-password" />
          <button className="btn primary" type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in and connect"}</button>
        </form>
      )}
      {error && <div className="msg bad" style={{ marginTop: 10 }}>{error}</div>}
    </section>
  );
}

/** KeyBox shows a server's BadgARR key once, with where it goes. */
export function KeyBox({ value, children }: { value: string; children?: React.ReactNode }) {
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
