import { useEffect, useState } from "react";
import { Wordmark } from "../shared/Logo";
import { Icon, type IconName } from "../shared/icons";
import { errText } from "../shared/api";
import { api, AppProvider, mayLeave, rememberNext, useApp, useHash } from "./state";
import type { Me, User } from "./types";
import { Gallery } from "./pages/Gallery";
import { PackPage } from "./pages/Pack";
import { SignIn } from "./pages/Account";
import { SignUp } from "./pages/SignUp";
import { Profiles } from "./pages/Profiles";
import { ProfileEditor } from "./pages/Profile";
import { Settings, type SettingsSection } from "./pages/Settings";
import { RatingIconsPage } from "./pages/RatingIcons";
import { PairPage } from "./pages/Pair";
import { Studio } from "./pages/Studio";
import { useDesign } from "./design";
import { askPosters } from "./posters";
import { Frame } from "./new/Frame";

export function App() {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api.get<Me>("/api/me").then(setMe, (e) => setError(errText(e)));
  }, []);
  if (error) return <div className="empty" style={{ margin: 40 }}>{error}</div>;
  if (!me) return null;
  return (
    <AppProvider me={me}>
      <Shell />
    </AppProvider>
  );
}

export type Tab = "packs" | "favorites" | "studio" | "profiles" | "ratings" | "settings";

function tabOf(h: string): Tab {
  if (h === "#/favorites") return "favorites";
  if (h.startsWith("#/profile")) return "profiles";
  if (h.startsWith("#/studio")) return "studio";
  if (h.startsWith("#/ratings")) return "ratings";
  // Connections and Logs are sections of Settings; their old addresses still open them.
  if (["#/settings", "#/account", "#/signin", "#/signup", "#/connections", "#/servers", "#/pair", "#/logs"].some((p) => h.startsWith(p))) return "settings";
  return "packs";
}

/** decoded is s with its %-escapes decoded, or null when they are broken. */
function decoded(s: string): string | null {
  try {
    return decodeURIComponent(s);
  } catch {
    return null;
  }
}

