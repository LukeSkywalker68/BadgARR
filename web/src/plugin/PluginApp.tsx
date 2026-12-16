import { useCallback, useEffect, useRef, useState } from "react";
import { makeApi, errText } from "../shared/api";
import { ago, until, plural } from "../shared/format";
import { Wordmark } from "../shared/Logo";
import { Icon } from "../shared/icons";
import { Poster, type PosterBadge } from "../shared/Poster";
import type { Current, Job, Status } from "./types";

// Paths are relative: the page lives under /api/v2/plugin-content/plugins/<id>/.
const api = makeApi();

// Approval pages (Silo's /activate, BadgARR's pairing page) open in a small
// window this page closes once the approval went through. A blocked pop-up
// falls back to a new tab.
let approveWindow: Window | null = null;
function popupFeatures() {
  const w = Math.min(520, screen.availWidth), h = Math.min(760, screen.availHeight);
  const left = Math.max(0, Math.round((screen.availWidth - w) / 2)), top = Math.max(0, Math.round((screen.availHeight - h) / 3));
  return `popup=yes,width=${w},height=${h},left=${left},top=${top}`;
}
/** openApprove opens url in the approval window, right away (a click). */
function openApprove(url: string) {
  approveWindow = window.open(url, "badgarr-approve", popupFeatures());
  if (!approveWindow) window.open(url, "_blank");
  else approveWindow.focus();
}
/** preopenApprove opens the window during the click, before the address is
 * known: browsers block pop-ups opened after waiting for a server. */
function preopenApprove() {
  approveWindow = window.open("", "badgarr-approve", popupFeatures());
  try {
    approveWindow?.document.write("<title>BadgARR</title><body style='background:#0e0d14;color:#8f8ba3;font:15px system-ui;display:grid;place-items:center;height:90vh'>Getting a code…</body>");
  } catch {
    /* not ours to write */
  }
}
/** sendApprove points the window opened by preopenApprove at url. */
function sendApprove(url: string) {
  if (approveWindow && !approveWindow.closed) {
    approveWindow.location.href = url;
    approveWindow.focus();
  } else openApprove(url);
}
function closeApprove() {
  try {
    approveWindow?.close();
  } catch {
    /* already gone */
  }
  approveWindow = null;
}

export function PluginApp() {
  const [status, setStatus] = useState<Status | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{ text: string; bad?: boolean } | null>(null);

  const refresh = useCallback(async () => {
    try {
      setStatus(await api.get<Status>("api/status"));
      setError("");
    } catch (e) {
      setError(errText(e));
    }
  }, []);

  // When an approval goes through, close its window and say so here.
  const prev = useRef<Status | null>(null);
  useEffect(() => {
    const p = prev.current;
    prev.current = status;
    if (!p || !status) return;
    if (!(p.silo.method && p.silo.ok) && status.silo.method && status.silo.ok) {
      closeApprove();
      setNote({ text: `Connected to Silo${status.silo.account ? ` as ${status.silo.account}` : ""}.${status.badgarr.linked ? "" : " Next: pair with BadgARR."}` });
    }
    if (!p.badgarr.linked && status.badgarr.linked) {
      closeApprove();
      setNote({ text: `Paired with BadgARR${status.badgarr.server ? ` as “${status.badgarr.server}”` : ""}. ${status.badgarr.profile ? `Applying “${status.badgarr.profile}”…` : "Pick a profile for this server on BadgARR."}` });
    }
  }, [status]);

  // Poll quickly while something is waiting or running.
  const waiting = !!status && (!!status.silo.connect?.state?.match(/pending|opened/) || status.badgarr.pair?.state === "pending" || status.badgarr.running);
  useEffect(() => {
    refresh();
    const t = window.setInterval(refresh, waiting ? 2500 : 30000);
    return () => window.clearInterval(t);
  }, [refresh, waiting]);

  const act = async (name: string, fn: () => Promise<unknown>, done?: string) => {
    setBusy(name);
    setNote(null);
    try {
      await fn();
      if (done) setNote({ text: done });
    } catch (e) {
      setNote({ text: errText(e), bad: true });
    }
    setBusy("");
    refresh();
  };

  return (
    <div className="pwrap">
      <header className="ptop">
        <div className="brand"><Wordmark size={34} /></div>
        <span className="pfor">for Silo</span>
        {status && <span className="pver">v{status.version}</span>}
        <a className="btn ghost sm" href="https://github.com/LukeSkywalker68/BadgARR#readme" target="_blank" rel="noopener"><Icon name="ext" />Help</a>
      </header>
      <p className="pintro muted">
        Packs, profiles, badge size and rating badges are chosen on your BadgARR website. This page connects Silo to it and shows what Silo's posters show now.
      </p>
      {error && <div className="msg bad">{error}</div>}
      {note && <div className={"msg " + (note.bad ? "bad" : "ok")}>{note.text}</div>}
      {status && (
        <>
          <div className="pgrid">
            <SiloCard s={status} busy={busy} act={act} />
            <BadgarrCard s={status} busy={busy} act={act} />
          </div>
          <CurrentCard s={status} />
        </>
      )}
      {!status && !error && <p className="muted">Loading…</p>}
    </div>
  );
}

