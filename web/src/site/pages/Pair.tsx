import { useState } from "react";
import { ago, until } from "../../shared/format";
import { errText } from "../../shared/api";
import { Logo } from "../../shared/Logo";
import { api, rememberNext, useApp, useLoad } from "../state";
import type { Pairing, ProfileSummary, Server } from "../types";
import { ProfileSelect } from "./Servers";

/** PairPage approves a Silo server that shows a pairing code. */
export function PairPage({ code }: { code: string }) {
  const { me } = useApp();
  if (!me.user)
    return (
      <div className="auth">
        <div className="panel pairhead">
          <Logo size={44} />
          <h1>Connect a Silo server</h1>
          <p className="muted">Sign in to BadgARR to approve code <b className="mono">{code.replace(/^(\d{4})(\d{4})$/, "$1-$2")}</b>.</p>
          <a className="btn primary block" href="#/signin" onClick={() => rememberNext(location.hash)}>Sign in</a>
        </div>
      </div>
    );
  // Keyed by the code: the plug-in reuses one window for every code, so a new
  // code must not inherit the last one's request, choices or decision.
  return <Approve key={code} code={code} />;
}

type Loaded = { req: Pairing; servers: Server[]; profiles: ProfileSummary[] };

function Approve({ code }: { code: string }) {
  const { toast } = useApp();
  const { data, error } = useLoad<Loaded>(async () => {
    const [req, s, p] = await Promise.all([
      api.get<Pairing>("/api/pair?code=" + encodeURIComponent(code)),
      api.get<{ servers: Server[] }>("/api/servers"),
      api.get<{ profiles: ProfileSummary[] }>("/api/profiles"),
    ]);
    return { req, servers: s.servers, profiles: p.profiles };
  }, [code]);
  const [target, setTarget] = useState("new");
  const [name, setName] = useState<string | null>(null);
  const [profileId, setProfileId] = useState<string | null>(null);
  // null: as the server being replaced has it, or on for a new server.
  const [lockedChoice, setLocked] = useState<boolean | null>(null);
  const [done, setDone] = useState<"" | "approved" | "denied">("");
  const [busy, setBusy] = useState(false);

  if (error)
    return (
      <div className="auth">
        <div className="panel pairhead">
          <Logo size={44} />
          <h1>Connect a Silo server</h1>
          <div className="msg bad">{error.message}</div>
          <a className="btn block" href="#/settings/connections">Silo servers</a>
        </div>
      </div>
    );
  if (!data) return <p className="muted">Looking up the code…</p>;
  const { req, servers, profiles } = data;
  const existing = servers.find((s) => String(s.id) === target);
  const nm = name ?? (existing ? existing.name : req.name);
  const pid = profileId ?? (existing ? (existing.profileId ? String(existing.profileId) : "") : profiles[0] ? String(profiles[0].id) : "");
  const locked = lockedChoice ?? (existing ? existing.locked : true);
  const open = req.status === "pending" && !done;

  const decide = async (approve: boolean) => {
    setBusy(true);
    try {
      if (approve) await api.post("/api/pair/approve", { code, serverId: existing ? existing.id : 0, name: nm, profileId: pid ? +pid : null, locked });
      else await api.post("/api/pair/deny", { code });
      setDone(approve ? "approved" : "denied");
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };

  return (
    <div className="auth wide">
      <div className="panel pairhead">
        <Logo size={44} />
        <h1>{done === "approved" ? "Silo server connected" : done === "denied" ? "Request denied" : "Connect a Silo server?"}</h1>
        <div className="paircode mono">{req.code}</div>
        <p className="muted small" style={{ margin: 0 }}>Check that Silo shows this same code.</p>
        <div className="facts pairfacts">
          <div className="stat"><b>{req.name}</b><span>asks to connect</span></div>
          <div className="stat"><b>{req.plugin || "?"}</b><span>plug-in version</span></div>
          <div className="stat"><b className="mono">{req.ip}</b><span>from address</span></div>
          <div className="stat"><b>{ago(req.requested)}</b><span>{open ? `expires ${until(req.expires)}` : "requested"}</span></div>
        </div>
        {req.silo && <p className="muted small" style={{ margin: 0 }}>Silo address: <span className="mono">{req.silo}</span></p>}

        {done === "approved" && (
          <div className="msg ok">Approved: “{nm}” is connected. The plug-in picks up its link within a few seconds and applies the profile; you can close this window.</div>
        )}
        {done === "denied" && <div className="msg">The request was denied; that Silo server is not connected. You can close this window.</div>}
        {done && <CloseRow />}
        {!done && req.status !== "pending" && (
          <div className="msg bad">
            This code was {req.status === "expired" ? "not approved in time" : "already used"}. Start again in Silo.
          </div>
        )}

        {open && (
          <div className="stack" style={{ textAlign: "left" }}>
            <label className="lbl" htmlFor="pair-target">Connect as</label>
            <select className="field" id="pair-target" value={target} onChange={(e) => (setTarget(e.target.value), setName(null), setProfileId(null), setLocked(null))} aria-label="Server">
              <option value="new">A new server</option>
              {servers.map((s) => <option key={s.id} value={s.id}>Replace the link of “{s.name}”</option>)}
            </select>
            <label className="lbl" htmlFor="pair-name">Name</label>
            <input className="field" id="pair-name" value={nm} maxLength={60} onChange={(e) => setName(e.target.value)} aria-label="Server name" />
            <label className="lbl" htmlFor="pair-profile">Profile</label>
            <ProfileSelect id="pair-profile" profiles={profiles} value={pid} onChange={setProfileId} />
            {!profiles.length && <p className="muted small" style={{ margin: 0 }}>You have no profile yet: connect now and pick one later, or <a href="#/">make one from a pack</a> first.</p>}
            <label className="toggle"><input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} /> Remove badge images Silo no longer uses</label>
            <div className="pairbtns">
              <button className="btn primary" disabled={busy} onClick={() => decide(true)}>Approve</button>
              <button className="btn ghost" disabled={busy} onClick={() => decide(false)}>Deny</button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

/** CloseRow closes a window Silo opened for the approval; a tab the browser
 * will not close says so instead. */
function CloseRow() {
  const [tried, setTried] = useState(false);
  return (
    <div className="pairbtns">
      <button className="btn primary" onClick={() => (window.close(), setTried(true))}>Close this window</button>
      <a className="btn ghost" href="#/settings/connections">Silo servers</a>
      {tried && <p className="muted small" style={{ gridColumn: "1 / -1", margin: 0 }}>Your browser kept this tab open: close it yourself, then go back to Silo.</p>}
    </div>
  );
}