function route(h: string) {
  const [path, query = ""] = h.replace(/^#/, "").split("?");
  const params = new URLSearchParams(query);
  let m: RegExpMatchArray | null;
  let packUrl: string | null;
  if (path === "/" || path === "") return <Gallery favOnly={false} />;
  if (path === "/favorites") return <Gallery favOnly />;
  // Keyed by the pack, so moving to another pack starts its page afresh.
  if ((m = path.match(/^\/pack\/(.+)$/)) && (packUrl = decoded(m[1])) !== null) return <PackPage key={packUrl} url={packUrl} />;
  if (path === "/signin") return <SignIn error={params.get("error") || ""} twoStep={params.get("step") === "two-step"} />;
  if (path === "/signup") return <SignUp key={params.get("invite") || ""} invite={params.get("invite") || ""} />;
  if (path === "/settings" || path === "/account") return <Settings />;
  if ((m = path.match(/^\/settings\/(security|invitations|connections|alerts|logs|backups)$/))) return <Settings section={m[1] as SettingsSection} />;
  if (path === "/connections" || path === "/servers" || path === "/settings/servers") return <Settings section="connections" />;
  if (path === "/ratings") return <RatingIconsPage />;
  if (path === "/logs") return <Settings section="logs" />;
  if (path === "/profiles") return <Profiles />;
  if (path === "/studio") return <Studio />;
  // The history is a tab of the profile page: the same page, so its unsaved changes stay.
  if ((m = path.match(/^\/profile\/(\d+)(\/history)?$/))) return <ProfileEditor key={m[1]} id={+m[1]} history={!!m[2]} />;
  if (path === "/pair") return <PairPage code={params.get("code") || ""} />;
  return (
    <div className="empty">
      Page not found. <a href="#/">Back to packs</a>
    </div>
  );
}

export const NAV: { tab: Tab; href: string; icon: IconName; label: string; short: string }[] = [
  { tab: "packs", href: "#/", icon: "packs", label: "Packs", short: "Packs" },
  { tab: "favorites", href: "#/favorites", icon: "star", label: "Favorites", short: "Favorites" },
  { tab: "studio", href: "#/studio", icon: "studio", label: "Studio", short: "Studio" },
  { tab: "profiles", href: "#/profiles", icon: "profiles", label: "Profiles", short: "Profiles" },
  { tab: "ratings", href: "#/ratings", icon: "ratings", label: "Rating Icons", short: "Ratings" },
  { tab: "settings", href: "#/settings", icon: "settings", label: "Settings", short: "Settings" },
];

export function Avatar({ user, size }: { user: User; size?: number }) {
  const letter = (user.name || user.username || user.email || "?").trim().charAt(0).toUpperCase();
  return (
    <span className="avatar" style={size ? { width: size, height: size, fontSize: size * 0.4 } : undefined}>
      {user.avatar ? <img src={user.avatar} alt="" referrerPolicy="no-referrer" /> : letter}
    </span>
  );
}

/** Foot is the line below every page. */
export function Foot() {
  return (
    <footer className="wrap foot">
      Pack list from{" "}
      <a href="https://nuviobadges.com/" target="_blank" rel="noopener">
        nuviobadges.com
      </a>
      . Badges belong to their creators and load from their own hosts.{" "}
      <a href="/third-party-notices.txt" target="_blank" rel="noopener">
        Licences
      </a>
    </footer>
  );
}

/** Tabbar is the menu at the bottom of a phone's screen. */
export function Tabbar({ tab }: { tab: Tab }) {
  return (
    <nav className="tabbar" aria-label="Main">
      {NAV.map((n) => (
        <a key={n.tab} href={n.href} className={tab === n.tab ? "on" : ""}>
          <Icon name={n.icon} />
          <span>{n.short}</span>
        </a>
      ))}
    </nav>
  );
}

function Shell() {
  const hash = useHash();
  const { me } = useApp();
  const tab = tabOf(hash);
  const signOut = useSignOut();
  const u = me.user;
  const isNew = useDesign() === "new";
  // These pages show the user's posters: ask for them now, together with the
  // page's other data and not after it.
  const posters = tab === "packs" || tab === "favorites" || tab === "profiles";
  useEffect(() => {
    if (u && posters) askPosters(u.id, isNew);
  }, [u, posters, isNew]);
  if (isNew) return <Frame tab={tab}>{route(hash)}</Frame>;
  return (
    <div className="shell">
      <aside className="side" aria-label="Main">
        <a className="brand" href="#/">
          <Wordmark />
        </a>
        <nav className="sidenav">
          {NAV.slice(0, 3).map((n) => (
            <a key={n.tab} href={n.href} className={tab === n.tab ? "on" : ""}>
              <Icon name={n.icon} />
              {n.label}
            </a>
          ))}
          {NAV.slice(3).map((n) => (
            <a key={n.tab} href={n.href} className={tab === n.tab ? "on" : ""}>
              <Icon name={n.icon} />
              {n.label}
            </a>
          ))}
        </nav>
        <div className="who">
          {u ? (
            <>
              <a className="user" href="#/settings" style={{ textDecoration: "none", color: "inherit" }}>
                <Avatar user={u} />
                <span className="nm">
                  <b>{u.username || u.name || u.email}</b>
                  <span>{u.isAdmin ? "Admin" : "Member"}</span>
                </span>
              </a>
              <button className="btn ghost sm block" onClick={signOut}>
                Sign out
              </button>
            </>
          ) : (
            <a className="btn primary block" href="#/signin">
              Sign in
            </a>
          )}
        </div>
        <div className="ver">BadgARR {me.version}</div>
      </aside>
      <header className="mtop">
        <a className="brand" href="#/">
          <Wordmark size={28} />
        </a>
        <div className="mwho">
          {u ? (
            <a href="#/settings" title="Settings" style={{ textDecoration: "none" }}>
              <Avatar user={u} />
            </a>
          ) : (
            <a className="btn primary sm" href="#/signin">
              Sign in
            </a>
          )}
        </div>
      </header>
      <main className="main">
        <div className="wrap" id="view">
          {route(hash)}
        </div>
        <Foot />
      </main>
      <Tabbar tab={tab} />
    </div>
  );
}

export function useSignOut() {
  const { reloadMe, toast } = useApp();
  return async () => {
    if (!mayLeave("#/")) return;
    await api.post("/auth/logout");
    await reloadMe();
    toast("Signed out.");
    location.hash = "#/";
  };
}

/** NeedUser shows a sign-in prompt when nobody is signed in. */
export function NeedUser({ what }: { what: string }) {
  return (
    <div className="empty">
      Sign in to {what}.{" "}
      <a href="#/signin" onClick={() => rememberNext(location.hash)}>
        Sign in
      </a>
    </div>
  );
}