type Act = (name: string, fn: () => Promise<unknown>, done?: string) => Promise<void>;

function Step({ n, done, title, children, extra }: { n: number; done: boolean; title: string; children: React.ReactNode; extra?: React.ReactNode }) {
  return (
    <section className={"panel pstep" + (done ? " done" : "")}>
      <div className="phd">
        <h2><span className="pnum">{done ? <Icon name="check" /> : n}</span>{title}</h2>
        {extra}
      </div>
      {children}
    </section>
  );
}

function CodeBox({ code, expiresAt, opened, children }: { code: string; expiresAt: string; opened?: boolean; children?: React.ReactNode }) {
  return (
    <div className="pcode">
      <div className="paircode mono">{code}</div>
      <span className="muted small">
        {opened ? "Opened: press Approve there." : "Approve in the window that opened"} · it closes by itself · expires {until(expiresAt)}
      </span>
      <div className="pbtns">{children}</div>
    </div>
  );
}

function SiloCard({ s, busy, act }: { s: Status; busy: string; act: Act }) {
  const silo = s.silo;
  const c = silo.connect;
  const pending = !!c && (c.state === "pending" || c.state === "opened");
  const connected = !!silo.method && silo.ok;
  const openSilo = (path: string) => openApprove(new URL(path, location.origin).toString());
  const start = () => {
    preopenApprove();
    act("connect", async () => {
      try {
        const r = await api.post<{ activatePath: string }>("api/silo/connect");
        sendApprove(new URL(r.activatePath, location.origin).toString());
      } catch (e) {
        closeApprove();
        throw e;
      }
    });
  };
  return (
    <Step n={1} done={connected} title="Connect to Silo"
      extra={silo.method ? <span className={"pill-s " + (silo.ok ? "ok" : "bad")}>{silo.ok ? "Connected" : "Problem"}</span> : <span className="pill-s wait">Not connected</span>}>
      {pending ? (
        <CodeBox code={c!.userCode} expiresAt={c!.expiresAt} opened={c!.state === "opened"}>
          <button className="btn primary" onClick={() => openSilo(c!.activatePath)}>Open Silo to approve</button>
          <button className="btn ghost" disabled={busy === "cancel"} onClick={() => act("cancel", () => api.post("api/silo/cancel"))}>Cancel</button>
        </CodeBox>
      ) : silo.method === "session" ? (
        <>
          {silo.ok && <div className="pok"><Icon name="check" />Connected to Silo{silo.account ? <> as <b>{silo.account}</b></> : null}</div>}
          <p className="pline">BadgARR uses this sign-in to upload badge images and save the Poster badges.</p>
          {silo.message && <div className={"rmsg" + (silo.ok ? "" : " bad")}>{silo.message}</div>}
          <div className="pbtns">
            {!silo.ok && <button className="btn primary" onClick={start} disabled={busy === "connect"}>Connect again</button>}
            <button className="btn ghost sm" disabled={busy === "disconnect"} onClick={() => confirm("Disconnect BadgARR from Silo? It stops changing badges until you connect again.") && act("disconnect", () => api.post("api/silo/disconnect"), "Disconnected from Silo.")}>Disconnect</button>
          </div>
        </>
      ) : (
        <>
          <p className="pline">BadgARR needs your permission to change Silo's poster badges. Press <b>Connect</b>, then <b>Approve</b> in the Silo tab that opens.</p>
          {c && c.state !== "pending" && <div className="rmsg bad">{c.message || (c.state === "denied" ? "The request was denied." : "The code expired before it was approved.")}</div>}
          {silo.message && !silo.message.startsWith("Not connected to Silo yet") && <div className="rmsg bad">{silo.message}</div>}
          <div className="pbtns">
            <button className="btn primary" onClick={start} disabled={busy === "connect"}>{busy === "connect" ? "Starting…" : "Connect to Silo"}</button>
          </div>
        </>
      )}
    </Step>
  );
}

