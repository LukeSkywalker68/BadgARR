import { useEffect, useRef, useState, type ReactNode } from "react";
import { errText } from "../shared/api";
import { plural } from "../shared/format";
import { Poster } from "../shared/Poster";
import { ArtImg } from "./ArtImg";
import { useArtRedraw } from "./art";
import { copyAs } from "./copyProfile";
import { usePosters } from "./posters";
import { posterBadgesOf, withLibrary, type Shown } from "./profileKit";
import { api, useApp, useLoad } from "./state";
import type { Assignment, Kit, Profile, RatingIconsState, Server } from "./types";

/** A version in the list; id 0 is the profile as it is now. */
type Row = { id: number; saved: string; what: string; badges: number; added: number; replaced: number; removed: number; backTo?: string };
type Changes = { added: string[]; replaced: string[]; removed: string[]; other: { what: string; from: string; to: string }[] };
type Version = { profile: Profile; changes: Changes };

/** A Silo server whose removal guard holds back what the profile went back to. */
export type Held = { id: number; server: string };

// Changes listed before "Show all", and how many of them may be settings
// when badges change too.
const FEW = 6, FEW_SETTINGS = 3;

/** when says a time as people do: "Today, 09:12", "22 Dec, 18:05". */
function when(iso: string): string {
  const d = new Date(iso), now = new Date();
  const days = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 86_400_000);
  const day = days === 0 ? "Today" : days === 1 ? "Yesterday" : d.toLocaleDateString(undefined, { day: "numeric", month: "short", ...(d.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }) });
  return `${day}, ${d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })}`;
}
/** inside is when() within a sentence: "today, 09:12". */
const inside = (iso: string) => when(iso).replace(/^(Today|Yesterday)/, (d) => d.toLowerCase());

/** stamp is a time for a name, which has no today: "24 Dec 2026, 09:12". */
const stamp = (iso: string) => new Date(iso).toLocaleString(undefined, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });

/** counts says what a version changed: "31 added, 12 replaced". */
function counts(r: Row): string {
  const parts = [r.added && `${r.added} added`, r.replaced && `${r.replaced} replaced`, r.removed && `${r.removed} removed`].filter(Boolean);
  return parts.length ? parts.join(", ") : plural(r.badges, "badge");
}

const byTarget = (p: Profile) => Object.fromEntries(p.data.assignments.map((a) => [a.target, a])) as Record<string, Assignment>;

const shownOf = (p: Profile, assigned: Record<string, Assignment>): Shown => ({
  assigned, look: p.data.look || null, positions: p.data.positions || {}, badgeOn: p.data.badgeOn || {}, order: p.data.order || [],
  manageRatings: p.data.manageRatings, ratings: p.data.ratings || [],
});

/** ProfileHistory (a profile's History tab) lists its versions, compares one
 * with the profile as it is, and goes back to it. */
