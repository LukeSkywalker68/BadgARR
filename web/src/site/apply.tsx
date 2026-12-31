import { useRef, useState } from "react";
import { errText } from "../shared/api";
import { api, go, useApp } from "./state";
import type { Profile, ProfileData, ProfileSummary, Server } from "./types";
import { profileFromPack } from "./svg";

/** What to send to Silo: a pack (its profile is reused or made) or a profile. */
export type ApplyWhat =
  | { pack: { url: string; name: string } }
  | { profileId: number; name: string; before?: () => Promise<boolean> }
  | { make: (progress: (t: string) => void) => Promise<number>; name: string };

/** What sending a profile would change on one server (GET /api/profiles/{id}/preview). */
type Preview = {
  server: string; id: number; first: boolean; images: number;
  added: string[]; removed: string[]; changed: string[]; moved: string[]; order: boolean; on: string[]; off: string[];
  size?: number[]; ratings: boolean; paused: boolean; held: boolean; guard: boolean;
};

type Dialog =
  | { step: "pick"; what: ApplyWhat; servers: Server[]; chosen: Set<number> }
  | { step: "preview"; title: string; previews: Preview[] }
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
  // The preview's answer: send, send past the removal guard, or cancel.
  const answer = useRef<((a: "send" | "anyway" | "cancel") => void) | null>(null);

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
              const { badgeSize, manageRatings, ratings, enableBadges, replaceExisting, fillCombined, positions, badgeOn, imageOnly, order, look } = p.data;
              // No look ("Same size for every badge" off) stays off.
              base = { badgeSize, manageRatings, ratings, enableBadges, replaceExisting, fillCombined, positions, badgeOn, imageOnly, order, look: look ?? null };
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
      // What it would change on each server, compared with what that server
      // applied last; the removal guard's verdict included.
      setDialog({ step: "busy", title, text: "Comparing with what Silo shows…" });
      const pv = await api.get<{ servers: Preview[] }>(`/api/profiles/${profileId}/preview?servers=${servers.map((s) => s.id).join(",")}`).catch(() => null);
      let anyway = false;
      if (pv?.servers.length) {
        const a = await new Promise<"send" | "anyway" | "cancel">((res) => {
          answer.current = res;
          setDialog({ step: "preview", title, previews: pv.servers });
        });
        answer.current = null;
        if (a === "cancel") {
          setDialog(null);
          return;
        }
        anyway = a === "anyway";
      }
      setDialog({ step: "busy", title, text: "Sending to Silo…" });
      const r = await api.post<{ message: string }>(`/api/profiles/${profileId}/apply`, { serverIds: servers.map((s) => s.id) });
      if (anyway) for (const p of pv!.servers.filter((x) => x.held)) await api.post(`/api/servers/${p.id}/approve`, {});
      setDialog({ step: "done", title, text: r.message, profileId });
      toast(r.message);
    } catch (e) {
      setDialog({ step: "error", title, text: errText(e) });
    }
  };

  const apply = async (what: ApplyWhat) => {
    if (!me.user) {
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

  // Closing the preview cancels the send.
  const close = () => {
    answer.current?.("cancel");
    setDialog(null);
  };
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
        {dialog.step === "preview" && <PreviewSheet title={dialog.title} previews={dialog.previews} onAnswer={(a) => answer.current?.(a)} />}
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
            <p className="muted small">You can follow it under Settings › Connections, or press <b>Sync now</b> on BadgARR's page in Silo.</p>
            <div className="sheetbtns">
              <button className="btn primary" onClick={close}>Done</button>
              {dialog.profileId && !location.hash.startsWith("#/profile/") && <a className="btn" href={`#/profile/${dialog.profileId}`} onClick={close}>Edit the profile</a>}
              <a className="btn ghost" href="#/settings/connections" onClick={close}>Silo servers</a>
            </div>
          </>
        )}
        {dialog.step === "none" && (
          <>
            <h2>No Silo server yet</h2>
            <p className="muted">Install the BadgARR plug-in in Silo and pair it with this site first; then Apply sends badges there.</p>
            <div className="sheetbtns">
              <a className="btn primary" href="#/settings/connections" onClick={close}>Connect a Silo server</a>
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

const few = (list: string[], n = 6) => list.slice(0, n).join(", ") + (list.length > n ? ` and ${list.length - n} more` : "");

/** PreviewSheet: per server, what Sync now changes in Silo. */
function PreviewSheet({ title, previews, onAnswer }: { title: string; previews: Preview[]; onAnswer: (a: "send" | "anyway" | "cancel") => void }) {
  const held = previews.some((p) => p.held);
  return (
    <>
      <h2>Sync now: what changes in Silo</h2>
      <p className="muted small" style={{ marginTop: 0 }}>“{title}”, compared with what each server applied last.</p>
      <div className="stack" style={{ gap: 12, margin: "12px 0" }}>
        {previews.map((p) => {
          const lines: React.ReactNode[] = [];
          if (p.first) lines.push(<div key="f">First sync from BadgARR (or the server's plug-in is older than 0.9.23): {p.images} badge images.</div>);
          else {
            if (p.added.length) lines.push(<div key="a"><b className="pv-plus">+{p.added.length}</b> badge images ({few(p.added)})</div>);
            if (p.removed.length) lines.push(<div key="r"><b className="pv-minus">−{p.removed.length}</b> badge images ({few(p.removed)})</div>);
            if (p.changed.length) lines.push(<div key="c"><b>{p.changed.length}</b> changed ({few(p.changed)})</div>);
            if (p.moved.length) lines.push(<div key="m">Moved: {p.moved.join(", ")}</div>);
            if (p.order) lines.push(<div key="o">Badge order changes</div>);
            if (p.on.length) lines.push(<div key="on">Turned on: {p.on.join(", ")}</div>);
            if (p.off.length) lines.push(<div key="off">Turned off: {p.off.join(", ")}</div>);
            if (p.size) lines.push(<div key="s">Badge size: {Math.round(p.size[0] * 100) || "Silo's"}{p.size[0] ? "%" : ""} → {Math.round(p.size[1] * 100) || "Silo's"}{p.size[1] ? "%" : ""}</div>);
            if (p.ratings) lines.push(<div key="rt">Rating badges change</div>);
            if (!lines.length) lines.push(<div key="n" className="muted">No change from what it applied last; it applies it again.</div>);
          }
          return (
            <div key={p.id} className="pv-server">
              <b>{p.server}</b>
              <div className="pv-lines">{lines}</div>
              {p.paused && <div className="msg warn" style={{ marginTop: 8 }}>Paused: Silo keeps its badges until you resume syncing on Connections.</div>}
              {p.held && <div className="msg warn" style={{ marginTop: 8 }}>The removal guard will hold this back: it removes {p.removed.length} badge images, more than half of what Silo shows.</div>}
            </div>
          );
        })}
      </div>
      <div className="sheetbtns">
        <button className="btn primary" onClick={() => onAnswer("send")}>{held ? "Send (the guard holds it)" : "Send to Silo"}</button>
        {held && <button className="btn" onClick={() => onAnswer("anyway")}>Send and apply anyway</button>}
        <button className="btn ghost" onClick={() => onAnswer("cancel")}>Cancel</button>
      </div>
    </>
  );
}
