import { useRef, useState } from "react";
import { ago } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";

type Backup = { name: string; kind: "auto" | "manual" | "safety"; size: number; at: string };
type Loaded = { backups: Backup[]; nightly: boolean; keep: number; folder: string };

const KIND: Record<Backup["kind"], string> = { auto: "Nightly", manual: "Made by hand", safety: "Before a restore" };
const KEEP = [3, 7, 14, 30];

function size(n: number): string {
  if (n < 1024 * 1024) return `${Math.max(1, Math.round(n / 1024))} KB`;
  return `${(n / 1024 / 1024).toFixed(n < 10 * 1024 * 1024 ? 1 : 0)} MB`;
}

function when(at: string): string {
  return new Date(at).toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** BackupsSection (Settings, admins): nightly copies of BadgARR's database,
 * made by hand, downloaded, deleted or restored. */
export function BackupsSection() {
  const { me, toast } = useApp();
  const { data, error, reload } = useLoad<Loaded>(() => api.get<Loaded>("/api/backups"), []);
  const [busy, setBusy] = useState("");
  const file = useRef<HTMLInputElement>(null);
  if (!me.user?.isAdmin) return <div className="empty">Only an admin can see and restore backups.</div>;
  if (error) return <div className="msg bad">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  const settings = async (nightly: boolean, keep: number) => {
    try {
      await api.put("/api/backups/settings", { nightly, keep });
      toast(nightly ? `Nightly backups on; the newest ${keep} are kept.` : "Nightly backups off.");
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  const make = async () => {
    setBusy("make");
    try {
      const b = await api.post<Backup>("/api/backups");
      toast(`Backup made (${size(b.size)}).`);
      reload();
    } catch (e) {
      toast(errText(e));
    }
    setBusy("");
  };
  const remove = async (b: Backup) => {
    if (!confirm(`Delete the backup from ${when(b.at)}? It cannot be brought back.`)) return;
    try {
      await api.del("/api/backups/" + encodeURIComponent(b.name));
      toast("Deleted.");
      reload();
    } catch (e) {
      toast(errText(e));
    }
  };
  // After a restore: the account may be another, so load everything again.
  const restored = (r: { message: string; signedIn: boolean }) => {
    alert(r.message + (r.signedIn ? "" : " You are signed out, as this backup has your account under another address or not at all; sign in again."));
    location.hash = r.signedIn ? "#/settings/backups" : "#/signin";
    location.reload();
  };
  const restore = async (b: Backup) => {
    if (!confirm(`Restore the backup from ${when(b.at)}?\n\nBadgARR's accounts, profiles, Silo servers and settings become what they were then. A safety copy of everything as it is now is saved first, so you can go back.`)) return;
    setBusy(b.name);
    try {
      restored(await api.post("/api/backups/" + encodeURIComponent(b.name) + "/restore"));
    } catch (e) {
      toast(errText(e));
      reload();
    }
    setBusy("");
  };
  const upload = async (f: File) => {
    if (!confirm(`Restore “${f.name}” (${size(f.size)})?\n\nBadgARR's accounts, profiles, Silo servers and settings become the file's. A safety copy of everything as it is now is saved first, so you can go back.`)) return;
    setBusy("upload");
    try {
      const res = await fetch("/api/backups/restore", { method: "POST", credentials: "same-origin", headers: { "X-Badgarr": "1", "Content-Type": "application/octet-stream" }, body: f });
      const out = await res.json().catch(() => null);
      if (!res.ok) throw new Error(out?.error || `Request failed (${res.status})`);
      restored(out);
    } catch (e) {
      toast(errText(e));
      reload();
    }
    setBusy("");
  };
  const newest = data.backups.find((b) => b.kind === "auto");
  return (
    <>
      <section className="panel" aria-label="Backup settings">
        <div className="phd"><h2>Backups</h2><span className="sub">Copies of BadgARR's database: accounts, profiles, Silo servers, settings and keys</span></div>
        <div className="sctl-row">
          <span className="sctl-l">Nightly backup</span>
          <div className="seg" role="group" aria-label="Nightly backup">
            <button className={data.nightly ? "on" : ""} aria-pressed={data.nightly} onClick={() => settings(true, data.keep)}>On</button>
            <button className={!data.nightly ? "on" : ""} aria-pressed={!data.nightly} onClick={() => settings(false, data.keep)}>Off</button>
          </div>
          <span className="muted small">{data.nightly ? (newest ? `Last one ${ago(newest.at)}; the next after 03:00.` : "The first one is made within a few minutes.") : "Only the backups you make by hand."}</span>
        </div>
        <div className="sctl-row" style={{ marginTop: 10 }}>
          <span className="sctl-l">Keep</span>
          <select className="field" style={{ width: "auto" }} value={data.keep} onChange={(e) => settings(data.nightly, +e.target.value)} aria-label="Nightly backups kept">
            {KEEP.map((n) => <option key={n} value={n}>the newest {n} nightly backups</option>)}
          </select>
        </div>
        <p className="muted small" style={{ margin: "12px 0 0" }}>
          They are saved in <code>{data.folder}</code> on the server, inside BadgARR's data folder. Backups you make by hand and safety copies stay until you delete them. A backup holds your keys, alert addresses and sign-in secrets, so keep downloaded copies private.
        </p>
        <div className="row" style={{ gap: 8, marginTop: 14, flexWrap: "wrap" }}>
          <button className="btn primary" onClick={make} disabled={!!busy}>{busy === "make" ? "Making a backup…" : "Make a backup now"}</button>
          <button className="btn" onClick={() => file.current?.click()} disabled={!!busy}>{busy === "upload" ? "Restoring…" : "Restore from a file…"}</button>
          <input ref={file} type="file" accept=".db,.sqlite,.sqlite3,application/vnd.sqlite3,application/x-sqlite3" hidden onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void upload(f);
          }} />
        </div>
      </section>
      <section className="panel" aria-label="Saved backups">
        <div className="phd"><h2>Saved backups</h2><span className="sub">{data.backups.length} {data.backups.length === 1 ? "backup" : "backups"}</span></div>
        {data.backups.length === 0 ? (
          <p className="muted" style={{ margin: 0 }}>None yet.</p>
        ) : (
          <div className="sess-list">
            {data.backups.map((b) => (
              <div key={b.name} className="sess bk">
                <div className="grow">
                  <b>{when(b.at)}</b> <span className={"pill-s" + (b.kind === "safety" ? " wait" : "")}>{KIND[b.kind]}</span>
                  <div className="muted small">{size(b.size)} · {ago(b.at)}</div>
                </div>
                <a className="btn sm" href={"/api/backups/" + encodeURIComponent(b.name)} download={b.name}>Download</a>
                <button className="btn sm" onClick={() => restore(b)} disabled={!!busy}>{busy === b.name ? "Restoring…" : "Restore"}</button>
                <button className="btn ghost sm" onClick={() => remove(b)} disabled={!!busy}>Delete</button>
              </div>
            ))}
          </div>
        )}
      </section>
    </>
  );
}
