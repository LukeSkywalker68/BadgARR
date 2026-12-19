import { useRef, useState } from "react";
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
