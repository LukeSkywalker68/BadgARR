import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";
import type { ProfileSummary } from "../types";
import { NeedUser } from "../App";

export function Profiles() {
  const { me, toast } = useApp();
  const { data, error, reload } = useLoad(() => (me.user ? api.get<{ profiles: ProfileSummary[] }>("/api/profiles") : Promise.resolve({ profiles: [] })), [me.user]);
  if (!me.user) return <NeedUser what="keep profiles and connect Silo servers" />;
  if (error) return <div className="empty">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  const remove = async (p: ProfileSummary) => {
    if (!confirm(`Delete the profile "${p.name}"? Silo servers using it keep their badges but stop getting changes.`)) return;
    try {
      await api.del("/api/profiles/" + p.id);
      toast("Profile deleted.");
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Profiles</h1>
          <p>A profile is everything one or more Silo servers show: the badge image for each Silo badge value, the badge size and the rating badges.</p>
        </div>
        <a className="btn primary" href="#/">New profile from a pack</a>
      </div>
      <div className="grid">
        {data.profiles.length ? (
          data.profiles.map((p) => (
            <article className="card" key={p.id}>
              <div className="cbody">
                <div className="chead"><h3 title={p.name}><a href={`#/profile/${p.id}`}>{p.name}</a></h3></div>
                <div className="meta">
                  <span>{p.badges} badge values</span>
                  <span className="dot">{p.servers ? `${p.servers} Silo server${p.servers === 1 ? "" : "s"}` : "not on a server yet"}</span>
                </div>
                <div className="note">From {p.packName || p.packUrl || "several packs"}</div>
                <div className="note">Changed {ago(p.updated)}</div>
                <div className="actions">
                  <a className="btn primary" href={`#/profile/${p.id}`}>Edit</a>
                  <button className="btn" onClick={() => remove(p)}>Delete</button>
                </div>
              </div>
            </article>
          ))
        ) : (
          <div className="empty">No profiles yet. Open a pack and press <b>Make a profile</b>.</div>
        )}
      </div>
    </>
  );
}
