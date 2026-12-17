import { useState } from "react";
import { errText } from "../shared/api";
import { api, go, rememberNext, useApp } from "./state";
import type { Profile, ProfileData, ProfileSummary, Server } from "./types";
import { profileFromPack } from "./svg";

/** What to send to Silo: a pack (its profile is reused or made) or a profile. */
export type ApplyWhat =
  | { pack: { url: string; name: string } }
  | { profileId: number; name: string; before?: () => Promise<boolean> }
  | { make: (progress: (t: string) => void) => Promise<number>; name: string };

type Dialog =
  | { step: "pick"; what: ApplyWhat; servers: Server[]; chosen: Set<number> }
  | { step: "busy"; title: string; text: string }
  | { step: "done"; title: string; text: string; profileId?: number }
  | { step: "none"; title: string }
  | { step: "error"; title: string; text: string };

const titleOf = (w: ApplyWhat) => ("pack" in w ? w.pack.name : w.name);

/** useApply sends a pack or a profile to the user's Silo servers: it saves
 * the profile, puts it on the servers, and their plug-ins apply it within a
 * minute. One server goes at once; several are picked in a dialog. */
export function useApply() {
  const { me, toast } = useApp();
  const [dialog, setDialog] = useState<Dialog | null>(null);

  const run = async (what: ApplyWhat, servers: Server[]) => {
    const title = titleOf(what);
    setDialog({ step: "busy", title, text: "Saving…" });
    try {
      let profileId: number;
      if ("pack" in what) {
        const { profiles } = await api.get<{ profiles: ProfileSummary[] }>("/api/profiles");
        const mine = profiles.filter((p) => p.packUrl === what.pack.url).sort((a, b) => b.updated.localeCompare(a.updated))[0];
        if (mine) profileId = mine.id;
        else {
          // A new profile keeps the look (size, ratings, options) of the
          // profile the server shows now.
          let base: Partial<ProfileData> = {};
          const current = servers.find((s) => s.profileId)?.profileId;
          if (current) {
            const p = await api.get<Profile>("/api/profiles/" + current).catch(() => null);
            if (p) {
              const { badgeSize, manageRatings, ratings, enableBadges, replaceExisting, fillCombined, positions, look } = p.data;
              // No look ("Same size for every badge" off) stays off.
              base = { badgeSize, manageRatings, ratings, enableBadges, replaceExisting, fillCombined, positions, look: look ?? null };
            }
          }
          profileId = await profileFromPack(what.pack.url, what.pack.name, (t) => setDialog({ step: "busy", title, text: t }), base);
        }
      } else if ("make" in what) {
        profileId = await what.make((t) => setDialog({ step: "busy", title, text: t }));
      } else {
        profileId = what.profileId;
        if (what.before && !(await what.before())) {
          setDialog(null);
          return;
        }
      }
      setDialog({ step: "busy", title, text: "Sending to Silo…" });
      const r = await api.post<{ message: string }>(`/api/profiles/${profileId}/apply`, { serverIds: servers.map((s) => s.id) });
      setDialog({ step: "done", title, text: r.message, profileId });
      toast(r.message);
    } catch (e) {
      setDialog({ step: "error", title, text: errText(e) });
    }
  };

  const apply = async (what: ApplyWhat) => {
    if (!me.user) {
      rememberNext(location.hash);
      go("#/signin");
      toast("Sign in to send badges to Silo.");
      return;
    }
    const title = titleOf(what);
    setDialog({ step: "busy", title, text: "Looking up your Silo servers…" });
    let servers: Server[];
    try {
      servers = (await api.get<{ servers: Server[] }>("/api/servers")).servers;
    } catch (e) {
      setDialog({ step: "error", title, text: errText(e) });
      return;
    }
    if (!servers.length) return setDialog({ step: "none", title });
    if (servers.length === 1) return run(what, servers);
    const using = "profileId" in what ? servers.filter((s) => s.profileId === what.profileId) : [];
    setDialog({ step: "pick", what, servers, chosen: new Set((using.length ? using : servers).map((s) => s.id)) });
  };

  const close = () => setDialog(null);
  const element = dialog && (
    <div className="modal" role="dialog" aria-modal="true" onClick={(e) => e.target === e.currentTarget && dialog.step !== "busy" && close()}>
      <div className="sheet">
        {dialog.step === "pick" && (
          <>
            <h2>Send “{titleOf(dialog.what)}” to Silo</h2>
            <p className="muted small">Pick the servers that should show it. Each applies it within a minute.</p>
            <div className="stack" style={{ margin: "12px 0" }}>
              {dialog.servers.map((s) => (
                <label key={s.id} className="toggle pickrow">
                  <input type="checkbox" checked={dialog.chosen.has(s.id)} onChange={(e) => {
                    const chosen = new Set(dialog.chosen);
                    e.target.checked ? chosen.add(s.id) : chosen.delete(s.id);
                    setDialog({ ...dialog, chosen });
                  }} />
                  {s.name}
                </label>
              ))}
            </div>
            <div className="sheetbtns">
              <button className="btn primary" disabled={!dialog.chosen.size} onClick={() => run(dialog.what, dialog.servers.filter((s) => dialog.chosen.has(s.id)))}>Apply</button>
              <button className="btn ghost" onClick={close}>Cancel</button>
            </div>
          </>
        )}
        {dialog.step === "busy" && (
          <>
            <h2>{dialog.title}</h2>
            <p className="muted"><span className="spin" /> {dialog.text}</p>
          </>
        )}
        {dialog.step === "done" && (
          <>
            <h2>Sent to Silo</h2>
            <div className="msg ok">{dialog.text}</div>
            <p className="muted small">You can follow it on the Silo servers page, or press <b>Sync now</b> on BadgARR's page in Silo.</p>
            <div className="sheetbtns">
              <button className="btn primary" onClick={close}>Done</button>
              {dialog.profileId && !location.hash.startsWith("#/profile/") && <a className="btn" href={`#/profile/${dialog.profileId}`} onClick={close}>Edit the profile</a>}
              <a className="btn ghost" href="#/servers" onClick={close}>Silo servers</a>
            </div>
          </>
        )}
        {dialog.step === "none" && (
          <>
            <h2>No Silo server yet</h2>
            <p className="muted">Install the BadgARR plug-in in Silo and pair it with this site first; then Apply sends badges there.</p>
            <div className="sheetbtns">
              <a className="btn primary" href="#/servers" onClick={close}>Connect a Silo server</a>
              <button className="btn ghost" onClick={close}>Cancel</button>
            </div>
          </>
        )}
        {dialog.step === "error" && (
          <>
            <h2>{dialog.title}</h2>
            <div className="msg bad">{dialog.text}</div>
            <div className="sheetbtns"><button className="btn" onClick={close}>Close</button></div>
          </>
        )}
      </div>
    </div>
  );
  return { apply, element };
}
