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
type LogsState = { version: string; servers: ServerLogs[]; site?: Entry[] };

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

  const keep = (e: Entry) => !problems || e.level !== "info";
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
          <label className="toggle small"><input type="checkbox" checked={problems} onChange={(e) => setProblems(e.target.checked)} /> Problems only</label>
          <button className="btn sm" onClick={load}><Icon name="sync" />Refresh</button>
          <button className="btn sm" onClick={copy} disabled={!data}><Icon name="copy" />Copy</button>
          <button className="btn sm" onClick={download} disabled={!data}>Download</button>
        </div>
      </div>
      {error && <div className="msg bad">{error}</div>}
      {!data && !error && <p className="muted">Loading the logs…</p>}

      {data && (
        <section className="panel">
          <div className="phd"><h2>Silo servers</h2><span className="sub">Sent by the BadgARR plug-in (0.9.21 or later) about once a minute</span></div>
          {data.servers.length === 0 && <p className="muted small" style={{ margin: 0 }}>No Silo server yet. Add one under <a href="#/settings">Settings</a>.</p>}
          {data.servers.map((v) => (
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
              <LogList entries={v.entries.filter(keep)} empty={v.entries.length ? "No problems logged." : "Nothing sent yet: the plug-in sends its lines after its next check (0.9.21 or later)."} />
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
          <LogList entries={data.site.filter(keep)} empty="Nothing logged." />
        </section>
      )}
    </>
  );
}

function LogList({ entries, empty }: { entries: Entry[]; empty: string }) {
  if (!entries.length) return <p className="muted small" style={{ margin: 0 }}>{empty}</p>;
  return (
    <div className="log-list">
      {[...entries].reverse().map((e, i) => (
        <div key={i} className={"log-row lv-" + e.level}>
          <span className="log-time">{when(e.time)}</span>
          <span className="log-lv">{LEVEL[e.level] || e.level}</span>
          <span className="log-msg">{e.msg}</span>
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
