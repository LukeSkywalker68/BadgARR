import { useState } from "react";
import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";
import { MediaServers } from "./MediaServers";
import { SiteSettings, type Site } from "./SiteSettings";

type Provider = {
  id: string; name: string; role: string; env: string;
  from: "docker" | "badgarr" | ""; docker: boolean;
  hint?: string;
  status?: { ok: boolean; message: string; at: string };
};
type Loaded = { providers: Provider[]; canEdit: boolean };

const LOOK: Record<string, { mark: string; bg: string; fg?: string; get: string; href: string }> = {
  mdblist: { mark: "M", bg: "#2c6fd1", get: "Your API key is under Preferences on mdblist.com.", href: "https://mdblist.com/preferences/" },
  trakt: { mark: "T", bg: "#c22bd6", get: "Make an app on trakt.tv and copy its client ID.", href: "https://trakt.tv/oauth/applications" },
  tmdb: { mark: "TM", bg: "#0d253f", fg: "#5fd0c8", get: "An API key or read access token from your TMDB account's settings.", href: "https://www.themoviedb.org/settings/api" },
};

/** ConnectionsSection (Settings › Connections): your Silo servers, the
 * services BadgARR gets ratings, logos and posters from, and, for admins,
 * BadgARR's addresses, email and sign-in. Nothing here needs Docker's
 * settings; what is saved here is used instead of them. */
export function ConnectionsSection() {
  const { me } = useApp();
  const admin = !!me.user?.isAdmin;
  const { data, error, reload } = useLoad<Loaded>(() => api.get<Loaded>("/api/connections"), []);
  const site = useLoad<Site | null>(() => (admin ? api.get<Site>("/api/site") : Promise.resolve(null)), [admin]);
  const [open, setOpen] = useState("");
  const shown = data?.providers.find((p) => p.id === open);
  return (
    <>
      <MediaServers />
      {error && <div className="msg bad">{error.message}</div>}
      {data && (
        <section className="conn-group">
          <h3 className="conn-h">Ratings</h3>
          <div className="conn-tiles">
            {data.providers.map((p) => (
              <button key={p.id} className={"conn-tile" + (open === p.id ? " on" : "")} onClick={() => setOpen(open === p.id ? "" : p.id)} aria-expanded={open === p.id}>
                <span className="conn-ico" style={{ background: LOOK[p.id]?.bg, color: LOOK[p.id]?.fg }}>{LOOK[p.id]?.mark}</span>
                <span className="conn-text">
                  <b>{p.name}</b>
                  <span className="conn-st"><i className={p.from ? "on" : ""} /><span>{!p.from ? "Not connected" : p.from === "docker" ? "Connected · from Docker" : "Connected"}</span></span>
                </span>
                <span className="conn-chev" aria-hidden="true">›</span>
              </button>
            ))}
          </div>
          {shown && <ProviderPanel key={shown.id} p={shown} canEdit={data.canEdit} reload={reload} />}
        </section>
      )}
      {site.error && <div className="msg bad">{site.error.message}</div>}
      {site.data && <SiteSettings site={site.data} reload={site.reload} />}
    </>
  );
}

function ProviderPanel({ p, canEdit, reload }: { p: Provider; canEdit: boolean; reload: () => void }) {
  const { toast, reloadMe } = useApp();
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState("");
  const look = LOOK[p.id];
  const test = async () => {
    setBusy("test");
    try {
      const r = await api.post<{ ok: boolean; message: string }>(`/api/connections/${p.id}/test`, {});
      toast(r.message);
      reload();
    } catch (e) {
      toast(errText(e));
    }
    setBusy("");
  };
  const save = async (value: string) => {
    setBusy("save");
    try {
      toast((await api.put<{ message: string }>("/api/connections/" + p.id, { key: value })).message);
      setKey("");
      reload();
      await reloadMe(); // the poster lookup comes with a TMDB key
    } catch (e) {
      toast(errText(e));
      setBusy("");
      return;
    }
    setBusy("");
    if (value) await test(); // say at once whether the key works
  };
  const st = p.status;
  return (
    <div className="conn-panel">
      <div className="row" style={{ gap: 10, alignItems: "center" }}>
        <b className="site-t">{p.name}</b>
        {st && <span className={"pill-s " + (st.ok ? "ok" : "bad")}>{st.ok ? "Working" : "Problem"}</span>}
        {st && <span className="muted small" style={{ marginLeft: "auto" }}>Checked {ago(st.at)}</span>}
      </div>
      <p className="muted" style={{ margin: "8px 0 12px" }}>{p.role}</p>
      {st && !st.ok && <div className="msg bad" style={{ marginBottom: 12 }}>{st.message}</div>}
      {!canEdit ? (
        <p className="muted small" style={{ margin: 0 }}>{p.from ? "Set up by this BadgARR's admin." : "Not set up. This BadgARR's admin can add a key here."}</p>
      ) : (
        <>
          <form
            className="row" style={{ gap: 10, alignItems: "center", flexWrap: "wrap" }}
            onSubmit={(e) => {
              e.preventDefault();
              if (key.trim()) void save(key);
            }}
          >
            <label className="site-l" htmlFor={"key-" + p.id}>{p.id === "trakt" ? "Client ID" : "Key"}</label>
            <input id={"key-" + p.id} className="field" type="password" autoComplete="off" style={{ width: 300, maxWidth: "100%" }} value={key} onChange={(e) => setKey(e.target.value)}
              placeholder={p.from === "badgarr" ? `Saved ${p.hint || ""} · type a new one to replace it` : p.from ? `Docker's ${p.hint || ""} · type one to use instead` : "Paste it here"} />
            <button className="btn primary sm" type="submit" disabled={!!busy || !key.trim()}>{busy === "save" ? "Saving…" : "Save"}</button>
            {p.from && <button className="btn sm" type="button" onClick={test} disabled={!!busy}>{busy === "test" ? "Testing…" : "Test"}</button>}
            {p.from === "badgarr" && (
              <button className="btn ghost sm" type="button" disabled={!!busy}
                onClick={() => confirm(`Remove the ${p.name} key?` + (p.docker ? " BadgARR goes back to Docker's." : "")) && void save("")}>Remove</button>
            )}
          </form>
          <p className="muted small" style={{ margin: "10px 0 0" }}>
            {look && <>{look.get} <a href={look.href} target="_blank" rel="noopener">Open the page</a>. </>}
            {p.from === "docker" ? `In use now: Docker's ${p.env}. A key saved here is used instead.`
              : p.docker ? `Used instead of Docker's ${p.env}. Remove it to go back to Docker's.` : "Kept in BadgARR's database and never shown again."}
          </p>
        </>
      )}
    </div>
  );
}
