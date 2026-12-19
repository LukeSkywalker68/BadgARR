import { useEffect, useRef, useState } from "react";
import { copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";

type State = { enabled: boolean; enabledAt?: string; recoveryLeft?: number; needsFresh?: boolean };
type Setup = { secret: string; uri: string; qr: string };

/** TwoStepPanel (Settings › Security): an authenticator app's code after
 * the usual sign-in, with recovery codes. */
export function TwoStepPanel() {
  const { toast } = useApp();
  const { data, error, reload } = useLoad<State>(() => api.get<State>("/api/account/two-step"), []);
  const [setup, setSetup] = useState<Setup | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [code, setCode] = useState("");
  const [asking, setAsking] = useState<"" | "off" | "recovery">("");
  const [busy, setBusy] = useState(false);
  // Asking for a code: the field is where you type next.
  const askField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (asking) askField.current?.focus();
  }, [asking]);
  const start = async () => {
    setBusy(true);
    try {
      setSetup(await api.post<Setup>("/api/account/two-step/setup"));
      setCode("");
    } catch (e) {
      toast(errText(e));
    }
    setBusy(false);
  };
  const enable = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await api.post<{ recoveryCodes: string[] }>("/api/account/two-step/enable", { code });
      setCodes(r.recoveryCodes);
      setSetup(null);
      setCode("");
      toast("Two-step sign-in is on.");
      reload();
    } catch (err) {
      toast(errText(err));
    }
    setBusy(false);
  };
  const confirmCode = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      if (asking === "off") {
        toast((await api.post<{ message: string }>("/api/account/two-step/disable", { code })).message);
        setCodes(null);
      } else {
        setCodes((await api.post<{ recoveryCodes: string[] }>("/api/account/two-step/recovery", { code })).recoveryCodes);
      }
      setAsking("");
      setCode("");
      reload();
    } catch (err) {
      toast(errText(err));
    }
    setBusy(false);
  };
  const save = () => {
    const text = `BadgARR recovery codes (${location.host})\nEach works once, in place of the authenticator app's code.\n\n${codes!.join("\n")}\n`;
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
    a.download = "badgarr-recovery-codes.txt";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  return (
    <section className="panel" aria-label="Two-step sign-in">
      <div className="phd">
        <h2>Two-step sign-in</h2>
        {data && <span className={"pill-s" + (data.enabled ? " ok" : "")}>{data.enabled ? "On" : "Off"}</span>}
      </div>
      {error && <div className="msg bad">{error.message}</div>}
      {codes && (
        <div className="ts-codes">
          <b>Your recovery codes</b>
          <p className="muted small">Each works once, in place of the app's code, if you lose your phone. Save them somewhere safe now: BadgARR shows them only this once.</p>
          <ol>{codes.map((c) => <li key={c} className="mono">{c}</li>)}</ol>
          <div className="row" style={{ gap: 8 }}>
            <button className="btn sm" onClick={() => void copyText(codes.join("\n")).then(() => toast("Copied."))}>Copy</button>
            <button className="btn sm" onClick={save}>Download .txt</button>
            <button className="btn primary sm" onClick={() => setCodes(null)}>I saved them</button>
          </div>
        </div>
      )}
      {data && !data.enabled && !setup && !codes && (
        <>
          <p className="muted" style={{ marginTop: 0 }}>
            After your email code (or GitHub, Google, single sign-on), BadgARR also asks for a code from an authenticator app such as 2FAS, Aegis, Google Authenticator, 1Password or Bitwarden.
          </p>
          <button className="btn primary" onClick={start} disabled={busy || data.needsFresh}>Set up two-step sign-in</button>
          {data.needsFresh && <p className="muted small" style={{ margin: "8px 0 0" }}>For your safety, setting it up needs a recent sign-in: sign out, sign in again, and set it up within 15 minutes.</p>}
        </>
      )}
      {setup && (
        <form className="ts-setup" onSubmit={enable}>
          <img className="ts-qr" src={"data:image/svg+xml;charset=utf-8," + encodeURIComponent(setup.qr)} alt="QR code for your authenticator app" width={180} height={180} />
          <div className="grow">
            <ol className="steps">
              <li>In your authenticator app, add an account and scan this QR code. On this phone, <a href={setup.uri}>open it in the app</a> instead, or type the key:<div className="mono ts-secret">{setup.secret}</div></li>
              <li>Enter the 6-digit code the app shows for BadgARR:</li>
            </ol>
            <div className="row" style={{ gap: 8 }}>
              <input className="field code sm" style={{ width: 170, flex: "none" }} inputMode="numeric" autoComplete="one-time-code" maxLength={6} pattern="[0-9]{6}" required value={code} onChange={(e) => setCode(e.target.value.trim())} aria-label="Code from the app" />
              <button className="btn primary" type="submit" disabled={busy || code.length !== 6}>Turn on</button>
              <button className="btn ghost" type="button" onClick={() => setSetup(null)}>Cancel</button>
            </div>
          </div>
        </form>
      )}
      {data?.enabled && !codes && (
        <>
          <p className="muted" style={{ marginTop: 0 }}>
            On since {new Date(data.enabledAt!).toLocaleDateString(undefined, { year: "numeric", month: "long", day: "numeric" })}. Signing in asks for your authenticator app's code. {data.recoveryLeft} of 10 recovery codes left{data.recoveryLeft! <= 3 ? ": make new ones soon" : ""}.
          </p>
          {asking ? (
            <form className="row" style={{ gap: 8, flexWrap: "wrap" }} onSubmit={confirmCode}>
              <input className="field sm" style={{ width: 200 }} autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} maxLength={12} required value={code} onChange={(e) => setCode(e.target.value)} placeholder="App or recovery code" aria-label="Code from the app, or a recovery code" ref={askField} />
              <button className={"btn sm " + (asking === "off" ? "danger" : "primary")} type="submit" disabled={busy}>{asking === "off" ? "Turn off" : "Make new codes"}</button>
              <button className="btn ghost sm" type="button" onClick={() => (setAsking(""), setCode(""))}>Cancel</button>
            </form>
          ) : (
            <div className="row" style={{ gap: 8 }}>
              <button className="btn sm" onClick={() => setAsking("recovery")}>New recovery codes</button>
              <button className="btn ghost sm" onClick={() => setAsking("off")}>Turn off</button>
            </div>
          )}
          <p className="muted small" style={{ margin: "12px 0 0" }}>Lost both your phone and your recovery codes? An admin can turn it off for you on the server: <code>docker exec badgarr /badgarr two-step-off you@example.com</code></p>
        </>
      )}
    </section>
  );
}
