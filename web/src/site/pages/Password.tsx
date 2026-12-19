import { useEffect, useRef, useState } from "react";
import { errText } from "../../shared/api";
import { api, useApp, useLoad } from "../state";

type State = { set: boolean; updatedAt?: string; needsCurrent: boolean; needsFresh?: boolean; min: number };

/** PasswordPanel (Settings › Security): an optional password, to sign in
 * with the email or username instead of an email code. */
export function PasswordPanel() {
  const { me, toast } = useApp();
  const { data, error, reload } = useLoad<State>(() => api.get<State>("/api/account/password"), []);
  const [open, setOpen] = useState(false);
  const [current, setCurrent] = useState("");
  const [pw, setPw] = useState("");
  const [again, setAgain] = useState("");
  const [busy, setBusy] = useState(false);
  // The form opens on the new password.
  const newField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (open) newField.current?.focus();
  }, [open]);
  const close = () => (setOpen(false), setCurrent(""), setPw(""), setAgain(""));
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (pw !== again) return toast("The two passwords are not the same.");
    setBusy(true);
    try {
      toast((await api.put<{ message: string }>("/api/account/password", { current, password: pw })).message);
      close();
      reload();
    } catch (err) {
      toast(errText(err));
    }
    setBusy(false);
  };
  const remove = async () => {
    if (data?.needsCurrent && !current) return (setOpen(true), toast("Enter your current password, then press Remove password."));
    if (!confirm("Remove your password? You then sign in with an email code (or another way set up here).")) return;
    setBusy(true);
    try {
      toast((await api.post<{ message: string }>("/api/account/password/remove", { current })).message);
      close();
      reload();
    } catch (err) {
      toast(errText(err));
    }
    setBusy(false);
  };
  const name = me.user?.username || me.user?.email;
  return (
    <section className="panel" aria-label="Password">
      <div className="phd">
        <h2>Password</h2>
        {data && <span className={"pill-s" + (data.set ? " ok" : "")}>{data.set ? "Set" : "Not set"}</span>}
      </div>
      {error && <div className="msg bad">{error.message}</div>}
      {data && (
        <p className="muted" style={{ marginTop: 0 }}>
          {data.set
            ? `You can sign in with ${name} and your password, changed ${new Date(data.updatedAt!).toLocaleDateString(undefined, { year: "numeric", month: "long", day: "numeric" })}. The email code still works.`
            : "Optional: sign in with your email or username and a password, instead of waiting for an email code. The email code keeps working."}
        </p>
      )}
      {data?.needsFresh && <p className="muted small" style={{ margin: "0 0 10px" }}>For your safety, setting a password needs a recent sign-in: sign out, sign in again, and set it within 15 minutes.</p>}
      {data && !open && (
        <div className="row" style={{ gap: 8 }}>
          <button className="btn primary sm" onClick={() => setOpen(true)} disabled={data.needsFresh}>{data.set ? "Change password" : "Set a password"}</button>
          {data.set && <button className="btn ghost sm" onClick={remove} disabled={busy}>Remove password</button>}
        </div>
      )}
      {data && open && (
        <form className="pw-form" onSubmit={save}>
          {/* For password managers: the account this password belongs to. */}
          <input type="text" name="username" autoComplete="username" value={me.user?.email || ""} readOnly hidden />
          {data.needsCurrent && (
            <label>
              <span>Current password</span>
              <input className="field" type="password" autoComplete="current-password" maxLength={200} value={current} onChange={(e) => setCurrent(e.target.value)} required />
            </label>
          )}
          <label>
            <span>New password</span>
            <input className="field" type="password" autoComplete="new-password" minLength={data.min} maxLength={200} value={pw} onChange={(e) => setPw(e.target.value)} required ref={newField} />
          </label>
          <label>
            <span>New password again</span>
            <input className="field" type="password" autoComplete="new-password" minLength={data.min} maxLength={200} value={again} onChange={(e) => setAgain(e.target.value)} required />
          </label>
          <p className="muted small" style={{ margin: 0 }}>
            At least {data.min} characters; a long phrase is easiest. Saving signs out your other browsers.
            {data.needsCurrent ? " Forgot the current one? Sign out, sign in with an email code, and change it within 15 minutes without it." : ""}
          </p>
          <div className="row" style={{ gap: 8 }}>
            <button className="btn primary sm" type="submit" disabled={busy}>Save password</button>
            {data.set && data.needsCurrent && <button className="btn ghost sm" type="button" onClick={remove} disabled={busy}>Remove password</button>}
            <button className="btn ghost sm" type="button" onClick={close}>Cancel</button>
          </div>
        </form>
      )}
    </section>
  );
}