const URL_KEY = "badgarr.url";

function BadgarrCard({ s, busy, act }: { s: Status; busy: string; act: Act }) {
  const b = s.badgarr;
  const p = b.pair;
  const pending = !!p && p.state === "pending";
  const [url, setUrl] = useState(() => localStorage.getItem(URL_KEY) || "");
  const job = useJob(b.running ? b.job : "");
  const pair = (e: React.FormEvent) => {
    e.preventDefault();
    localStorage.setItem(URL_KEY, url.trim());
    preopenApprove();
    act("pair", async () => {
      try {
        const r = await api.post<{ verifyUrl: string }>("api/badgarr/pair", { url: url.trim() });
        sendApprove(r.verifyUrl);
      } catch (e) {
        closeApprove();
        throw e;
      }
    });
  };
  const head = b.linked ? (
    b.running ? <span className="pill-s wait">Syncing</span> : b.ok ? <span className="pill-s ok">Synced</span> : b.lastCheck ? <span className="pill-s bad">Problem</span> : <span className="pill-s wait">Checking</span>
  ) : (
    <span className="pill-s wait">Not paired</span>
  );
  return (
    <Step n={2} done={b.linked && b.ok} title="Pair with BadgARR" extra={head}>
      {pending ? (
        <CodeBox code={p!.userCode} expiresAt={p!.expiresAt}>
          <button className="btn primary" onClick={() => openApprove(p!.verifyUrl)}>Open BadgARR to approve</button>
          <button className="btn ghost" disabled={busy === "pcancel"} onClick={() => act("pcancel", () => api.post("api/badgarr/pair/cancel"))}>Cancel</button>
        </CodeBox>
      ) : b.linked ? (
        <>
          {b.ok && <div className="pok"><Icon name="check" />Paired with BadgARR{b.badgarrUrl ? <> at <b>{b.badgarrUrl.replace(/^https?:\/\//, "")}</b></> : null}</div>}
          <div className="facts pfacts">
            <div className="stat"><b>{b.server || "—"}</b><span>server in BadgARR</span></div>
            <div className="stat"><b>{b.profile || "No profile"}</b><span>profile</span></div>
            <div className="stat"><b>{ago(b.lastCheck)}</b><span>last check{b.nextCheck && !b.running ? ` · next ${until(b.nextCheck)}` : ""}</span></div>
            <div className="stat"><b>{ago(b.lastApplied)}</b><span>last change applied</span></div>
          </div>
          {job && <JobBar job={job} />}
          {b.message && !job && <div className={"rmsg" + (b.ok ? "" : " bad")}>{b.message}</div>}
          <div className="pbtns">
            <button className="btn primary" disabled={b.running || busy === "sync"} onClick={() => act("sync", () => api.post("api/badgarr/sync"))}><Icon name="sync" />Sync now</button>
            {b.badgarrUrl && <a className="btn" href={b.badgarrUrl.replace(/\/$/, "") + "/#/servers"} target="_blank" rel="noopener"><Icon name="ext" />Open BadgARR</a>}
            {b.linked && (
              <button className="btn ghost sm" disabled={busy === "unlink"} onClick={() => confirm("Unpair from BadgARR? Silo keeps the badges it has but stops getting changes.") && act("unlink", () => api.post("api/badgarr/unlink"), "Unpaired from BadgARR.")}>Unpair</button>
            )}
          </div>
        </>
      ) : (
        <>
          <p className="pline">Enter your BadgARR website's address. BadgARR shows a code here; approve it on the website and pick the profile this server shows.</p>
          {p && <div className="rmsg bad">{p.message || (p.state === "denied" ? "The request was denied on BadgARR." : "The code expired before it was approved.")}</div>}
          <form className="pform" onSubmit={pair}>
            <input className="field" type="url" required placeholder="https://badgarr.example.com" value={url} onChange={(e) => setUrl(e.target.value)} aria-label="BadgARR address" />
            <button className="btn primary" disabled={busy === "pair"}>{busy === "pair" ? "Asking…" : "Pair"}</button>
          </form>
        </>
      )}
    </Step>
  );
}

function useJob(id?: string) {
  const [job, setJob] = useState<Job | null>(null);
  const live = useRef(id);
  live.current = id;
  useEffect(() => {
    if (!id) {
      setJob(null);
      return;
    }
    const load = () => api.get<Job>("api/jobs/" + id).then((j) => live.current === id && setJob(j), () => {});
    load();
    const t = window.setInterval(load, 1200);
    return () => window.clearInterval(t);
  }, [id]);
  return job;
}

function JobBar({ job }: { job: Job }) {
  return (
    <div className="pjob">
      <progress value={job.uploaded} max={job.total || 1} />
      <span className="muted small">{job.total ? `Uploading badge images: ${job.uploaded} of ${job.total}` : "Working…"}</span>
    </div>
  );
}

const SCORES: Record<string, string> = { rating_imdb: "8.4", rating_tmdb: "79%", rating_rt: "91%", rating_rt_audience: "88%" };

function CurrentCard({ s }: { s: Status }) {
  const [cur, setCur] = useState<Current | null>(null);
  const [err, setErr] = useState("");
  const stamp = `${s.silo.ok}|${s.badgarr.lastApplied}|${s.badgarr.running}`;
  useEffect(() => {
    if (!s.silo.ok) return;
    api.get<Current>("api/current").then((c) => (setCur(c), setErr("")), (e) => setErr(errText(e)));
  }, [stamp, s.silo.ok]);
  const badges: PosterBadge[] = [];
  if (cur) {
    for (const b of cur.badges.filter((b) => b.enabled && b.values.length)) {
      if (badges.length >= 4) break;
      badges.push({ key: b.id, image: b.values[0].image, text: b.label, position: b.position });
    }
    for (const r of cur.ratings.filter((r) => r.enabled)) badges.push({ key: r.id, image: r.image || undefined, text: r.label.replace(/ \(.*\)$/, ""), position: r.position, score: SCORES[r.id] });
  }
  return (
    <section className="panel">
      <div className="phd">
        <h2>On Silo's posters now</h2>
        {cur && <span className="sub">{cur.images} of {cur.imageLimit} badge images in Silo's library · size {Math.round((cur.level || 1) * 100)}%</span>}
      </div>
      {!s.silo.ok ? (
        <p className="muted" style={{ margin: 0 }}>Connect to Silo to see the badges it shows.</p>
      ) : err ? (
        <div className="rmsg bad">{err}</div>
      ) : !cur ? (
        <p className="muted" style={{ margin: 0 }}>Loading…</p>
      ) : (
        <div className="pnow">
          <Poster badges={badges} level={cur.level} preset={cur.preset} width={200} title="A poster in Silo" />
          <div className="plist">
            {cur.badges.filter((b) => b.enabled || b.values.length).map((b) => (
              <div className="pbadge" key={b.id}>
                <div className="pbh"><b>{b.label}</b><span className={"pill-s " + (b.enabled ? "ok" : "")}>{b.enabled ? "On" : "Off"}</span><span className="muted small">{b.values.length ? plural(b.values.length, "image") : "Silo's own text badges"}</span></div>
                {b.values.length > 0 && (
                  <div className="ptiles">
                    {b.values.map((v) => (
                      <span className="ptile" key={v.key} title={v.key}><img src={v.image} alt={v.key} loading="lazy" /><i>{v.key}</i></span>
                    ))}
                  </div>
                )}
              </div>
            ))}
            {cur.ratings.some((r) => r.enabled) && (
              <div className="pbadge">
                <div className="pbh"><b>Rating badges</b></div>
                <div className="ptiles">
                  {cur.ratings.filter((r) => r.enabled).map((r) => (
                    <span className="ptile" key={r.id} title={r.label}>{r.image ? <img src={r.image} alt={r.label} /> : <span className="ttag" style={{ background: "#2a2735" }}>{r.label}</span>}<i>{r.label.replace(/ \(.*\)$/, "")}</i></span>
                  ))}
                </div>
              </div>
            )}
            {!cur.badges.some((b) => b.enabled || b.values.length) && !cur.ratings.some((r) => r.enabled) && <p className="muted">Silo shows no poster badges yet.</p>}
          </div>
        </div>
      )}
    </section>
  );
}
