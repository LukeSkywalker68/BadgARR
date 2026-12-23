import { useEffect, useState, type ReactNode } from "react";
import { errText } from "../../shared/api";
import { copyText } from "../../shared/format";
import { Icon, type IconName } from "../../shared/icons";
import { api, useApp } from "../state";

/** What an admin sets up on Settings › Connections instead of in Docker
 * (sitesettings.go): addresses, the mail server and the sign-in providers.
 * A password or client secret never comes back: only that there is one. */
type Fields = {
  url?: string; playerUrl?: string;
  host?: string; port?: number; user?: string; from?: string; plaintext?: boolean;
  clientId?: string; issuer?: string; name?: string; scopes?: string; trustEmail?: boolean; noSecret?: boolean;
  secret?: string;
};
export type SiteGroup = {
  id: string; name: string; env: string; from: "badgarr" | "docker" | ""; docker: boolean;
  fields: Fields; secretSet: boolean; callback?: string;
};
export type Site = { groups: SiteGroup[]; player: string };

type Text = "url" | "playerUrl" | "host" | "user" | "from" | "clientId" | "issuer" | "name" | "scopes" | "secret";
type Field =
  | { key: Text; label: string; placeholder?: string; hint?: ReactNode; optional?: boolean }
  | { key: "port"; label: string; placeholder?: string; hint?: ReactNode; optional?: boolean }
  | { key: "plaintext" | "trustEmail" | "noSecret"; label: string; hint?: ReactNode; check: true };

const Ext = ({ href, children }: { href: string; children: ReactNode }) => <a href={href} target="_blank" rel="noopener">{children}</a>;

type Look = { title: string; icon: IconName; bg: string; intro: ReactNode; fields: Field[]; off: string };

const FORMS: Record<string, Look> = {
  address: {
    title: "BadgARR's address", icon: "link", bg: "#6d4bd8", off: "The one each browser uses",
    intro: "The address people open BadgARR at. Links, sign-ins and the BadgARR plug-in's page in Silo use it. Without one, BadgARR uses the address each browser or plug-in came in on, which can be this host's IP address.",
    fields: [{ key: "url", label: "Address", placeholder: "https://badgarr.example.com" }],
  },
  silo: {
    title: "Silo's address", icon: "pair", bg: "#1f7a6d", off: "Not set: no web player through BadgARR",
    intro: "Silo as BadgARR reaches it. BadgARR then also serves Silo's web player, on a port of its own (7980), with your rating icons and badges added and nothing to install in the browser.",
    fields: [
      { key: "url", label: "Silo's address", placeholder: "http://silo:8080", hint: "Its Docker name or its address on your network, with Silo's own port. An address on the internet needs https." },
      { key: "playerUrl", label: "Web player address", placeholder: "https://silo.example.com", optional: true, hint: "Where people open the web player, when a proxy such as Nginx Proxy Manager leads to port 7980." },
    ],
  },
  smtp: {
    title: "Mail server (SMTP)", icon: "mail", bg: "#c2622b", off: "Not set: sign-in codes go to BadgARR's log",
    intro: "Sends the sign-in codes by email. Saving sends you a test email first; settings that do not work are not saved.",
    fields: [
      { key: "host", label: "Server", placeholder: "smtp.example.com" },
      { key: "port", label: "Port", placeholder: "587", hint: "587 (STARTTLS) or 465 (TLS)." },
      { key: "user", label: "User name", placeholder: "you@example.com", optional: true, hint: "Empty for a server that asks for none." },
      { key: "secret", label: "Password" },
      { key: "from", label: "From address", placeholder: "badgarr@example.com", optional: true, hint: "The user name when empty." },
      { key: "plaintext", label: "Allow a server without encryption", check: true, hint: "Only for a relay on your own network: codes then travel unencrypted." },
    ],
  },
  google: {
    title: "Google", icon: "user", bg: "#3367d6", off: "Off",
    intro: (
      <>Adds "Continue with Google" to the sign-in page. In the <Ext href="https://console.cloud.google.com/apis/credentials">Google Cloud console</Ext>, create an OAuth client ID of the type
        "Web application", add the redirect address below to it, then copy its client ID and secret here.</>
    ),
    fields: [
      { key: "clientId", label: "Client ID", placeholder: "….apps.googleusercontent.com" },
      { key: "secret", label: "Client secret" },
    ],
  },
  github: {
    title: "GitHub", icon: "user", bg: "#24292f", off: "Off",
    intro: (
      <>Adds "Continue with GitHub" to the sign-in page. Under <Ext href="https://github.com/settings/developers">GitHub › Developer settings › OAuth Apps</Ext>, create an app with the
        redirect address below as its callback URL, then copy its client ID and a new client secret here.</>
    ),
    fields: [
      { key: "clientId", label: "Client ID" },
      { key: "secret", label: "Client secret" },
    ],
  },
  oidc: {
    title: "Single sign-on (OpenID Connect)", icon: "key", bg: "#7a3fb5", off: "Off",
    intro: "Signs in with your own provider: Authentik, Authelia, Pocket ID, Keycloak, Zitadel and others. Make an application for BadgARR there with the redirect address below.",
    fields: [
      { key: "issuer", label: "Issuer", placeholder: "https://auth.example.com/application/o/badgarr", hint: "The address before /.well-known/openid-configuration." },
      { key: "clientId", label: "Client ID" },
      { key: "secret", label: "Client secret" },
      { key: "noSecret", label: "A public client: it has no secret", check: true },
      { key: "name", label: "Button name", placeholder: "single sign-on", optional: true, hint: "\"Continue with …\" on the sign-in page." },
      { key: "scopes", label: "Scopes", placeholder: "openid email profile", optional: true },
      { key: "trustEmail", label: "Trust addresses the provider has not verified", check: true, hint: "Only when you run the provider yourself: whoever can set their address there can sign in as that person here." },
    ],
  },
};

