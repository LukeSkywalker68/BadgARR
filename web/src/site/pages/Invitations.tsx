import { useEffect, useRef, useState, type ReactNode } from "react";
import { ago, copyText, plural } from "../../shared/format";
import { ApiError, errText } from "../../shared/api";
import { Icon } from "../../shared/icons";
import { Field } from "../Fields";
import { api, useApp, useLoad } from "../state";

type Invite = {
  id: number; kind: "code" | "link"; code?: string; label?: string; note?: string; email?: string; admin: boolean;
  maxUses: number; uses: number; status: "active" | "off" | "used" | "expired"; created: string; expires?: string; by?: string; people: string[];
};
type Loaded = { invites: Invite[]; canEmail: boolean; open: boolean };
type Errors = Record<string, string>;

const linkFor = (code: string) => `${location.origin}${location.pathname}#/signup?invite=${encodeURIComponent(code)}`;
const DAY = 86_400_000;
const daysLeft = (iso: string) => {
  const d = Math.ceil((new Date(iso).getTime() - Date.now()) / DAY);
  return d <= 1 ? "expires within a day" : `expires in ${d} days`;
};

/** InvitationsSection (Settings, admins): invite codes for several people,
 * and links for one person, shared by hand or by email. */
export function InvitationsSection() {
  const { me, toast } = useApp();
  const { data, error, reload } = useLoad<Loaded>(() => api.get<Loaded>("/api/invites"), []);
  const [making, setMaking] = useState<"" | "code" | "person">("");
  if (!me.user?.isAdmin) return <div className="empty">Only an admin can invite people.</div>;
  if (error) return <div className="msg bad">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  const run = async (what: Promise<unknown>, said: string) => {
    try {
      await what;
      toast(said);
    } catch (e) {
      toast(errText(e));
    }
    reload();
  };
  const turn = (i: Invite) => run(api.put("/api/invites/" + i.id, { active: i.status === "off" }), i.status === "off" ? "The code works again." : "Turned off: nobody can sign up with it.");
  const remove = (i: Invite) => {
    const open = i.status === "active" || i.status === "off";
    if (!confirm(`Delete this ${i.kind === "code" ? "code" : "invitation"}?${open ? " Nobody can sign up with it any more." : ""}${i.uses ? " Accounts made with it stay." : ""}`)) return;
    void run(api.del("/api/invites/" + i.id), "Deleted.");
  };
  const codes = data.invites.filter((i) => i.kind === "code"), links = data.invites.filter((i) => i.kind === "link");
  const pill = (i: Invite) => <span className={"pill-s " + { active: "ok", off: "wait", used: "", expired: "" }[i.status]}>{{ active: "Active", off: "Off", used: "Used", expired: "Expired" }[i.status]}</span>;
  const who = (i: Invite) => (i.people.length ? `Used by ${i.people.join(", ")}` : i.uses ? "Used by an account that is gone" : "");
  const facts = (parts: (string | undefined | false)[]) => parts.filter(Boolean).join(" · ");
  return (
    <>
      {data.open && <div className="msg warn" style={{ marginBottom: 18 }}>Sign-ups are open (<code>BADGARR_SIGNUPS=open</code> in Docker), so anyone can make an account without an invitation.</div>}
      <section className="panel inv" aria-label="Invited people">
        <div className="phd">
          <h2>Invited people</h2><span className="sub">A link for one person, for 7 days</span>
          <button className="btn primary sm" onClick={() => setMaking("person")}><Icon name="plus" />Invite someone</button>
        </div>
        {links.length === 0 ? <p className="muted" style={{ margin: 0 }}>Nobody yet. Send someone a link, or let BadgARR email it.</p> : (
          <div className="sess-list">
            {links.map((i) => (
              <div key={i.id} className="sess bk">
                <div className="grow">
                  <b>{i.email || i.people[0] || "Link"}</b> {pill(i)} {i.admin && <span className="pill-s">Admin</span>}
                  <div className="muted small">{facts([`Made ${ago(i.created)}${i.by ? " by " + i.by : ""}`, i.status === "active" && i.expires && daysLeft(i.expires), who(i)])}</div>
                  {i.note && <div className="muted small inv-note">{i.note}</div>}
                </div>
                <button className="btn ghost sm" onClick={() => remove(i)}>{i.status === "active" ? "Cancel" : "Delete"}</button>
              </div>
            ))}
          </div>
        )}
      </section>
      <section className="panel inv" aria-label="Invite codes">
        <div className="phd">
          <h2>Invite codes</h2><span className="sub">One code for several people</span>
          <button className="btn sm" onClick={() => setMaking("code")}><Icon name="plus" />Create invite code</button>
        </div>
        {codes.length === 0 ? <p className="muted" style={{ margin: 0 }}>None yet. People type a code on the sign-up page.</p> : (
          <div className="sess-list">
            {codes.map((i) => (
              <div key={i.id} className="sess bk">
                <div className="grow">
                  <b className="mono inv-code">{i.code}</b> {pill(i)}
                  <div className="muted small">{facts([i.label, `${i.uses} of ${plural(i.maxUses, "use")}`, `made ${ago(i.created)}`])}</div>
                  {i.people.length > 0 && <div className="muted small">{who(i)}</div>}
                </div>
                {i.status === "active" && (
                  <>
                    <button className="btn sm" onClick={() => void copyText(i.code!, toast, "Code copied.")}>Copy code</button>
                    <button className="btn sm" onClick={() => void copyText(linkFor(i.code!), toast, "Link copied.")}>Copy link</button>
                  </>
                )}
                {(i.status === "active" || i.status === "off") && <button className="btn sm" onClick={() => void turn(i)}>{i.status === "off" ? "Turn on" : "Turn off"}</button>}
                <button className="btn ghost sm" onClick={() => remove(i)}>Delete</button>
              </div>
            ))}
          </div>
        )}
      </section>
      <p className="muted small" style={{ margin: "14px 0 0" }}>New people confirm their email address before their account is made. They get their own profiles and servers, and cannot see yours.</p>
      {making === "code" && <CodeDialog onClose={() => setMaking("")} onMade={reload} />}
      {making === "person" && <PersonDialog canEmail={data.canEmail} onClose={() => setMaking("")} onMade={reload} />}
    </>
  );
}

