import { useEffect, useRef, useState } from "react";
import { Icon } from "../../shared/icons";
import { errText } from "../../shared/api";
import { api, useApp } from "../state";
import { Avatar, useSignOut } from "../App";

export function SignIn({ error }: { error: string }) {
  const { me, reloadMe, toast } = useApp();
  const [step, setStep] = useState<"email" | "code">("email");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [msg, setMsg] = useState<{ text: string; cls: string } | null>(error ? { text: error, cls: "bad" } : null);
  const [busy, setBusy] = useState(false);
  // The code field appears once the email is sent: move there.
  const codeField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (step === "code") codeField.current?.focus();
  }, [step]);
  if (me.user) {
    // Signed in: the app goes back to where sign-in started (or home).
    if (!sessionStorage.getItem("badgarr.next")) location.hash = "#/";
    return null;
  }
  const s = me.signIn;
  const start = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await api.post<{ message: string }>("/auth/email/start", { email: email.trim() });
      setMsg({ text: r.message, cls: "ok" });
      setStep("code");
    } catch (err) {
      setMsg({ text: errText(err), cls: "bad" });
    }
    setBusy(false);
  };
  const verify = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await api.post("/auth/email/verify", { email: email.trim(), code: code.trim() });
    } catch (err) {
      setMsg({ text: errText(err), cls: "bad" });
      setBusy(false);
      return;
    }
    // Signed in: load the account before leaving, so a failure shows here.
    // Once it is loaded, this page sends you on (see me.user above).
    try {
      await reloadMe();
      toast("Signed in.");
    } catch (err) {
      setMsg({ text: `You are signed in, but your account could not be loaded (${errText(err)}). Reload the page to continue.`, cls: "bad" });
      setBusy(false);
    }
  };
  return (
    <div className="auth">
      <div className="panel">
        <h1>Sign in to BadgARR</h1>
        <p className="muted" style={{ marginTop: 0 }}>Keep favorites, build badge profiles and connect your Silo servers.</p>
        {(s.github || s.google) && (
          <>
            <div className="oauth" style={{ marginTop: 14 }}>
              {s.github && <a className="btn block" href="/auth/github/start">Continue with GitHub</a>}
              {s.google && <a className="btn block" href="/auth/google/start">Continue with Google</a>}
            </div>
            <div className="or">or</div>
          </>
        )}
        {step === "email" ? (
          <form onSubmit={start}>
            <label htmlFor="email">Email</label>
            <input className="field" type="email" id="email" required autoComplete="email" placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
            <button className="btn primary" type="submit" disabled={busy}>Send code</button>
          </form>
        ) : (
          <form onSubmit={verify}>
            <label htmlFor="code">6-digit code</label>
            <input type="text" id="code" className="field code" inputMode="numeric" autoComplete="one-time-code" maxLength={6} pattern="[0-9]{6}" required ref={codeField} value={code} onChange={(e) => setCode(e.target.value)} />
            <button className="btn primary" type="submit" disabled={busy}>Sign in</button>
            <button type="button" className="btn ghost" onClick={() => (setStep("email"), setMsg(null), setCode(""))}>Use another email</button>
          </form>
        )}
        {msg && <div className={"msg " + msg.cls} style={{ marginTop: 12 }}>{msg.text}</div>}
        {me.emailByLog && (
          <p className="muted small" style={{ marginBottom: 0 }}>
            This server has no email set up yet, so codes are written to its log: run <code>docker logs badgarr</code>.
          </p>
        )}
      </div>
    </div>
  );
}

export function Account() {
  const { me, favorites } = useApp();
  const signOut = useSignOut();
  const u = me.user;
  if (!u) {
    location.hash = "#/signin";
    return null;
  }
  return (
    <div className="auth">
      <div className="panel">
        <div className="user" style={{ padding: "0 0 16px" }}>
          <Avatar user={u} size={44} />
          <span className="nm">
            <b style={{ fontSize: 16 }}>{u.name || u.email}</b>
            <span>{u.email}</span>
          </span>
        </div>
        <div className="facts" style={{ marginBottom: 16 }}>
          <div className="stat"><b>{favorites.size}</b><span>favorites</span></div>
          <div className="stat"><b>{u.isAdmin ? "Admin" : "Member"}</b><span>role</span></div>
        </div>
        <div className="stack">
          <a className="btn" href="#/favorites"><Icon name="star" />Your favorites</a>
          <a className="btn" href="#/servers"><Icon name="link" />Your Silo servers</a>
          <button className="btn ghost" onClick={signOut}>Sign out</button>
        </div>
        <p className="muted small" style={{ margin: "14px 0 0" }}>BadgARR {me.version}</p>
      </div>
    </div>
  );
}
