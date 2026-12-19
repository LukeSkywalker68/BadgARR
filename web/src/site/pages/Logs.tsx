import { useEffect, useMemo, useState } from "react";
import { clearFailedRequests, errText, failedRequests, type FailedRequest } from "../../shared/api";
import { Icon } from "../../shared/icons";
import { api, useApp } from "../state";
import { NeedUser } from "../App";

type Entry = { time: string; level: "info" | "warn" | "error"; msg: string };
type ServerLogs = {
  id: number; name: string; lastSeen?: string; entries: Entry[];
  report?: { ok: boolean; message: string; plugin: string; at: string };
};
type LogsState = { version: string; servers: ServerLogs[]; site?: Entry[]; keepDays?: number };
/** A line shown once for a run of the same message: n times, from first to last. */
type Shown = Entry & { n: number; first: string };
const KEEP_DAYS = [1, 7, 30, 90, 365];

const when = (t: string) => {
  const d = new Date(t);
  return Number.isNaN(d.getTime()) ? t : d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
};
const LEVEL: Record<string, string> = { info: "INFO", warn: "WARN", error: "ERROR" };

/** Logs gathers what went wrong: each Silo server's plug-in lines, the
 * requests that failed in this browser, and (for admins) this BadgARR's
 * own lines. Secrets are hidden before anything is kept. */
export function LogsPage() {
  const { me, toast } = useApp();
  const [data, setData] = useState<LogsState | null>(null);
  const [error, setError] = useState("");
  const [problems, setProblems] = useState(false);
  const [server, setServer] = useState("all");
  const [search, setSearch] = useState("");
  const [fold, setFold] = useState(true);
  const [bundling, setBundling] = useState(false);
  const [browser, setBrowser] = useState<FailedRequest[]>(failedRequests);
  const load = () => {
    setBrowser(failedRequests());
    api.get<LogsState>("/api/logs").then(
      (d) => (setData(d), setError("")),
      (e) => setError(errText(e)),
    );
  };
  useEffect(() => {
    if (me.user) load();
  }, [me.user]);

  const q = search.trim().toLowerCase();
  const keep = (e: Entry) => (!problems || e.level !== "info") && (!q || e.msg.toLowerCase().includes(q));
  const show = (list: Entry[]) => folded(list.filter(keep), fold);
  const text = useMemo(() => logText(data, browser), [data, browser]);
  if (!me.user) return <NeedUser what="see logs" />;

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      toast("Logs copied.");
    } catch {
      toast("Copying is not allowed here; use Download.");
    }
  };
  const setKeep = async (days: number) => {
    try {
      await api.put("/api/logs/settings", { keepDays: days });
      toast(`Log lines are kept for ${days === 1 ? "1 day" : days + " days"}.`);
      load();
    } catch (e) {
      toast(errText(e));
    }
  };
  // The support bundle: logs, server reports, profile settings and versions
  // in one .zip, with secrets and addresses hidden.
  const bundle = async () => {
    setBundling(true);
    try {
      const res = await fetch("/api/logs/bundle", {
        method: "POST", credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-Badgarr": "1" },
        body: JSON.stringify({ browser: failedRequests() }),
      });
      if (!res.ok) throw new Error(`The bundle could not be made (${res.status}).`);
      const a = document.createElement("a");
      a.href = URL.createObjectURL(await res.blob());
      a.download = (res.headers.get("Content-Disposition") || "").match(/filename="([^"]+)"/)?.[1] || "badgarr-support.zip";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    } catch (e) {
      toast(errText(e));
    }
    setBundling(false);
  };
  const download = () => {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
    a.download = `badgarr-logs-${new Date().toISOString().slice(0, 16).replace(/[:T]/g, "-")}.txt`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };

  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Logs</h1>
          <p className="muted" style={{ margin: "6px 0 0" }}>
            What your Silo servers' plug-ins, this browser{data?.site ? " and this BadgARR" : ""} ran into. Keys, sign-in codes, sync links and email names are hidden.
          </p>
        </div>
        <div className="row" style={{ gap: 8, alignItems: "center" }}>
          <button className="btn sm" onClick={load}><Icon name="sync" />Refresh</button>
          <button className="btn sm" onClick={copy} disabled={!data}><Icon name="copy" />Copy</button>
          <button className="btn sm" onClick={download} disabled={!data}>Download</button>
          <button className="btn primary sm" onClick={bundle} disabled={bundling} title="A .zip for a bug report: logs, server reports, profile settings and versions, with keys, codes, links, email names and addresses hidden">
            {bundling ? "Making…" : "Support bundle"}
          </button>
        </div>
      </div>
      <div className="log-filters">
        {data && data.servers.length > 1 && (
          <select className="field" value={server} onChange={(e) => setServer(e.target.value)} aria-label="Silo server">
            <option value="all">All servers</option>
            {data.servers.map((v) => <option key={v.id} value={String(v.id)}>{v.name}</option>)}
          </select>
        )}
        <div className="seg" role="group" aria-label="Which lines">
          <button className={!problems ? "on" : ""} aria-pressed={!problems} onClick={() => setProblems(false)}>All</button>
          <button className={problems ? "on" : ""} aria-pressed={problems} onClick={() => setProblems(true)}>Problems</button>
        </div>
        <input className="field" type="search" placeholder="Search lines" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search lines" />
        <label className="toggle small" title="Show a run of the same line once, with how many times it came"><input type="checkbox" checked={fold} onChange={(e) => setFold(e.target.checked)} /> Fold repeats</label>
        {data?.site && (
          <label className="small muted keep">
            Keep lines for
            <select className="field" value={data.keepDays || 30} onChange={(e) => void setKeep(+e.target.value)} aria-label="Keep log lines for">
              {KEEP_DAYS.map((d) => <option key={d} value={d}>{d === 1 ? "1 day" : `${d} days`}</option>)}
            </select>
          </label>
        )}
      </div>
      {error && <div className="msg bad">{error}</div>}
      {!data && !error && <p className="muted">Loading the logs…</p>}

      {data && (
        <section className="panel">
          <div className="phd"><h2>Silo servers</h2><span className="sub">Sent by the BadgARR plug-in (0.9.21 or later) about once a minute</span></div>
          {data.servers.length === 0 && <p className="muted small" style={{ margin: 0 }}>No Silo server yet. Add one under <a href="#/connections">Connections</a>.</p>}
          {data.servers.filter((v) => server === "all" || String(v.id) === server).map((v) => (
            <div key={v.id} className="log-server">
              <h3>
                {v.name}
                {v.report?.plugin && <span className="muted small"> · plug-in {v.report.plugin}</span>}
                {v.lastSeen && <span className="muted small"> · last check {when(v.lastSeen)}</span>}
              </h3>
              {v.report && (
                <div className={"msg " + (v.report.ok ? "ok" : "bad")} style={{ whiteSpace: "pre-wrap" }}>
                  Last sync ({when(v.report.at)}): {v.report.message}
                </div>
              )}
              <LogList entries={show(v.entries)} empty={v.entries.length ? (q ? "No line matches." : "No problems logged.") : "Nothing sent yet: the plug-in sends its lines after its next check (0.9.21 or later)."} />
            </div>
          ))}
        </section>
      )}

      <section className="panel">
        <div className="phd">
          <h2>This browser</h2>
          <span className="sub">Requests from this tab that failed, and who refused them</span>
          {browser.length > 0 && <button className="btn ghost sm" onClick={() => (clearFailedRequests(), setBrowser([]))}>Clear</button>}
        </div>
        {browser.length === 0 ? (
          <p className="muted small" style={{ margin: 0 }}>No failed request in this tab.</p>
        ) : (
          <div className="log-list">
            {[...browser].reverse().map((f, i) => (
              <div key={i} className="log-row lv-error">
                <span className="log-time">{when(f.time)}</span>
                <span className="log-lv">{f.status || "—"}</span>
                <span className="log-msg"><b>{f.method} {f.path}</b> · {f.note}</span>
              </div>
            ))}
          </div>
        )}
      </section>

      {data?.site && (
        <section className="panel">
          <div className="phd"><h2>This BadgARR</h2><span className="sub">Its own lines since it started (admins only) · {data.version}</span></div>
          <LogList entries={show(data.site)} empty={q ? "No line matches." : "Nothing logged."} />
        </section>
      )}
    </>
  );
}