/** Dialog is a window over the page; Escape, or a click beside it, closes it. */
function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && close.current();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);
  return (
    <div className="modal" role="dialog" aria-modal="true" aria-label={title} onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="sheet inv-sheet">
        <div className="inv-head"><h2>{title}</h2><button type="button" className="btn ghost sm" onClick={onClose} aria-label="Close">✕</button></div>
        {children}
      </div>
    </div>
  );
}

/** randomCode is 16 letters and digits, too many to guess. */
const randomCode = () => [...crypto.getRandomValues(new Uint8Array(8))].map((b) => b.toString(16).padStart(2, "0")).join("").toUpperCase();

function CodeDialog({ onClose, onMade }: { onClose: () => void; onMade: () => void }) {
  const { toast } = useApp();
  const [code, setCode] = useState(randomCode);
  const [label, setLabel] = useState("");
  const [uses, setUses] = useState("10");
  const [errors, setErrors] = useState<Errors>({});
  const [busy, setBusy] = useState(false);
  const make = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErrors({});
    try {
      await api.post("/api/invites", { kind: "code", code: code.trim(), label: label.trim(), maxUses: Math.round(Number(uses)) || 0 });
      onMade();
      onClose();
      void copyText(code.trim(), toast, "Invite code made and copied.");
    } catch (err) {
      const f = err instanceof ApiError ? err.field : undefined;
      if (f) setErrors({ [f]: errText(err) });
      else toast(errText(err));
      setBusy(false);
    }
  };
  return (
    <Dialog title="Create invite code" onClose={onClose}>
      <form className="inv-form" onSubmit={make} noValidate>
        <Field id="inv-code" label="Code" value={code} error={errors.code} onChange={(e) => setCode(e.target.value)} maxLength={64} spellCheck={false} autoComplete="off" autoFocus onFocus={(e) => e.target.select()} className="mono"
          hint={code.trim().length < 12 ? "Short codes are easier to guess. Keep the uses low." : undefined} />
        <Field id="inv-label" label="Label" value={label} error={errors.label} onChange={(e) => setLabel(e.target.value)} maxLength={60} placeholder="e.g. Beta testers" autoComplete="off" />
        <Field id="inv-uses" label="Max uses" type="number" min={1} max={1000} value={uses} error={errors.maxUses} onChange={(e) => setUses(e.target.value)} />
        <button className="btn primary" type="submit" disabled={busy}>Create</button>
      </form>
    </Dialog>
  );
}