const SITE_GROUPS: { title: string; ids: string[] }[] = [
  { title: "Addresses", ids: ["address", "silo"] },
  { title: "Email", ids: ["smtp"] },
  { title: "Sign-in", ids: ["google", "github", "oidc"] },
];

/** The address without https://, for a tile. */
const bare = (u?: string) => (u || "").replace(/^https?:\/\//, "");

function summary(g: SiteGroup): string {
  if (!g.from) return FORMS[g.id].off;
  const what = g.id === "address" || g.id === "silo" ? bare(g.fields.url) : g.id === "smtp" ? g.fields.host : g.id === "oidc" ? g.fields.name : "On";
  return (what || "On") + (g.from === "docker" ? " · from Docker" : "");
}

/** SiteSettings: the tiles and forms for admins. */
export function SiteSettings({ site, reload }: { site: Site; reload: () => void }) {
  const [open, setOpen] = useState("");
  const find = (id: string) => site.groups.find((g) => g.id === id);
  return (
    <>
      {SITE_GROUPS.map((s) => (
        <section key={s.title} className="conn-group">
          <h3 className="conn-h">{s.title}</h3>
          <div className="conn-tiles">
            {s.ids.map((id) => {
              const g = find(id), f = FORMS[id];
              if (!g) return null;
              return (
                <button key={id} className={"conn-tile" + (open === id ? " on" : "")} onClick={() => setOpen(open === id ? "" : id)} aria-expanded={open === id}>
                  <span className="conn-ico" style={{ background: f.bg }}><Icon name={f.icon} /></span>
                  <span className="conn-text">
                    <b>{f.title}</b>
                    <span className="conn-st"><i className={g.from ? "on" : ""} /><span>{summary(g)}</span></span>
                  </span>
                  <span className="conn-chev" aria-hidden="true">›</span>
                </button>
              );
            })}
          </div>
          {s.ids.includes(open) && find(open) && <SitePanel key={open} g={find(open)!} player={site.player} reload={reload} />}
        </section>
      ))}
    </>
  );
}

/** What a save or a test said; warn: it works, but needs a look. */
type Said = { ok: boolean; warn?: boolean; text: string };

function SitePanel({ g, player, reload }: { g: SiteGroup; player: string; reload: () => void }) {
  const { toast, reloadMe } = useApp();
  const look = FORMS[g.id];
  const [f, setF] = useState<Fields>(g.fields);
  const [busy, setBusy] = useState("");
  const [said, setSaid] = useState<Said | null>(null);
  // The saved settings come back tidied; a secret typed is gone from the page.
  const saved = JSON.stringify(g.fields);
  useEffect(() => setF(JSON.parse(saved) as Fields), [saved]);
  const change = (v: Partial<Fields>) => setF((was) => ({ ...was, ...v }));

  const run = async (what: string, fn: () => Promise<Said>) => {
    setBusy(what);
    setSaid(null);
    try {
      setSaid(await fn());
    } catch (e) {
      setSaid({ ok: false, text: errText(e) });
    }
    setBusy("");
  };
  const refresh = async () => {
    reload();
    await reloadMe(); // the sign-in page's buttons, and whether codes go to the log
  };
  const save = () => {
    if (g.id === "address" && !confirmAddress(f.url || "")) return;
    void run("save", async () => {
      const r = await api.put<{ message: string; warn?: boolean; group: SiteGroup }>("/api/site/" + g.id, f);
      setF(r.group.fields);
      await refresh();
      return { ok: true, warn: r.warn, text: r.message };
    });
  };
  const remove = () => {
    if (!confirm(`Remove ${look.title}?` + (g.docker ? " BadgARR goes back to Docker's settings." : ""))) return;
    void run("remove", async () => {
      const r = await api.del<{ message: string }>("/api/site/" + g.id);
      await refresh();
      return { ok: true, text: r.message };
    });
  };
  const test = () => void run("test", async () => {
    const r = await api.post<{ ok: boolean; warn?: boolean; message: string }>(`/api/site/${g.id}/test`, {});
    return { ok: r.ok, warn: r.warn, text: r.message };
  });

  const here = location.origin;
  return (
    <form
      className="conn-panel site-form"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <b className="site-t">{look.title}</b>
      <p className="muted" style={{ margin: 0 }}>{look.intro}</p>
      {g.id === "smtp" && (
        <div className="site-note">
          <button type="button" className="btn sm" onClick={() => change({ host: "smtp.gmail.com", port: 587, plaintext: false })}>Use Gmail</button>
          <span className="muted small">
            Gmail takes your address as the user name and an <Ext href="https://myaccount.google.com/apppasswords">app password</Ext>, not your Google password.
          </span>
        </div>
      )}
      {g.callback && (
        <div className="site-row">
          <span className="site-l">Redirect address</span>
          <span className="site-copy"><code>{g.callback}</code>
            <button type="button" className="btn ghost sm" onClick={() => void copyText(g.callback!, toast, "Redirect address copied.")}><Icon name="copy" />Copy</button>
          </span>
          {g.id === "google" && !googleTakes(g.callback) && (
            <span className="site-h warn">Google takes only an https address with a domain name. Open BadgARR at one, or set BadgARR's address above, first.</span>
          )}
        </div>
      )}
      {look.fields.map((d) => {
        if ("check" in d) {
          return (
            <div className="site-row" key={d.key}>
              <span className="site-l" />
              <label className="toggle"><input type="checkbox" checked={!!f[d.key]} onChange={(e) => change({ [d.key]: e.target.checked })} /> {d.label}</label>
              {d.hint && <span className="site-h">{d.hint}</span>}
            </div>
          );
        }
        const id = `site-${g.id}-${d.key}`;
        const secret = d.key === "secret";
        const off = secret && ((g.id === "oidc" && f.noSecret) || (g.id === "smtp" && !f.user));
        return (
          <div className="site-row" key={d.key}>
            <label className="site-l" htmlFor={id}>{d.label}{d.optional && <span className="muted"> (optional)</span>}</label>
            <span className="site-in">
              <input
                id={id} className="field" disabled={off} autoCapitalize="none" autoCorrect="off" spellCheck={false}
                type={secret ? "password" : d.key === "port" ? "number" : "text"} autoComplete={secret ? "new-password" : "off"}
                min={d.key === "port" ? 1 : undefined} max={d.key === "port" ? 65535 : undefined}
                placeholder={secret ? (g.secretSet ? "Saved · type a new one to replace it" : "") : d.placeholder}
                value={f[d.key] ?? ""}
                onChange={(e) => change({ [d.key]: d.key === "port" ? (e.target.value ? +e.target.value : undefined) : e.target.value })}
              />
              {g.id === "address" && f.url !== here && <button type="button" className="btn ghost sm" onClick={() => change({ url: here })}>Use {bare(here)}</button>}
            </span>
            {d.hint && <span className="site-h">{d.hint}</span>}
          </div>
        );
      })}
      {g.id === "silo" && player && (
        <div className="site-row">
          <span className="site-l">Web player</span>
          <a href={player} target="_blank" rel="noopener">{player}</a>
        </div>
      )}
      {said && <div className={"msg " + (!said.ok ? "bad" : said.warn ? "warn" : "ok")} role="status">{said.text}</div>}
      <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
        <button className="btn primary sm" type="submit" disabled={!!busy}>{busy === "save" ? "Checking…" : "Save"}</button>
        {g.from && g.id !== "address" && (
          <button className="btn sm" type="button" onClick={test} disabled={!!busy}>{busy === "test" ? "Testing…" : g.id === "smtp" ? "Send me a test email" : "Test"}</button>
        )}
        {g.from === "badgarr" && <button className="btn ghost sm" type="button" onClick={remove} disabled={!!busy}>Remove</button>}
      </div>
      <p className="muted small" style={{ margin: 0 }}>
        {g.from === "docker"
          ? <>In use now: Docker's {g.env}. What you save here is used instead.</>
          : g.docker ? <>Used instead of Docker's {g.env}. Remove it to go back to Docker's.</>
            : <>Kept in BadgARR's database and in its backups{look.fields.some((d) => d.key === "secret") ? "; the password or secret is never shown again" : ""}.</>}
      </p>
    </form>
  );
}

/** googleTakes says whether Google lets this redirect address be registered. */
function googleTakes(callback: string): boolean {
  try {
    const u = new URL(callback);
    if (u.hostname === "localhost") return true;
    return u.protocol === "https:" && /[a-z]/i.test(u.hostname.split(".").pop() || "") && u.hostname.includes(".") && !u.hostname.startsWith("[");
  } catch {
    return false;
  }
}

/** noSlash is an address without the slashes at its end. */
function noSlash(address: string): string {
  let end = address.length;
  while (end > 0 && address[end - 1] === "/") end--;
  return address.slice(0, end);
}

/** confirmAddress asks before an address other than this page's is saved:
 * sign-ins then work only there. */
function confirmAddress(typed: string): boolean {
  const same = noSlash(bare(typed.trim())).toLowerCase() === location.host.toLowerCase() && (!typed.includes("://") || typed.trim().startsWith(location.protocol));
  if (!typed.trim() || same) return true;
  return confirm(
    `You are on ${location.origin} now. Links and sign-ins will use ${typed.trim()} instead, so check that it opens BadgARR first.\n\n` +
      "If it turns out wrong and you cannot sign in: docker exec badgarr badgarr settings-reset address, then restart BadgARR.\n\nSave it?",
  );
}