export function ProfileHistory({ id, kit, icons, dirty, held, onBack }: {
  id: number; kit: Kit; icons: RatingIconsState | null;
  dirty: boolean; // the Badges tab has changes that are not saved
  held: Held[]; // from going back just before
  onBack: (held: Held[]) => void; // the profile went back to a version
}) {
  const { data, error } = useLoad(async () => {
    const [now, list, servers] = await Promise.all([
      api.get<Profile>("/api/profiles/" + id),
      api.get<{ versions: Row[]; keep: number }>(`/api/profiles/${id}/versions`),
      api.get<{ servers: Server[] }>("/api/servers").then((r) => r.servers.filter((s) => s.profileId === id), () => []),
    ]);
    return { now, servers, ...list };
  }, [id]);
  const [picked, setPicked] = useState<number>();
  const [approved, setApproved] = useState(false);
  const compare = useRef<HTMLDivElement>(null);
  if (error) return <div className="msg bad">{error.message}</div>;
  if (!data) return <p className="muted">Loading the history…</p>;
  const { now, versions, keep, servers } = data;
  // The version before this one, until another is picked.
  const pick = versions.find((v) => v.id === picked) || versions[1];
  // Servers that check in and are not paused say whether they show it yet.
  const live = servers.filter((s) => s.lastSeen && !s.paused);
  const waiting = live.some((s) => s.pending);
  const stopped = waiting && !approved && (held.length > 0 || live.some((s) => s.report?.held));
  const inSilo = !live.length ? "Now" : stopped ? "Held back" : waiting ? "On its way to Silo" : "In Silo now";
  const choose = (v: Row) => {
    setPicked(v.id);
    // On a small screen the comparison is under the list.
    if (matchMedia("(max-width: 1100px)").matches) compare.current?.scrollIntoView({ block: "start" });
  };
  return (
    <>
      {held.length > 0 && <HeldNote held={held} done={approved} onDone={() => setApproved(true)} />}
      <div className="hist">
        <section className="panel" aria-label="Saved versions">
          <div className="phd"><h2>Saved versions</h2><span className="sub">The newest {keep} are kept</span></div>
          <div className="hist-list">
            {versions.map((v) => {
              const body = (
                <>
                  <b>{v.backTo ? `Back to ${inside(v.backTo)}` : v.what}</b>
                  <span>{when(v.saved)} · {counts(v)}</span>
                  {v.id === 0 && <i className={"pill-s " + (stopped ? "wait" : "ok")}>{inSilo}</i>}
                </>
              );
              return v.id === 0
                ? <div key={0} className="hist-row now">{body}</div>
                : <button key={v.id} className={"hist-row" + (v === pick ? " on" : "")} aria-pressed={v === pick} onClick={() => choose(v)}>{body}</button>;
            })}
          </div>
          <p className="muted small" style={{ margin: "14px 0 0" }}>
            {versions.length > 1 ? "Each save that changes something adds a version." : "No earlier version yet: from now on, each save that changes something adds one."} They are part of BadgARR's backups.
          </p>
        </section>
        <div ref={compare} className="hist-compare">
          {pick && <Compare key={pick.id} id={id} row={pick} now={now} kit={kit} icons={icons} dirty={dirty} used={live.length > 0} onBack={onBack} />}
        </div>
      </div>
    </>
  );
}