function PersonDialog({ canEmail, onClose, onMade }: { canEmail: boolean; onClose: () => void; onMade: () => void }) {
  const { toast } = useApp();
  const [send, setSend] = useState(false);
  const [email, setEmail] = useState("");
  const [admin, setAdmin] = useState(false);
  const [note, setNote] = useState("");
  const [errors, setErrors] = useState<Errors>({});
  const [busy, setBusy] = useState(false);
  const [made, setMade] = useState<{ link: string; sent?: boolean; problem?: string; email?: string } | null>(null);
  const copy = useRef<HTMLButtonElement>(null);
  // The form is gone by then, so the keyboard goes on from the link.
  useEffect(() => {
    if (made) copy.current?.focus();
  }, [made]);
  const make = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErrors({});
    try {
      const r = await api.post<{ link: string; sent?: boolean; problem?: string }>("/api/invites", { kind: "link", email: send ? email.trim() : "", note, admin, send });
      setMade({ ...r, email: send ? email.trim() : undefined });
      onMade();
    } catch (err) {
      const f = err instanceof ApiError ? err.field : undefined;
      if (f) setErrors({ [f]: errText(err) });
      else toast(errText(err));
    }
    setBusy(false);
  };
  if (made)
    return (
      <Dialog title={made.sent ? "Invitation sent" : "Your invitation link"} onClose={onClose}>
        {made.problem ? <div className="msg bad">{made.problem}</div> : <p className="muted">{made.sent ? <>BadgARR emailed it to <b>{made.email}</b>. You can copy the link too.</> : "Send it to the person you invite, for example in a chat."}</p>}
        <div className="copybox">
          <input className="field mono" readOnly value={made.link} aria-label="Invitation link" onFocus={(e) => e.target.select()} />
          <button className="btn primary" ref={copy} onClick={() => void copyText(made.link, toast, "Link copied.")}>Copy</button>
        </div>
        <p className="muted small">It works once, for 7 days. The link is shown only now; if it gets lost, cancel the invitation and make a new one.</p>
        <div className="sheetbtns"><button className="btn" onClick={onClose}>Done</button></div>
      </Dialog>
    );
  const way = (on: boolean, title: string, text: string, off = false) => (
    <label className={"inv-way" + (send === on ? " on" : "") + (off ? " off" : "")}>
      <input type="radio" name="inv-way" checked={send === on} disabled={off} onChange={() => (setSend(on), setErrors({}))} />
      <b>{title}</b>
      <span>{text}</span>
    </label>
  );
  return (
    <Dialog title="Invite someone" onClose={onClose}>
      <form className="inv-form" onSubmit={make} noValidate>
        <fieldset className="inv-ways">
          <legend>How should they get it?</legend>
          {way(false, "Create link", "You share the link yourself, for example in a chat.")}
          {way(true, "Send email", canEmail ? "BadgARR emails the link. You can copy it too." : "Needs a mail server: Settings › Connections › Email.", !canEmail)}
        </fieldset>
        {send && (
          <Field id="inv-email" label="Email address" type="email" value={email} error={errors.email} onChange={(e) => setEmail(e.target.value)} placeholder="them@example.com" autoComplete="off" autoCapitalize="none" spellCheck={false} autoFocus
            hint="The invitation works for this address only." />
        )}
        <div className="fld">
          <label htmlFor="inv-role">Role</label>
          <select className="field" id="inv-role" value={admin ? "admin" : "member"} onChange={(e) => setAdmin(e.target.value === "admin")}>
            <option value="member">Member</option>
            <option value="admin">Admin</option>
          </select>
          {admin && <p className="msg warn small">An admin can change BadgARR's settings and keys, restore backups and invite people. Choose this only for someone you trust with all of it.</p>}
        </div>
        <div className={"fld" + (errors.note ? " bad" : "")}>
          <label htmlFor="inv-note">{send ? "Personal note (optional)" : "Note (optional)"}</label>
          <textarea className="field" id="inv-note" rows={3} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} placeholder="Hey, set yourself up whenever." />
          {errors.note && <p className="fld-error">{errors.note}</p>}
          <p className="muted small">{send ? "Appears in the email and on the sign-up page." : "Shown on the sign-up page, and in your list so you can tell links apart."}</p>
        </div>
        <div className="inv-foot">
          <span className="muted small">Expires in 7 days · single use</span>
          <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
          <button className="btn primary" type="submit" disabled={busy}>{send ? (busy ? "Sending…" : "Send invitation") : "Create link"}</button>
        </div>
      </form>
    </Dialog>
  );
}
