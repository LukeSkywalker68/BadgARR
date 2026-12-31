import { useEffect, useRef, useState } from "react";
import { errText } from "../../shared/api";
import { Field } from "../Fields";
import { api, useApp } from "../state";

export function SignIn({ error, twoStep = false }: { error: string; twoStep?: boolean }) {
  const { me, reloadMe, toast } = useApp();
  // two-step: the account asks for an authenticator app's code too (after
  // the email code here, or back from GitHub, Google or single sign-on).
  const [step, setStep] = useState<"email" | "code" | "two-step">(twoStep ? "two-step" : "email");
  const [second, setSecond] = useState("");
  // with: an email code, or the password set in Settings › Security.
  const [withPw, setWithPw] = useState(() => localStorage.getItem("badgarr.signin") === "password");
  const [password, setPassword] = useState("");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [msg, setMsg] = useState<{ text: string; cls: string } | null>(error ? { text: error, cls: "bad" } : null);
  const [busy, setBusy] = useState(false);
  // The code field appears once the email is sent: move there.
  const codeField = useRef<HTMLInputElement>(null);
  const secondField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (step === "code") codeField.current?.focus();
    if (step === "two-step") secondField.current?.focus();
  }, [step]);
  // Signed in already, or the sign-in ended meanwhile: ask. AppProvider sends you on.
  useEffect(() => {
    if (me.user) reloadMe().catch((e) => toast(errText(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (me.user) return null;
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
  // Signed in: load the account before leaving, so a failure shows here.
  // Once it is loaded, this page sends you on (see me.user above).
  const signedIn = async (note?: string) => {
    try {
      await reloadMe();
      toast(note || "Signed in.");
    } catch (err) {
      setMsg({ text: `You are signed in, but your account could not be loaded (${errText(err)}). Reload the page to continue.`, cls: "bad" });
      setBusy(false);
    }
  };
  const verify = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    let r: { twoStep?: boolean };
    try {
      r = await api.post<{ twoStep?: boolean }>("/auth/email/verify", { email: email.trim(), code: code.trim() });
    } catch (err) {
      setMsg({ text: errText(err), cls: "bad" });
      setBusy(false);
      return;
    }
    if (r.twoStep) {
      setMsg(null);
      setStep("two-step");
      setBusy(false);
      return;
    }
    await signedIn();
  };
  const choose = (pw: boolean) => {
    setWithPw(pw);
    setMsg(null);
    try {
      localStorage.setItem("badgarr.signin", pw ? "password" : "code");
    } catch {
      /* private mode */
    }
  };
  const withPassword = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    let r: { twoStep?: boolean };
    try {
      r = await api.post<{ twoStep?: boolean }>("/auth/password", { login: email.trim(), password });
    } catch (err) {
      setMsg({ text: errText(err), cls: "bad" });
      setBusy(false);
      return;
    }
    setPassword("");
    if (r.twoStep) {
      setMsg(null);
      setStep("two-step");
      setBusy(false);
      return;
    }
    await signedIn();
  };
  const verifySecond = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    let r: { message?: string };
    try {
      r = await api.post<{ message?: string }>("/auth/two-step", { code: second.trim() });
    } catch (err) {
      setMsg({ text: errText(err), cls: "bad" });
      setBusy(false);
      return;
    }
    await signedIn(r.message);
  };
  const restart = () => (setStep("email"), setMsg(null), setCode(""), setSecond(""));
  return (
    <div className="auth">
      <div className="panel">
        <h1>Sign in to BadgARR</h1>
        <p className="muted" style={{ marginTop: 0 }}>Keep favorites, build badge profiles and connect your Silo servers.</p>
        {step !== "two-step" && (s.github || s.google || s.oidc) && (
          <>
            <div className="oauth" style={{ marginTop: 14 }}>
              {s.oidc && <a className="btn block" href="/auth/oidc/start">Continue with {s.oidc}</a>}
              {s.github && <a className="btn block" href="/auth/github/start">Continue with GitHub</a>}
              {s.google && <a className="btn block" href="/auth/google/start">Continue with Google</a>}
            </div>
            <div className="or">or</div>
          </>
        )}
        {step === "two-step" ? (
          <form onSubmit={verifySecond}>
            <label htmlFor="second">Code from your authenticator app</label>
            <input type="text" id="second" className="field code" inputMode="text" autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} maxLength={12} required ref={secondField} value={second} onChange={(e) => setSecond(e.target.value)} />
            <button className="btn primary" type="submit" disabled={busy}>Sign in</button>
            <p className="muted small" style={{ margin: "4px 0 0" }}>Your account has two-step sign-in on. No phone? Enter one of your recovery codes instead.</p>
            <button type="button" className="btn ghost" onClick={restart}>Start again</button>
          </form>
        ) : step === "email" ? (
          <>
            <div className="seg signin-how" role="group" aria-label="Sign in with">
              <button type="button" className={!withPw ? "on" : ""} aria-pressed={!withPw} onClick={() => choose(false)}>Email code</button>
              <button type="button" className={withPw ? "on" : ""} aria-pressed={withPw} onClick={() => choose(true)}>Password</button>
            </div>
            {withPw ? (
              <form onSubmit={withPassword}>
                <label htmlFor="email">Email or username</label>
                <input className="field" type="text" id="email" required autoComplete="username" autoCapitalize="none" spellCheck={false} placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
                <Field id="password" label="Password" type="password" required autoComplete="current-password" maxLength={200} value={password} onChange={(e) => setPassword(e.target.value)} />
                <button className="btn primary" type="submit" disabled={busy}>Sign in</button>
                <p className="muted small" style={{ margin: "4px 0 0" }}>No password yet? Sign in with an email code, then set one in Settings › Security.</p>
              </form>
            ) : (
              <form onSubmit={start}>
                <label htmlFor="email">Email or username</label>
                <input className="field" type="text" id="email" required autoComplete="username" autoCapitalize="none" spellCheck={false} placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
                <button className="btn primary" type="submit" disabled={busy}>Send code</button>
              </form>
            )}
          </>
        ) : (
          <form onSubmit={verify}>
            <label htmlFor="code">6-digit code</label>
            <input type="text" id="code" className="field code" inputMode="numeric" autoComplete="one-time-code" maxLength={6} pattern="[0-9]{6}" required ref={codeField} value={code} onChange={(e) => setCode(e.target.value)} />
            <button className="btn primary" type="submit" disabled={busy}>Sign in</button>
            <button type="button" className="btn ghost" onClick={restart}>Use another email or username</button>
          </form>
        )}
        {msg && <div className={"msg " + msg.cls} style={{ marginTop: 12 }}>{msg.text}</div>}
        {me.emailByLog && step !== "two-step" && !(step === "email" && withPw) && (
          <p className="muted small" style={{ marginBottom: 0 }}>
            This server has no email set up yet, so codes are written to its log: run <code>docker logs badgarr</code>.
          </p>
        )}
        {step === "email" && <p className="auth-other">Don't have an account? <a href="#/signup">Sign up</a></p>}
      </div>
    </div>
  );
}
