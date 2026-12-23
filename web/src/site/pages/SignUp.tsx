import { useEffect, useRef, useState } from "react";
import { ApiError, errText } from "../../shared/api";
import { Field } from "../Fields";
import { useSignOut } from "../App";
import { api, useApp } from "../state";

type Invited = { kind: "code" | "link"; by?: string; note?: string; email?: string; admin: boolean };
type Name = "username" | "email" | "password" | "again" | "invite";

// A sign-up waiting for its code: kept for this tab, as opening the mail app
// on a phone can make the browser load the page again.
const WAITING = "badgarr.signup";
type Waiting = { signup: string; email: string; until: number };
function waitingNow(): Waiting | null {
  try {
    const w = JSON.parse(sessionStorage.getItem(WAITING) || "null") as Waiting | null;
    return w && w.until > Date.now() ? w : null;
  } catch {
    return null;
  }
}
function keepWaiting(w: Waiting | null) {
  try {
    if (w) sessionStorage.setItem(WAITING, JSON.stringify(w));
    else sessionStorage.removeItem(WAITING);
  } catch {
    /* private mode */
  }
}

/** SignUp makes an account: a username, an email address and a password,
 * with an invite code or from an invitation's link (invite), and then the
 * code sent to the address. */
export function SignUp({ invite }: { invite: string }) {
  const { me, reloadMe, toast } = useApp();
  const signOut = useSignOut();
  const [form, setForm] = useState<Record<Name, string>>({ username: "", email: "", password: "", again: "", invite });
  const [errors, setErrors] = useState<Partial<Record<Name, string>>>({});
  const [invited, setInvited] = useState<Invited | null>(null);
  const [checking, setChecking] = useState(!!invite);
  const [waiting, setWaiting] = useState<Waiting | null>(waitingNow);
  const [code, setCode] = useState("");
  const [msg, setMsg] = useState<{ text: string; cls: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const codeField = useRef<HTMLInputElement>(null);

  // An invitation's link: who it is from, and whether it still works.
  useEffect(() => {
    if (!invite || me.user) return setChecking(false);
    let live = true;
    api.post<Invited>("/auth/invite", { invite }).then(
      (i) => {
        if (!live) return;
        setInvited(i);
        if (i.email) setForm((f) => ({ ...f, email: i.email! }));
        setChecking(false);
      },
      (e) => {
        if (!live) return;
        setErrors({ invite: errText(e) });
        setForm((f) => ({ ...f, invite: "" }));
        setChecking(false);
      },
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [invite]);
  useEffect(() => {
    if (waiting) codeField.current?.focus();
  }, [waiting]);

  if (me.user && done) {
    if (!sessionStorage.getItem("badgarr.next")) location.hash = "#/";
    return null;
  }
  if (me.user)
    return (
      <div className="auth">
        <div className="panel">
          <h1>You are signed in</h1>
          <p className="muted" style={{ marginTop: 0 }}>This browser is signed in as {me.user.username || me.user.email}. To make another account, sign out first and open the link again.</p>
          <div className="row" style={{ gap: 8 }}>
            <a className="btn primary" href="#/">Continue</a>
            <button className="btn ghost" onClick={() => void signOut()}>Sign out</button>
          </div>
        </div>
      </div>
    );

  const needsInvite = me.inviteOnly !== false && me.signups !== "open";
  const min = me.passwordMin || 10;
  const wrong = (name: Name, v = form[name]): string => {
    switch (name) {
      case "username": return !v.trim() ? "Username is required" : /^[A-Za-z0-9][A-Za-z0-9_.-]{2,29}$/.test(v.trim()) ? "" : "Use 3 to 30 letters, digits, dots, dashes or underscores";
      case "email": return !v.trim() ? "Email is required" : /^[^\s@]+@[^\s@]+$/.test(v.trim()) ? "" : "Enter a valid email address";
      case "password": return !v ? "Password is required" : [...v].length < min ? `Use at least ${min} characters` : "";
      case "again": return !v ? "Enter the password again" : v === form.password ? "" : "The two passwords are not the same";
      case "invite": return needsInvite && !v.trim() ? "Invite code is required" : "";
    }
  };
  const field = (name: Name) => ({
    id: "su-" + name, value: form[name], error: errors[name],
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => {
      const v = e.target.value;
      setForm((f) => ({ ...f, [name]: v }));
      // A complaint goes once it is put right; new ones wait for the field to be left.
      if (errors[name]) setErrors((x) => ({ ...x, [name]: wrong(name, v) }));
    },
    onBlur: () => form[name] && setErrors((x) => ({ ...x, [name]: wrong(name) })),
  });
  const start = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg(null);
    const found: Partial<Record<Name, string>> = {};
    for (const n of ["username", "email", "password", "again", "invite"] as Name[]) if (wrong(n)) found[n] = wrong(n);
    setErrors(found);
    const first = (Object.keys(found) as Name[])[0];
    if (first) return document.getElementById("su-" + first)?.focus();
    setBusy(true);
    try {
      const r = await api.post<{ signup: string; email: string; message: string }>("/auth/signup/start", { username: form.username.trim(), email: form.email.trim(), password: form.password, invite: form.invite.trim() });
      const w = { signup: r.signup, email: r.email, until: Date.now() + 10 * 60_000 };
      keepWaiting(w);
      setWaiting(w);
      setCode("");
    } catch (err) {
      const f = err instanceof ApiError ? (err.field as Name | undefined) : undefined;
      if (f === "invite") setInvited(null); // the link's: type another code
      if (f) setErrors({ [f]: errText(err) });
      else setMsg({ text: errText(err), cls: "bad" });
    }
    setBusy(false);
  };
  const verify = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!waiting) return;
    setBusy(true);
    setMsg(null);
    try {
      await api.post("/auth/signup/verify", { signup: waiting.signup, code: code.trim() });
    } catch (err) {
      const again = err instanceof ApiError && err.status === 409; // taken meanwhile: change the form
      if (again) back();
      setMsg({ text: errText(err), cls: "bad" });
      setBusy(false);
      return;
    }
    keepWaiting(null);
    try {
      setDone(true);
      await reloadMe();
      toast("Welcome to BadgARR.");
    } catch (err) {
      setMsg({ text: `Your account is made, but it could not be loaded (${errText(err)}). Reload the page to continue.`, cls: "bad" });
      setBusy(false);
    }
  };
  const back = () => (keepWaiting(null), setWaiting(null), setCode(""), setMsg(null));

  return (
    <div className="auth">
      <div className="panel">
        {waiting ? (
          <>
            <h1>{me.emailByLog ? "Enter your code" : "Check your email"}</h1>
            <p className="muted" style={{ marginTop: 0 }}>{me.emailByLog ? <>This BadgARR has no email set up yet, so the 6-digit code for <b>{waiting.email}</b> is in its log. Ask its owner for it.</> : <>We sent a 6-digit code to <b>{waiting.email}</b>. Enter it to confirm your address and make your account.</>} It works for 10 minutes.</p>
            <form onSubmit={verify}>
              <label htmlFor="su-code">6-digit code</label>
              <input type="text" id="su-code" className="field code" inputMode="numeric" autoComplete="one-time-code" maxLength={6} pattern="[0-9]{6}" required ref={codeField} value={code} onChange={(e) => setCode(e.target.value)} />
              <button className="btn primary" type="submit" disabled={busy}>Confirm and sign in</button>
              <button type="button" className="btn ghost" onClick={back}>Go back</button>
            </form>
            {!me.emailByLog && <p className="muted small" style={{ marginBottom: 0 }}>No code? Look in your spam folder. If this address has an account already, the email says so.</p>}
          </>
        ) : (
          <>
            <h1>Create your account</h1>
            {invited?.kind === "link" ? (
              <div className="su-invited">
                <b>{invited.by ? `${invited.by} invites you to BadgARR` : "You are invited to BadgARR"}</b>
                {invited.note && <p>{invited.note}</p>}
                {invited.admin && <p className="muted small">Your account will be an admin's.</p>}
              </div>
            ) : (
              <p className="muted" style={{ marginTop: 0 }}>{needsInvite ? "You need an invite code from the owner of this BadgARR." : "Keep favorites, build badge profiles and connect your Silo servers."}</p>
            )}
            {checking ? <p className="muted">Checking your invitation…</p> : (
              <form onSubmit={start} noValidate>
                <Field {...field("username")} label="Username" autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={30} autoFocus />
                <Field {...field("email")} label="Email" type="email" autoComplete="email" autoCapitalize="none" spellCheck={false} readOnly={!!invited?.email}
                  hint={invited?.email ? "The invitation is for this address." : undefined} />
                <Field {...field("password")} label="Password" type="password" autoComplete="new-password" maxLength={200} hint={`At least ${min} characters; a long phrase is easiest.`} />
                <Field {...field("again")} label="Confirm password" type="password" autoComplete="new-password" maxLength={200} />
                {invited?.kind !== "link" && (needsInvite || !!form.invite || !!errors.invite) && (
                  <Field {...field("invite")} label="Invite code" placeholder="Enter your invite code" autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={80} />
                )}
                <button className="btn primary" type="submit" disabled={busy}>{busy ? "Sending your code…" : "Create account"}</button>
              </form>
            )}
          </>
        )}
        {msg && <div className={"msg " + msg.cls} role="alert" style={{ marginTop: 12 }}>{msg.text}</div>}
        <p className="auth-other">Already have an account? <a href="#/signin">Sign in</a></p>
      </div>
    </div>
  );
}
