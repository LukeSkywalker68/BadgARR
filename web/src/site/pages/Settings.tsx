import { useEffect } from "react";
import { useApp } from "../state";
import { Avatar, NeedUser, useSignOut } from "../App";
import { Servers } from "./Servers";

/** Settings: the account, and the Silo servers with their sync status.
 * Older addresses (#/account, #/servers) open it too. */
export function Settings({ focus }: { focus?: "servers" }) {
  const { me, favorites } = useApp();
  const signOut = useSignOut();
  useEffect(() => {
    if (focus) document.getElementById(focus)?.scrollIntoView({ block: "start" });
  }, [focus]);
  const u = me.user;
  if (!u) return <NeedUser what="see your settings" />;
  const since = u.created && !u.created.startsWith("0001-") ? new Date(u.created).toLocaleDateString(undefined, { year: "numeric", month: "long", day: "numeric" }) : "";
  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Settings</h1>
          <p>Your account, and the Silo servers that show your badges.</p>
        </div>
      </div>
      <section className="panel acct" aria-label="Account">
        <div className="acct-head">
          <Avatar user={u} size={56} />
          <div className="grow">
            <b>{u.name || u.email}</b>
            <span>{u.email}</span>
          </div>
          <button className="btn ghost" onClick={() => void signOut()}>Sign out</button>
        </div>
        <dl className="acct-facts">
          <div><dt>Name</dt><dd>{u.name || "Not set"}</dd></div>
          <div><dt>Email</dt><dd>{u.email}</dd></div>
          <div><dt>Role</dt><dd>{u.isAdmin ? "Admin" : "Member"}</dd></div>
          {since && <div><dt>Member since</dt><dd>{since}</dd></div>}
          <div><dt>Favorites</dt><dd><a href="#/favorites">{favorites.size} {favorites.size === 1 ? "pack" : "packs"}</a></dd></div>
          <div><dt>BadgARR</dt><dd>{me.version}</dd></div>
        </dl>
      </section>
      <div id="servers" className="settings-servers">
        <Servers embedded />
      </div>
    </>
  );
}
