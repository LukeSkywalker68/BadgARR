import { useState } from "react";
import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";
import { NeedUser } from "../App";
import { Servers } from "./Servers";

type Provider = {
  id: string; name: string; role: string; env: string;
  from: "docker" | "badgarr" | "";
  hint?: string;
  status?: { ok: boolean; message: string; at: string };
};
type Loaded = { providers: Provider[]; canEdit: boolean };

// The services, by what BadgARR gets from them.
const GROUPS: { title: string; ids: string[] }[] = [
  { title: "Ratings", ids: ["mdblist", "trakt"] },
  { title: "Logos and posters", ids: ["tmdb"] },
];
const LOOK: Record<string, { mark: string; bg: string; fg?: string }> = {
  mdblist: { mark: "M", bg: "#2c6fd1" },
  trakt: { mark: "T", bg: "#c22bd6" },
  tmdb: { mark: "TM", bg: "#0d253f", fg: "#5fd0c8" },
};

/** Connections: your Silo servers, and the services BadgARR gets ratings,
 * logos and posters from. Admins set the services' keys here, unless
 * Docker sets them. */
export function Connections() {
  const { me } = useApp();
  const { data, error, reload } = useLoad<Loaded>(() => (me.user ? api.get<Loaded>("/api/connections") : Promise.resolve({ providers: [], canEdit: false })), [me.user]);
  const [open, setOpen] = useState<string>("");
  if (!me.user) return <NeedUser what="connect Silo servers and services" />;
  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Connections</h1>
          <p>Your Silo servers, and the services BadgARR gets ratings, logos and posters from.</p>
        </div>
      </div>
      <div className="conn-servers">
        <Servers embedded />
      </div>
      {error && <div className="msg bad">{error.message}</div>}
      {data && GROUPS.map((g) => (
        <section key={g.title} className="conn-group">
          <h3 className="conn-h">{g.title}</h3>
          <div className="conn-tiles">
            {g.ids.map((id) => data.providers.find((p) => p.id === id)).filter(Boolean).map((p) => (
              <button key={p!.id} className={"conn-tile" + (open === p!.id ? " on" : "")} onClick={() => setOpen(open === p!.id ? "" : p!.id)} aria-expanded={open === p!.id}>
                <span className="conn-ico" style={{ background: LOOK[p!.id]?.bg, color: LOOK[p!.id]?.fg }}>{LOOK[p!.id]?.mark}</span>
                <span className="conn-text">
                  <b>{p!.name}</b>
                  <span className="conn-st"><i className={p!.from ? "on" : ""} />{p!.from === "docker" ? "Configured · in Docker" : p!.from ? "Configured" : "Not configured"}</span>
                </span>
                <span className="conn-chev" aria-hidden="true">›</span>
              </button>
            ))}
            {g.title === "Logos and posters" && (
              <div className="conn-tile static">
                <span className="conn-ico" style={{ background: "#2b2340" }}>S</span>
                <span className="conn-text"><b>Your Silo</b><span className="conn-st"><i className="on" />Posters and library values, through the plug-in</span></span>
              </div>
            )}
          </div>
          {g.ids.includes(open) && <ProviderPanel p={data.providers.find((p) => p.id === open)!} canEdit={data.canEdit} reload={reload} />}
        </section>
      ))}
      <p className="muted small">Not listed: SIMKL, AniList, MyAnimeList and Kitsu. Silo's rating badges cannot show their scores, so BadgARR would have nowhere to put them.</p>
    </>
  );
}

function ProviderPanel({ p, canEdit, reload }: { p: Provider; canEdit: boolean; reload: () => void }) {
  const { toast } = useApp();
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async (value: string) => {
    setBusy(true);
    try {
      toast((await api.put<{ message: string }>("/api/connections/" + p.id, { key: value })).message);
      setKey("");
      reload();
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const test = async () => {
    setBusy(true);
    try {
      const r = await api.post<{ ok: boolean; message: string }>(`/api/connections/${p.id}/test`, {});
      toast(r.message);
      reload();
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const st = p.status;
  return (
    <div className="conn-panel">
      <div className="row" style={{ gap: 10, alignItems: "center" }}>
        <b style={{ fontSize: 17 }}>{p.name}</b>
        {st && <span className={"pill-s " + (st.ok ? "ok" : "bad")}>{st.ok ? "Working" : "Problem"}</span>}
        {st && <span className="muted small" style={{ marginLeft: "auto" }}>Checked {ago(st.at)}</span>}
      </div>
      <p className="muted" style={{ margin: "8px 0 12px" }}>{p.role}</p>
      {st && !st.ok && <div className="msg bad" style={{ marginBottom: 12 }}>{st.message}</div>}
      {!canEdit ? (
        <p className="muted small" style={{ margin: 0 }}>{p.from ? "Set up by this BadgARR's admin." : "Not set up. This BadgARR's admin can add a key here."}</p>
      ) : p.from === "docker" ? (
        <div className="row" style={{ gap: 10, alignItems: "center" }}>
          <span className="sctl-l">Key</span>
          <span className="muted">Set in Docker ({p.env}){p.hint ? ` · ${p.hint}` : ""}</span>
          <button className="btn sm" onClick={test} disabled={busy}>Test</button>
        </div>
      ) : (
        <div className="row" style={{ gap: 10, alignItems: "center", flexWrap: "wrap" }}>
          <span className="sctl-l">Key</span>
          <input className="field" type="password" autoComplete="off" style={{ width: 300 }} value={key} onChange={(e) => setKey(e.target.value)}
            placeholder={p.from ? `Saved ${p.hint || ""} · type a new one to replace it` : "Paste the key"} aria-label={`${p.name} key`} />
          <button className="btn primary sm" onClick={() => save(key)} disabled={busy || !key.trim()}>Save</button>
          {p.from && <button className="btn sm" onClick={test} disabled={busy}>Test</button>}
          {p.from && <button className="btn ghost sm" onClick={() => confirm(`Remove the ${p.name} key?`) && save("")} disabled={busy}>Remove</button>}
        </div>
      )}
      {canEdit && p.from !== "docker" && (
        <p className="muted small" style={{ margin: "10px 0 0" }}>Kept in BadgARR's database and never shown again. Setting {p.env} in Docker takes its place.</p>
      )}
    </div>
  );
}
