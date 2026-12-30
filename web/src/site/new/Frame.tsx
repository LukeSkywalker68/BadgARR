import type { ReactNode } from "react";
import { Logo } from "../../shared/Logo";
import { Icon } from "../../shared/icons";
import { Avatar, Foot, NAV, Tabbar, type Tab } from "../App";
import { useApp } from "../state";

/** findPacks goes to the packs and puts the cursor in their search field. */
function findPacks() {
  location.hash = "#/";
  setTimeout(() => document.getElementById("pack-search")?.focus(), 150);
}

/** Frame is the new design around a page: a menu along the top, or at the
 * bottom of a phone. */
export function Frame({ tab, children }: { tab: Tab; children: ReactNode }) {
  const { me } = useApp();
  const u = me.user;
  return (
    <div className="shell n-shell">
      <header className="n-nav">
        <a className="n-brand" href="#/"><Logo size={34} />BadgARR</a>
        <nav className="n-links" aria-label="Main">
          {NAV.filter((n) => n.tab !== "settings").map((n) => (
            <a key={n.tab} href={n.href} className={tab === n.tab ? "on" : ""} aria-current={tab === n.tab ? "page" : undefined}>{n.label}</a>
          ))}
        </nav>
        <span className="n-sp" />
        <button className="n-ib" onClick={findPacks} aria-label="Search packs" title="Search packs"><Icon name="search" /></button>
        <a className="n-ib n-set" href="#/settings" aria-label="Settings" title="Settings" aria-current={tab === "settings" ? "page" : undefined}><Icon name="settings" /></a>
        {u ? (
          <a className="n-me" href="#/settings" title={u.username || u.name || u.email} aria-label="Your account"><Avatar user={u} size={36} /></a>
        ) : (
          <a className="btn primary sm" href="#/signin">Sign in</a>
        )}
      </header>
      <main className="main">
        <div className="wrap" id="view">{children}</div>
        <Foot />
      </main>
      <Tabbar tab={tab} />
    </div>
  );
}