/** folded: oldest first in, newest first out; with fold, a run of the
 * same message and level is one line that says how many times it came. */
function folded(list: Entry[], fold: boolean): Shown[] {
  const out: Shown[] = [];
  for (const e of list) {
    const last = out[out.length - 1];
    if (fold && last && last.msg === e.msg && last.level === e.level) {
      last.n++;
      last.time = e.time;
    } else out.push({ ...e, n: 1, first: e.time });
  }
  return out.reverse();
}

function LogList({ entries, empty }: { entries: Shown[]; empty: string }) {
  if (!entries.length) return <p className="muted small" style={{ margin: 0 }}>{empty}</p>;
  return (
    <div className="log-list">
      {entries.map((e, i) => (
        <div key={i} className={"log-row lv-" + e.level}>
          <span className="log-time">{when(e.time)}</span>
          <span className="log-lv">{LEVEL[e.level] || e.level}</span>
          <span className="log-msg">{e.msg}{e.n > 1 && <span className="log-n" title={`From ${when(e.first)}`}> ×{e.n} since {when(e.first)}</span>}</span>
        </div>
      ))}
    </div>
  );
}

/** logText is everything on the page as plain text, for a bug report. */
function logText(data: LogsState | null, browser: FailedRequest[]): string {
  if (!data) return "";
  const out = [`BadgARR ${data.version} logs, ${new Date().toISOString()}`, "Keys, sign-in codes, sync links and email names are hidden.", ""];
  const lines = (list: Entry[]) => list.map((e) => `${e.time}  ${(LEVEL[e.level] || e.level).padEnd(5)}  ${e.msg}`);
  for (const v of data.servers) {
    out.push(`== Silo server "${v.name}"${v.report?.plugin ? ` (plug-in ${v.report.plugin})` : ""}`);
    if (v.report) out.push(`Last sync ${v.report.at}: ${v.report.ok ? "OK" : "FAILED"}: ${v.report.message.replace(/\n/g, " / ")}`);
    out.push(...lines(v.entries), "");
  }
  out.push("== This browser");
  out.push(...browser.map((f) => `${f.time}  ${String(f.status).padEnd(5)}  ${f.method} ${f.path}: ${f.note}`), "");
  if (data.site) out.push("== This BadgARR", ...lines(data.site), "");
  return out.join("\n");
}
