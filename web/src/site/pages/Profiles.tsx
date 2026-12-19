import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";
import { profileBody, type Profile, type ProfileSummary } from "../types";
import { NeedUser } from "../App";

export function Profiles() {
  const { me, toast } = useApp();
  const { data, error, reload } = useLoad(() => (me.user ? api.get<{ profiles: ProfileSummary[] }>("/api/profiles") : Promise.resolve({ profiles: [] })), [me.user]);
  if (!me.user) return <NeedUser what="keep profiles and connect Silo servers" />;
  if (error) return <div className="empty">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  // Export: the whole profile as a file, to keep, share or move to another
  // BadgARR. Import makes a new profile from one.
  const exportOne = async (p: ProfileSummary) => {
    try {
      const full = await api.get<Profile>("/api/profiles/" + p.id);
      const file = { badgarr: "profile", format: 1, exported: new Date().toISOString(), name: full.name, packUrl: full.packUrl, packName: full.packName, data: full.data };
      const a = document.createElement("a");
      a.href = URL.createObjectURL(new Blob([JSON.stringify(file)], { type: "application/json" }));
      a.download = `${full.name.replace(/[^\w .-]+/g, "_").trim() || "profile"}.badgarr.json`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    } catch (e) {
      toast(errText(e));
    }
  };
  const copyAs = async (name: string, packUrl: string, packName: string, data: Profile["data"]) => {
    // A name already in use gets a number.
    const taken = new Set((await api.get<{ profiles: ProfileSummary[] }>("/api/profiles")).profiles.map((x) => x.name));
    let n = name, i = 2;
    while (taken.has(n)) n = `${name} (${i++})`;
    return api.post<Profile>("/api/profiles", profileBody(n, packUrl, packName, data));
  };
  const duplicate = async (p: ProfileSummary) => {
    try {
      const full = await api.get<Profile>("/api/profiles/" + p.id);
      const made = await copyAs(`${full.name} (copy)`, full.packUrl, full.packName, full.data);
      toast(`Made "${made.name}".`);
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const importFile = async (f: File | undefined) => {
    if (!f) return;
    try {
      const file = JSON.parse(await f.text());
      if (file?.badgarr !== "profile" || !file.data || typeof file.name !== "string") throw new Error("This is not a profile exported from BadgARR.");
      if (file.format > 1) throw new Error("This profile comes from a newer BadgARR; update this one first.");
      toast(`Importing "${file.name}"…`);
      const made = await copyAs(file.name, file.packUrl || "", file.packName || "", file.data);
      toast(`Imported "${made.name}".`);
      location.hash = `#/profile/${made.id}`;
    } catch (e) {
      toast(e instanceof SyntaxError ? "This file is not a profile exported from BadgARR." : errText(e));
    }
  };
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
        <label className="btn" title="A .badgarr.json file from Export">
          Import a profile…
          <input type="file" accept=".json,application/json" hidden onChange={(e) => { void importFile(e.target.files?.[0]); e.target.value = ""; }} />
        </label>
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
                  <button className="btn" onClick={() => exportOne(p)} title="Download it as a file, to keep or move to another BadgARR">Export</button>
                  <button className="btn" onClick={() => duplicate(p)}>Duplicate</button>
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