/** Compare shows what going back to a version changes. */
function Compare({ id, row, now, kit: plain, icons, dirty, used, onBack }: {
  id: number; row: Row; now: Profile; kit: Kit; icons: RatingIconsState | null; dirty: boolean; used: boolean; onBack: (held: Held[]) => void;
}) {
  const { toast } = useApp();
  const { silo, samples, style } = usePosters();
  const { data, error } = useLoad(() => api.get<Version>(`/api/profiles/${id}/versions/${row.id}`), [id, row.id]);
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState("");
  const [narrow, setNarrow] = useState(() => matchMedia("(max-width: 640px)").matches);
  useEffect(() => {
    const m = matchMedia("(max-width: 640px)");
    const on = () => setNarrow(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  useArtRedraw();
  if (error) return <div className="msg bad">{error.message}</div>;
  if (!data) return <section className="panel"><p className="muted" style={{ margin: 0 }}>Loading this version…</p></section>;

  const then = data.profile, ch = data.changes;
  // Values that only one of the two has an image for have a name here too.
  const kit = withLibrary(plain, {}, [...now.data.assignments, ...then.data.assignments]);
  const was = byTarget(then), is = byTarget(now);
  const place = Object.fromEntries(kit.targets.map((t, i) => [t.badge + "|" + t.key, kit.order.indexOf(t.badge) * 1e5 + i]));
  const sorted = (list: string[]) => [...list].sort((a, b) => place[a] - place[b]);
  const targets = sorted([...ch.replaced, ...ch.added, ...ch.removed]);
  const label = (target: string) => {
    const badge = target.slice(0, target.indexOf("|")), key = target.slice(badge.length + 1);
    return `${kit.badges[badge] || badge}: ${kit.targets.find((t) => t.badge === badge && t.key === key)?.label || key}`;
  };
  // Both posters show the same value of a badge: one that changed, if any.
  const changed = [...sorted(ch.replaced), ...sorted([...ch.added, ...ch.removed])];
  const value = (badge: string) => {
    const of = (t: string) => t.startsWith(badge + "|");
    return (changed.find(of) || sorted(Object.keys(is)).find(of) || "").slice(badge.length + 1);
  };
  const sample = silo.find((p) => p.image) || samples[0];
  const poster = (p: Profile, assigned: Record<string, Assignment>) => (
    <Poster badges={posterBadgesOf(shownOf(p, assigned), kit, icons, sample?.ratings, value)} level={p.data.badgeSize || 1} silo={sample?.style || style} width={narrow ? 146 : 184} title={sample?.title || "Preview"} image={sample?.image} />
  );
  const badge = (a: Assignment | undefined, p: Profile) => (a ? <ArtImg a={a} look={p.data.look || null} /> : "Silo's text");
  const settings = ch.other.map((o) => ({ key: o.what, what: o.what, from: o.from as ReactNode, to: o.to as ReactNode }));
  const badges = targets.map((t) => ({ key: t, what: label(t), from: badge(is[t], now), to: badge(was[t], then) }));
  const rows = [...settings, ...badges];
  const few = badges.length ? [...settings.slice(0, FEW_SETTINGS), ...badges].slice(0, FEW) : settings.slice(0, FEW);

  const back = async () => {
    if (dirty && !confirm("The changes you have not saved on the Badges tab are lost. Go back anyway?")) return;
    setBusy("back");
    try {
      await api.post(`/api/profiles/${id}/versions/${row.id}/restore`, {});
      // A server's removal guard may hold this back: say so here.
      const pv = await api.get<{ servers: { id: number; server: string; held: boolean }[] }>(`/api/profiles/${id}/preview`).catch(() => null);
      toast(`Back to ${inside(row.saved)}.`);
      onBack((pv?.servers || []).filter((s) => s.held).map((s) => ({ id: s.id, server: s.server })));
    } catch (e) {
      toast(errText(e));
      setBusy("");
    }
  };
  const copy = async () => {
    setBusy("copy");
    try {
      const made = await copyAs(`${then.name} (${stamp(row.saved)})`, then.packUrl, then.packName, then.data);
      toast(`Made the profile “${made.name}”.`);
    } catch (e) {
      toast(errText(e));
    }
    setBusy("");
  };
  return (
    <section className="panel" aria-label="Compare">
      <div className="phd"><h2>Going back to {inside(row.saved)}</h2><span className="sub">{targets.length ? `${plural(targets.length, "badge")} change${targets.length === 1 ? "s" : ""}` : rows.length ? plural(rows.length, "setting") : ""}</span></div>
      <div className="hist-pair">
        <figure><figcaption>Now</figcaption>{poster(now, is)}</figure>
        <figure><figcaption>{when(row.saved)}</figcaption>{poster(then, was)}</figure>
      </div>
      {rows.length ? (
        <div className="hist-diffs">
          {(all ? rows : few).map((r) => (
            <div key={r.key} className="hist-diff">
              <span>{r.what}</span><span className="vimg">{r.from}</span><span aria-label="becomes">→</span><span className="vimg">{r.to}</span>
            </div>
          ))}
          {!all && rows.length > few.length && <button className="btn ghost sm" onClick={() => setAll(true)}>Show all {rows.length}</button>}
        </div>
      ) : (
        <p className="muted small" style={{ margin: "0 0 14px" }}>It looks the same as now.</p>
      )}
      <div className="row" style={{ gap: 8 }}>
        <button className="btn primary" onClick={back} disabled={!!busy}>{busy === "back" ? "Going back…" : "Go back to this version"}</button>
        <button className="btn" onClick={copy} disabled={!!busy} title="Make a new profile from this version; this one stays as it is">{busy === "copy" ? "Copying…" : "Keep it as a copy"}</button>
      </div>
      <p className="muted small" style={{ margin: "12px 0 0" }}>
        {used ? "Silo shows it within a minute. " : ""}Going back adds a version too, so you can undo it.
      </p>
    </section>
  );
}

/** HeldNote: servers whose removal guard waits for a yes. */
function HeldNote({ held, done, onDone }: { held: Held[]; done: boolean; onDone: () => void }) {
  const { toast } = useApp();
  const names = held.map((h) => h.server).join(", ");
  const approve = async () => {
    try {
      for (const h of held) await api.post(`/api/servers/${h.id}/approve`, {});
      onDone();
    } catch (e) {
      toast(errText(e));
    }
  };
  if (done) return <div className="msg ok hist-note">{names} applies it within a minute.</div>;
  return (
    <div className="msg warn hist-note">
      The removal guard of {names} holds this back, as it removes more than half of the badge images Silo shows.
      <div style={{ marginTop: 10 }}><button className="btn sm" onClick={approve}>Apply anyway</button></div>
    </div>
  );
}
