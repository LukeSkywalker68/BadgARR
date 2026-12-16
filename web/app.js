"use strict";
(() => {
  const $ = (s, el = document) => el.querySelector(s);
  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  const view = $("#view");

  async function api(path, opts = {}) {
    const res = await fetch(path, {
      credentials: "same-origin",
      ...opts,
      headers: { "Content-Type": "application/json", "X-Badgarr": "1", ...(opts.headers || {}) },
    });
    let data = null;
    try { data = await res.json(); } catch { /* not json */ }
    if (!res.ok) { const e = new Error((data && data.error) || `Request failed (${res.status})`); e.status = res.status; throw e; }
    return data;
  }
  const post = (path, body) => api(path, { method: "POST", body: JSON.stringify(body || {}) });
  const put = (path, body) => api(path, { method: "PUT", body: JSON.stringify(body || {}) });
  const del = (path) => api(path, { method: "DELETE" });

  function toast(text) {
    const t = document.createElement("div");
    t.className = "toast";
    t.textContent = text;
    document.body.appendChild(t);
    setTimeout(() => t.remove(), 2400);
  }

  // ---- state
  let me = null, catalog = null, favorites = new Set();
  const gallery = { q: "", collection: "", type: "", sort: "popular", bg: "auto" };
  const ICON = {
    star: `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3.5 2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z"/></svg>`,
    search: `<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>`,
    copy: `<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2.5"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg>`,
    play: `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 5v14l12-7z"/></svg>`,
    ext: `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/></svg>`,
  };
  const isLight = (p) => gallery.bg === "light" || (gallery.bg === "auto" && p && p.bg === "light");

  async function loadMe() {
    me = await api("/api/me");
    $("#ver").textContent = me.version;
    renderWho();
    if (me.user) {
      try { favorites = new Set((await api("/api/favorites")).favorites); } catch { /* keep */ }
    } else favorites = new Set();
  }
  function avatarHTML(u) {
    const letter = esc((u.name || u.email || "?").trim().charAt(0).toUpperCase());
    return u.avatar ? `<img src="${esc(u.avatar)}" alt="" referrerpolicy="no-referrer">` : letter;
  }
  async function signOut() { await post("/auth/logout"); await loadMe(); route(); toast("Signed out."); }
  function renderWho() {
    const u = me && me.user;
    $("#who").innerHTML = u
      ? `<a class="user" href="#/account" style="text-decoration:none;color:inherit"><span class="avatar">${avatarHTML(u)}</span><span class="nm"><b>${esc(u.name || u.email)}</b><span>${u.isAdmin ? "Admin" : "Member"}</span></span></a>
         <button class="btn ghost sm block" id="logout">Sign out</button>`
      : `<a class="btn primary block" href="#/signin">Sign in</a>`;
    $("#mwho").innerHTML = u
      ? `<a class="avatar" href="#/account" title="Account">${avatarHTML(u)}</a>`
      : `<a class="btn primary sm" href="#/signin">Sign in</a>`;
    const out = $("#logout");
    if (out) out.onclick = signOut;
  }
  async function loadCatalog() {
    if (!catalog) catalog = await api("/api/packs");
    return catalog;
  }

  // ---- Nuvio colours are #AARRGGBB (or #RRGGBB)
  function color(c) {
    if (!c || c[0] !== "#") return "";
    const h = c.slice(1);
    if (h.length === 8) {
      const a = parseInt(h.slice(0, 2), 16) / 255, r = parseInt(h.slice(2, 4), 16), g = parseInt(h.slice(4, 6), 16), b = parseInt(h.slice(6, 8), 16);
      return `rgba(${r},${g},${b},${a.toFixed(3)})`;
    }
    return /^[0-9a-f]{6}$/i.test(h) ? "#" + h : "";
  }
  function badgeHTML(f) {
    if (f.imageURL) return `<img class="bimg" loading="lazy" src="${esc(f.imageURL)}" alt="${esc(f.name)}" title="${esc(f.name)}">`;
    const style = f.tagStyle || "filled";
    const bg = /filled/.test(style) ? color(f.tagColor) : "transparent";
    const bd = /bordered/.test(style) ? color(f.borderColor) : "";
    const tx = color(f.textColor) || "#fff";
    return `<span class="ttag" style="background:${bg || "#333"};color:${tx};${bd ? `border:1.5px solid ${bd}` : ""}">${esc(f.name)}</span>`;
  }

  // ---- router
  const routes = [
    [/^#\/?$/, () => showGallery(false)],
    [/^#\/favorites$/, () => showGallery(true)],
    [/^#\/pack\/(.+)$/, (m) => showPack(decodeURIComponent(m[1]))],
    [/^#\/signin(?:\?(.*))?$/, (m) => showSignIn(new URLSearchParams(m[1] || ""))],
    [/^#\/account$/, () => showAccount()],
    [/^#\/profiles$/, () => showProfiles()],
    [/^#\/profile\/(\d+)$/, (m) => showProfile(+m[1])],
    [/^#\/servers$/, () => showServers()],
  ];
  function route() {
    const h = location.hash || "#/";
    const tab = h === "#/favorites" ? "favorites" : h.startsWith("#/account") || h.startsWith("#/signin") ? "account"
      : h.startsWith("#/profile") ? "profiles" : h.startsWith("#/servers") ? "servers" : "packs";
    document.querySelectorAll("[data-nav]").forEach((a) => a.classList.toggle("on", a.dataset.nav === tab));
    for (const [re, fn] of routes) {
      const m = h.match(re);
      if (m) return fn(m);
    }
    view.innerHTML = `<div class="empty">Page not found. <a href="#/">Back to packs</a></div>`;
  }
  window.addEventListener("hashchange", () => { route(); window.scrollTo(0, 0); });

  // ---- favorites
  async function toggleFavorite(url) {
    if (!me.user) { location.hash = "#/signin"; toast("Sign in to keep favorites."); return false; }
    const on = !favorites.has(url);
    on ? favorites.add(url) : favorites.delete(url);
    try { favorites = new Set((await post("/api/favorites", { pack: url, on })).favorites); }
    catch (e) { on ? favorites.delete(url) : favorites.add(url); toast(e.message); }
    return favorites.has(url);
  }

  // ---- gallery
  async function showGallery(favOnly) {
    view.innerHTML = `<p class="muted">Loading packs…</p>`;
    let cat;
    try { cat = await loadCatalog(); }
    catch (e) { view.innerHTML = `<div class="empty">${esc(e.message)}</div>`; return; }
    const colName = Object.fromEntries((cat.collections || []).map((c) => [c.id, c.name]));
    const counts = {};
    cat.packs.forEach((p) => (counts[p.collection] = (counts[p.collection] || 0) + 1));
    const totalBadges = cat.packs.reduce((n, p) => n + (p.badges || 0), 0);
    const creators = new Set(cat.packs.map((p) => p.creator)).size;
    view.innerHTML = `
      <div class="phead">
        <div class="grow">
          <h1>${favOnly ? "Favorites" : "Badge packs"}</h1>
          <p>${favOnly ? "Packs you starred. Star more from the full list." : "Every Nuvio badge pack in one place. Test them on real release names, then send your pick to Silo."}</p>
        </div>
        ${favOnly ? "" : `<div class="stats">
          <div class="stat"><b>${cat.packs.length}</b><span>packs</span></div>
          <div class="stat"><b>${totalBadges.toLocaleString()}</b><span>badges</span></div>
          <div class="stat"><b>${creators}</b><span>creators</span></div>
        </div>`}
      </div>
      <div class="toolbar">
        <div class="chips" id="chips" role="tablist" aria-label="Source">
          <button class="chip ${gallery.collection ? "" : "on"}" data-col="">All<i>${cat.packs.length}</i></button>
          ${(cat.collections || []).map((c) => `<button class="chip ${gallery.collection === c.id ? "on" : ""}" data-col="${esc(c.id)}">${esc(c.name)}<i>${counts[c.id] || 0}</i></button>`).join("")}
        </div>
        <div class="toolrow">
          <label class="search">${ICON.search}<input class="field" type="search" id="q" placeholder="Search packs, creators, styles…" value="${esc(gallery.q)}" aria-label="Search"></label>
          <select class="field" id="type" aria-label="Type">
            <option value="">All types</option><option value="image">Image badges</option><option value="mixed">Image + text</option>
            <option value="animated">Animated</option><option value="light">For light screens</option>
          </select>
          <select class="field" id="sort" aria-label="Sort">
            <option value="popular">Most popular</option><option value="most">Most badges</option><option value="fewest">Fewest badges</option><option value="az">A – Z</option>
          </select>
          <div class="seg" id="bg" role="group" aria-label="Preview background">
            ${["auto", "dark", "light"].map((b) => `<button data-bg="${b}" class="${gallery.bg === b ? "on" : ""}" aria-pressed="${gallery.bg === b}">${b[0].toUpperCase() + b.slice(1)}</button>`).join("")}
          </div>
          <span class="count" id="count"></span>
        </div>
      </div>
      <div class="grid" id="grid"></div>`;
    $("#type").value = gallery.type;
    $("#sort").value = gallery.sort;
    const draw = () => {
      const q = gallery.q.trim().toLowerCase();
      let list = cat.packs.filter((p) =>
        (!favOnly || favorites.has(p.url)) &&
        (!gallery.collection || p.collection === gallery.collection) &&
        (!gallery.type || (gallery.type === "animated" ? p.animated : gallery.type === "light" ? p.bg === "light" : p.kind === gallery.type)) &&
        (!q || [p.name, p.creator, p.note, colName[p.collection], (p.groupNames || []).join(" ")].join(" ").toLowerCase().includes(q)));
      const by = { popular: (a, b) => (b.popularity || 0) - (a.popularity || 0), most: (a, b) => b.badges - a.badges, fewest: (a, b) => a.badges - b.badges, az: (a, b) => a.name.localeCompare(b.name) }[gallery.sort];
      list = list.slice().sort(by);
      $("#count").textContent = `${list.length} pack${list.length === 1 ? "" : "s"}`;
      $("#grid").innerHTML = list.length ? list.map((p) => cardHTML(p, colName)).join("")
        : `<div class="empty">${favOnly ? (me.user ? "No favorites yet. Press the star on a pack to add it." : `<a href="#/signin">Sign in</a> to keep favorites.`) : "No pack matches."}</div>`;
    };
    draw();
    $("#q").addEventListener("input", (e) => { gallery.q = e.target.value; draw(); });
    $("#type").addEventListener("change", (e) => { gallery.type = e.target.value; draw(); });
    $("#sort").addEventListener("change", (e) => { gallery.sort = e.target.value; draw(); });
    $("#chips").addEventListener("click", (e) => {
      const b = e.target.closest("[data-col]");
      if (!b) return;
      gallery.collection = b.dataset.col;
      document.querySelectorAll("#chips button").forEach((x) => x.classList.toggle("on", x === b));
      draw();
    });
    $("#bg").addEventListener("click", (e) => {
      const b = e.target.closest("[data-bg]");
      if (!b) return;
      gallery.bg = b.dataset.bg;
      document.querySelectorAll("#bg button").forEach((x) => { x.classList.toggle("on", x === b); x.setAttribute("aria-pressed", x === b); });
      draw();
    });
    $("#grid").addEventListener("click", async (e) => {
      const star = e.target.closest("[data-star]"), copy = e.target.closest("[data-copy]"), frame = e.target.closest("[data-open]");
      if (star) {
        const on = await toggleFavorite(star.dataset.star);
        star.classList.toggle("on", on); star.setAttribute("aria-pressed", on);
        star.title = on ? "Remove from favorites" : "Add to favorites";
        if (favOnly && !on) draw();
      } else if (copy) {
        try { await navigator.clipboard.writeText(copy.dataset.copy); toast("Badge URL copied."); }
        catch { prompt("Copy the badge URL:", copy.dataset.copy); }
      } else if (frame) {
        location.hash = "#/pack/" + encodeURIComponent(frame.dataset.open);
      }
    });
  }
  function cardHTML(p, colName) {
    const fav = favorites.has(p.url);
    const groups = p.groups || (p.groupNames || []).length;
    const link = "#/pack/" + encodeURIComponent(p.url);
    return `<article class="card">
      <button class="screen ${isLight(p) ? "light" : ""}" data-open="${esc(p.url)}" aria-label="Open ${esc(p.name)}">
        ${(p.preview || []).map((x) => `<img class="bimg" loading="lazy" src="${esc(x.i)}" alt="${esc(x.n)}" title="${esc(x.n)}">`).join("") || '<span class="none">No preview</span>'}
        ${p.animated ? '<span class="flag">Animated</span>' : ""}
      </button>
      <div class="cbody">
        <div class="chead">
          <h3 title="${esc(p.name)}"><a href="${link}">${esc(p.name)}</a></h3>
          <button class="star ${fav ? "on" : ""}" data-star="${esc(p.url)}" title="${fav ? "Remove from favorites" : "Add to favorites"}" aria-label="Favorite" aria-pressed="${fav}">${ICON.star}</button>
        </div>
        <div class="meta"><span>by <b>${esc(p.creator || "unknown")}</b></span><span class="dot">${p.badges} badges</span>${groups ? `<span class="dot">${groups} groups</span>` : ""}</div>
        <div class="tags">${p.collection ? `<span class="tag">${esc(colName[p.collection] || p.collection)}</span>` : ""}${p.kind === "mixed" ? '<span class="tag">Image + text</span>' : ""}${p.bg === "light" ? '<span class="tag">Light screens</span>' : ""}</div>
        <div class="note" title="${esc(p.note || "")}">${esc(p.note || "\u00a0")}</div>
        <div class="url" title="${esc(p.url)}">${esc(p.url.replace(/^https?:\/\//, ""))}</div>
        <div class="actions">
          <a class="btn primary" href="${link}">Live test</a>
          <button class="btn" data-copy="${esc(p.url)}">Copy URL</button>
        </div>
      </div>
    </article>`;
  }

  // ---- pack page with live test
  const SAMPLES = [
    ["4K movie", "Avengers.Endgame.2019.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.Atmos.7.1-FraMeSToR"],
    ["Series episode", "MobLand.S01E02.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-NTb"],
    ["1080p Blu-ray", "Godzilla.Minus.One.2023.1080p.BluRay.x264.DTS-HD.MA.5.1-GROUP"],
    ["Your file name", ""],
  ];
  async function showPack(url) {
    view.innerHTML = `<a class="back" href="#/">← All packs</a><p class="muted">Loading the pack…</p>`;
    let info = null;
    try { const cat = await loadCatalog(); info = cat.packs.find((p) => p.url === url) || null; } catch { /* custom pack */ }
    let pack;
    try { pack = await api("/api/pack?url=" + encodeURIComponent(url)); }
    catch (e) {
      view.innerHTML = `<a class="back" href="#/">← All packs</a><div class="empty" style="margin-top:14px">${esc(e.message)}${e.status === 401 ? ` <a href="#/signin">Sign in</a>` : ""}</div>`;
      return;
    }
    const name = info ? info.name : url.split("/").pop().replace(/\.json$/i, "");
    const groups = pack.groups.length ? pack.groups : [{ id: "", name: "Badges" }];
    const groupOf = (f) => (pack.groups.length ? f.groupId : "");
    const enabled = pack.filters.filter((f) => f.isEnabled !== false).length;
    const fav = favorites.has(url);
    let sample = 0, custom = "", hits = new Set(), onlyHits = false, opened = -1;
    const light = isLight(info) || (!info && gallery.bg === "light");
    const colName = info && catalog ? (catalog.collections || []).find((c) => c.id === info.collection) : null;
    view.innerHTML = `
      <a class="back" href="#/">← All packs</a>
      <div class="phead">
        <div class="grow">
          <h1>${esc(name)}</h1>
          <div class="meta" style="margin-top:6px">${info ? `<span>by <b>${esc(info.creator)}</b></span><span class="dot">` : "<span>"}${pack.filters.length} badges</span><span class="dot">${pack.groups.length} groups</span>${info && info.note ? `<span class="dot">${esc(info.note)}</span>` : ""}</div>
        </div>
      </div>
      <div class="layout">
        <div>
          <section class="panel">
            <div class="phd"><h2>Live preview</h2>
              <div class="pills" id="samples">${SAMPLES.map(([t], i) => `<button class="pill ${i === 0 ? "on" : ""}" data-s="${i}">${esc(t)}</button>`).join("")}</div>
            </div>
            <div class="stream ${light ? "light" : ""}">
              <div class="poster" aria-hidden="true"></div>
              <div class="sinfo">
                <div class="ttl" id="sttl"></div>
                <div class="fname" id="fname"></div>
                <div class="row" id="matched"></div>
              </div>
            </div>
            <div class="custom hidden" id="customRow"><input class="field" type="text" id="customName" placeholder="Paste a release or file name…" aria-label="Release name"><button class="btn primary" id="customGo">Test</button></div>
            <div class="hits" id="hitCount"></div>
          </section>
          <section class="panel">
            <div class="phd"><h2>All badges</h2>
              <label class="toggle"><input type="checkbox" id="onlyHits"> Only badges that match</label>
            </div>
            <div id="groups"></div>
            ${pack.broken && pack.broken.length ? `<p class="muted small">${pack.broken.length} badge pattern(s) could not be read and never match.</p>` : ""}
          </section>
        </div>
        <aside class="sidecol">
          <section class="panel">
            <div class="phd"><h2>This pack</h2>${colName ? `<span class="tag">${esc(colName.name)}</span>` : ""}</div>
            <div class="facts" style="margin-bottom:14px">
              <div class="stat"><b>${pack.filters.length}</b><span>badges</span></div>
              <div class="stat"><b>${enabled}</b><span>turned on</span></div>
              <div class="stat"><b>${pack.groups.length}</b><span>groups</span></div>
              <div class="stat"><b>${info && info.animated ? "Yes" : "No"}</b><span>animated</span></div>
            </div>
            <div class="stack">
              <button class="btn ${fav ? "" : "primary"}" id="fav">${fav ? "★ In favorites" : "☆ Add to favorites"}</button>
              <button class="btn" id="copy">${ICON.copy}Copy badge URL</button>
              ${info && info.creatorUrl ? `<a class="btn ghost" href="${esc(info.creatorUrl)}" target="_blank" rel="noopener">${ICON.ext}About the creator</a>` : ""}
            </div>
          </section>
          <section class="panel">
            <div class="phd"><h2>Use in Silo</h2></div>
            <p class="muted small" style="margin:0 0 12px">Make a profile from this pack. Badgarr picks the badge for each Silo value; you can change any of them, then send the profile to your Silo servers.</p>
            <button class="btn primary" id="mkProfile" style="width:100%">Make a profile</button>
          </section>
        </aside>
      </div>`;
    const drawGroups = () => {
      $("#groups").innerHTML = groups.map((g) => {
        const items = pack.filters.map((f, i) => [f, i]).filter(([f, i]) => groupOf(f) === g.id && (!onlyHits || hits.has(i)));
        if (!items.length) return "";
        return `<div class="group"><h3>${esc(g.name)} <i>${items.length}</i></h3><div class="tiles ${light ? "light" : ""}">${items.map(([f, i]) =>
          `<button class="tile ${hits.has(i) ? "hit" : ""} ${f.isEnabled === false ? "off" : ""} ${i === opened ? "open" : ""}" data-i="${i}" title="${esc(f.name)}${f.isEnabled === false ? " (off in this pack)" : ""}"><span class="tv">${badgeHTML(f)}</span><span class="lbl">${esc(f.name)}</span></button>`
        ).join("")}</div>${items.some(([, i]) => i === opened) ? `<div class="pattern"><b>${esc(pack.filters[opened].name)}</b> matches: ${esc(pack.filters[opened].pattern || "(no pattern)")}</div>` : ""}</div>`;
      }).join("") || `<p class="muted">No badge in this pack matches the test name.</p>`;
    };
    const runTest = async () => {
      const text = sample === 3 ? custom : SAMPLES[sample][1];
      $("#sttl").textContent = sample === 3 ? "Your file" : SAMPLES[sample][0];
      $("#fname").textContent = text || "Paste a release name below to test it.";
      $("#hitCount").textContent = "";
      if (!text) { hits = new Set(); $("#matched").innerHTML = ""; drawGroups(); return; }
      $("#matched").innerHTML = `<span class="muted">Testing…</span>`;
      try {
        const r = await post("/api/test", { url, names: [text] });
        const idx = r.matches[0];
        hits = new Set(idx);
        $("#matched").innerHTML = idx.length ? idx.map((i) => badgeHTML(pack.filters[i])).join("") : `<span class="muted">No badges match this name.</span>`;
        $("#hitCount").textContent = `${idx.length} badge${idx.length === 1 ? "" : "s"} would show on this poster`;
      } catch (e) {
        $("#matched").innerHTML = `<span class="muted">${esc(e.message)}</span>`;
      }
      drawGroups();
    };
    $("#samples").addEventListener("click", (e) => {
      const b = e.target.closest("[data-s]");
      if (!b) return;
      sample = +b.dataset.s;
      document.querySelectorAll("#samples button").forEach((x) => x.classList.toggle("on", x === b));
      $("#customRow").classList.toggle("hidden", sample !== 3);
      if (sample === 3) $("#customName").focus();
      runTest();
    });
    const goCustom = () => { custom = $("#customName").value.trim(); runTest(); };
    $("#customGo").addEventListener("click", goCustom);
    $("#customName").addEventListener("keydown", (e) => { if (e.key === "Enter") goCustom(); });
    $("#onlyHits").addEventListener("change", (e) => { onlyHits = e.target.checked; drawGroups(); });
    $("#groups").addEventListener("click", (e) => {
      const b = e.target.closest("[data-i]");
      if (!b) return;
      opened = opened === +b.dataset.i ? -1 : +b.dataset.i;
      drawGroups();
    });
    $("#fav").addEventListener("click", async () => {
      const on = await toggleFavorite(url);
      $("#fav").textContent = on ? "★ In favorites" : "☆ Add to favorites";
      $("#fav").classList.toggle("primary", !on);
    });
    $("#copy").addEventListener("click", async () => {
      try { await navigator.clipboard.writeText(url); toast("Badge URL copied."); } catch { prompt("Copy the badge URL:", url); }
    });
    $("#mkProfile").addEventListener("click", async (e) => {
      if (!me.user) { location.hash = "#/signin"; toast("Sign in to make profiles."); return; }
      e.target.disabled = true;
      try {
        const id = await profileFromPack(url, name);
        location.hash = "#/profile/" + id;
      } catch (err) { toast(err.message); e.target.disabled = false; e.target.textContent = "Make a profile"; }
    });
    runTest();
  }

  // ---- sign in
  function showSignIn(params) {
    if (me.user) { location.hash = "#/"; return; }
    const s = me.signIn;
    const err = params.get("error");
    view.innerHTML = `
      <div class="auth"><div class="panel">
        <h1>Sign in to Badgarr</h1>
        <p class="muted" style="margin-top:0">Keep favorites now; build badge setups for Silo next.</p>
        ${err ? `<div class="msg bad">${esc(err)}</div>` : ""}
        ${s.github || s.google ? `<div class="oauth" style="margin-top:14px">
          ${s.github ? `<a class="btn block" href="/auth/github/start">Continue with GitHub</a>` : ""}
          ${s.google ? `<a class="btn block" href="/auth/google/start">Continue with Google</a>` : ""}
        </div><div class="or">or</div>` : ""}
        <form id="emailForm">
          <label for="email">Email</label>
          <input class="field" type="email" id="email" required autocomplete="email" placeholder="you@example.com">
          <button class="btn primary" type="submit">Send code</button>
        </form>
        <form id="codeForm" class="hidden">
          <label for="code">6-digit code</label>
          <input type="text" id="code" class="field code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required>
          <button class="btn primary" type="submit">Sign in</button>
          <button type="button" class="btn ghost" id="restart">Use another email</button>
        </form>
        <div id="authMsg" style="margin-top:12px"></div>
        ${me.emailByLog ? `<p class="muted small" style="margin-bottom:0">This server has no email set up yet, so codes are written to its log: run <code>docker logs badgarr</code>.</p>` : ""}
      </div></div>`;
    const msg = (t, cls = "") => { $("#authMsg").innerHTML = t ? `<div class="msg ${cls}">${esc(t)}</div>` : ""; };
    let email = "";
    $("#emailForm").addEventListener("submit", async (e) => {
      e.preventDefault();
      email = $("#email").value.trim();
      const btn = e.target.querySelector("button");
      btn.disabled = true;
      try {
        const r = await post("/auth/email/start", { email });
        msg(r.message, "ok");
        $("#emailForm").classList.add("hidden");
        $("#codeForm").classList.remove("hidden");
        $("#code").focus();
      } catch (err2) { msg(err2.message, "bad"); }
      btn.disabled = false;
    });
    $("#codeForm").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await post("/auth/email/verify", { email, code: $("#code").value.trim() });
        await loadMe();
        toast("Signed in.");
        location.hash = "#/";
      } catch (err2) { msg(err2.message, "bad"); }
    });
    $("#restart").addEventListener("click", () => {
      $("#codeForm").classList.add("hidden");
      $("#emailForm").classList.remove("hidden");
      msg("");
    });
  }

  // ---- SVG badges: Silo takes PNG, JPEG and WebP only, and SVG badges often
  // carry text only a browser draws well, so they are drawn to PNG here.
  const isSvgUrl = (u) => /^data:image\/svg/i.test(u) || /\.svg$/i.test(String(u).split(/[?#]/)[0]);
  const MAX_W = 600, MAX_H = 160;
  async function svgToPng(url) {
    const res = await fetch("/api/image?url=" + encodeURIComponent(url), { credentials: "same-origin" });
    if (!res.ok) {
      let msg = `download failed (${res.status})`;
      try { msg = (await res.json()).error || msg; } catch { /* keep */ }
      throw new Error(msg);
    }
    const doc = new DOMParser().parseFromString(await res.text(), "image/svg+xml");
    const svg = doc.documentElement;
    if (!svg || svg.nodeName.toLowerCase() !== "svg") throw new Error("not a readable SVG image");
    const vb = (svg.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
    const w = parseFloat(svg.getAttribute("width")) || vb[2] || 300;
    const h = parseFloat(svg.getAttribute("height")) || vb[3] || 100;
    if (!svg.getAttribute("viewBox")) svg.setAttribute("viewBox", `0 0 ${w} ${h}`);
    const scale = Math.min(MAX_W / w, MAX_H / h);
    const cw = Math.max(1, Math.round(w * scale)), ch = Math.max(1, Math.round(h * scale));
    svg.setAttribute("width", cw);
    svg.setAttribute("height", ch);
    const blobUrl = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(svg)], { type: "image/svg+xml" }));
    try {
      const img = await new Promise((resolve, reject) => {
        const el = new Image();
        el.onload = () => resolve(el);
        el.onerror = () => reject(new Error("the browser could not draw this SVG"));
        el.src = blobUrl;
      });
      const canvas = document.createElement("canvas");
      canvas.width = cw; canvas.height = ch;
      canvas.getContext("2d").drawImage(img, 0, 0, cw, ch);
      return canvas.toDataURL("image/png");
    } finally { URL.revokeObjectURL(blobUrl); }
  }
  // withPngs gives every SVG badge a PNG copy; failures are reported, and
  // Silo then shows its own text badge for that value.
  async function withPngs(assignments, progress) {
    const failed = [];
    const cache = {};
    const svgs = assignments.filter((a) => isSvgUrl(a.imageURL) && !a.imageData);
    let n = 0;
    for (const a of svgs) {
      if (progress) progress(`Drawing SVG badges as PNG: ${++n} of ${svgs.length}…`);
      try { a.imageData = cache[a.imageURL] ||= await svgToPng(a.imageURL); }
      catch (e) { failed.push(`${a.name}: ${e.message}`); }
    }
    return failed;
  }

  // ---- profiles
  let targetsInfo = null;
  async function loadTargets() {
    if (!targetsInfo) {
      targetsInfo = await api("/api/targets");
      targetsInfo.byId = Object.fromEntries(targetsInfo.targets.map((t) => [t.badge + "|" + t.key, t]));
    }
    return targetsInfo;
  }
  async function profileFromPack(url, name) {
    const m = await post("/api/mapping", { url });
    const assignments = [];
    for (const row of m.rows) for (const target of row.targets || []) assignments.push({ target, name: row.name, imageURL: row.imageURL });
    if (!assignments.length) throw new Error("No badge in this pack fits a Silo badge value, so there is nothing to send to Silo.");
    const failed = await withPngs(assignments, (t) => toast(t));
    const saved = await post("/api/profiles", {
      name, packUrl: url, packName: name,
      data: { assignments, enableBadges: true, replaceExisting: true, fillCombined: true },
    });
    toast(failed.length ? `Profile made. ${failed.length} SVG badge(s) could not be drawn.` : "Profile made.");
    return saved.id;
  }
  const ago = (iso) => {
    if (!iso) return "never";
    const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
    if (s < 60) return "just now";
    if (s < 3600) return `${Math.round(s / 60)} min ago`;
    if (s < 86400) return `${Math.round(s / 3600)} h ago`;
    return `${Math.round(s / 86400)} days ago`;
  };
  const needUser = () => {
    if (me.user) return false;
    view.innerHTML = `<div class="empty">Sign in to keep profiles and connect Silo servers. <a href="#/signin">Sign in</a></div>`;
    return true;
  };

  async function showProfiles() {
    if (needUser()) return;
    view.innerHTML = `<p class="muted">Loading…</p>`;
    let list;
    try { list = (await api("/api/profiles")).profiles; } catch (e) { view.innerHTML = `<div class="empty">${esc(e.message)}</div>`; return; }
    view.innerHTML = `
      <div class="phead"><div class="grow"><h1>Profiles</h1>
        <p>A profile is the badge set one or more Silo servers show: which badge image goes on each Silo badge value.</p></div>
        <a class="btn primary" href="#/">New profile from a pack</a></div>
      <div class="grid" id="plist">${list.length ? list.map((p) => `
        <article class="card">
          <div class="cbody">
            <div class="chead"><h3 title="${esc(p.name)}"><a href="#/profile/${p.id}">${esc(p.name)}</a></h3></div>
            <div class="meta"><span>${p.badges} badge values</span><span class="dot">${p.servers ? `${p.servers} Silo server${p.servers === 1 ? "" : "s"}` : "not on a server yet"}</span></div>
            <div class="note">From ${esc(p.packName || p.packUrl || "several packs")}</div>
            <div class="note">Changed ${esc(ago(p.updated))}</div>
            <div class="actions"><a class="btn primary" href="#/profile/${p.id}">Edit</a><button class="btn" data-del="${p.id}" data-name="${esc(p.name)}">Delete</button></div>
          </div>
        </article>`).join("") : `<div class="empty">No profiles yet. Open a pack and press <b>Make a profile</b>.</div>`}</div>`;
    $("#plist").addEventListener("click", async (e) => {
      const b = e.target.closest("[data-del]");
      if (!b || !confirm(`Delete the profile "${b.dataset.name}"? Silo servers using it keep their badges but stop getting changes.`)) return;
      try { await del("/api/profiles/" + b.dataset.del); toast("Profile deleted."); showProfiles(); } catch (err) { toast(err.message); }
    });
  }

  async function showProfile(id) {
    if (needUser()) return;
    view.innerHTML = `<a class="back" href="#/profiles">← Profiles</a><p class="muted">Loading the profile…</p>`;
    let prof, tinfo, pack = null, rows = [];
    try {
      [prof, tinfo] = await Promise.all([api("/api/profiles/" + id), loadTargets()]);
      if (prof.packUrl) {
        [pack, rows] = await Promise.all([
          api("/api/pack?url=" + encodeURIComponent(prof.packUrl)).catch(() => null),
          post("/api/mapping", { url: prof.packUrl }).then((m) => m.rows).catch(() => []),
        ]);
      }
    } catch (e) { view.innerHTML = `<a class="back" href="#/profiles">← Profiles</a><div class="empty" style="margin-top:14px">${esc(e.message)}</div>`; return; }

    const data = prof.data;
    const assigned = Object.fromEntries(data.assignments.map((a) => [a.target, a]));
    // Badges that can go on a value: images in the pack, the ones whose
    // pattern matched that value first.
    const choices = (pack ? pack.filters : []).filter((f) => f.imageURL).map((f) => ({ name: f.name, imageURL: f.imageURL }));
    const suggested = {};
    for (const r of rows) for (const c of r.candidates || []) (suggested[c] ||= []).push(r.imageURL);
    let showAll = false, dirty = false;

    const optionList = (target) => {
      const cur = assigned[target];
      const sug = new Set(suggested[target] || []);
      const opt = (c) => `<option value="${esc(c.imageURL)}" ${cur && cur.imageURL === c.imageURL ? "selected" : ""}>${esc(c.name)}</option>`;
      const good = choices.filter((c) => sug.has(c.imageURL)), rest = choices.filter((c) => !sug.has(c.imageURL));
      const known = cur && !choices.some((c) => c.imageURL === cur.imageURL) ? `<option value="${esc(cur.imageURL)}" selected>${esc(cur.name)}</option>` : "";
      return `<option value="">Silo's own text badge</option>${known}${good.length ? `<optgroup label="Matches this value">${good.map(opt).join("")}</optgroup>` : ""}${rest.length ? `<optgroup label="Other badges in the pack">${rest.map(opt).join("")}</optgroup>` : ""}`;
    };
    const drawValues = () => {
      $("#values").innerHTML = tinfo.order.map((badge) => {
        const list = tinfo.targets.filter((t) => t.badge === badge && (showAll || assigned[badge + "|" + t.key] || (suggested[badge + "|" + t.key] || []).length));
        if (!list.length) return "";
        return `<section class="panel"><div class="phd"><h2>${esc(tinfo.badges[badge] || badge)}</h2><span class="sub">${list.filter((t) => assigned[badge + "|" + t.key]).length} of ${list.length} with an image</span></div>
          <div class="vrows">${list.map((t) => {
            const id = badge + "|" + t.key, cur = assigned[id];
            return `<div class="vrow">
              <span class="vkey">${esc(t.label || t.key)}</span>
              <span class="vimg">${cur ? `<img class="bimg" src="${esc(cur.imageData || cur.imageURL)}" alt="${esc(cur.name)}">` : `<span class="ttag" style="background:#2a2735;color:#cfcbe0">${esc(t.label || t.key)}</span>`}</span>
              <select class="field" data-target="${esc(id)}" aria-label="Badge for ${esc(t.label || t.key)}">${optionList(id)}</select>
            </div>`;
          }).join("")}</div></section>`;
      }).join("") || `<div class="empty">No Silo value has a badge yet. Turn on <b>Show every Silo value</b> to pick some.</div>`;
    };
    const count = () => Object.keys(assigned).length;
    view.innerHTML = `
      <a class="back" href="#/profiles">← Profiles</a>
      <div class="phead"><div class="grow">
        <input class="field title-input" id="pname" value="${esc(prof.name)}" maxlength="80" aria-label="Profile name">
        <div class="meta" style="margin-top:8px"><span>From <b>${esc(prof.packName || "a pack")}</b></span><span class="dot" id="pcount">${count()} badge values</span>${prof.packUrl ? `<span class="dot"><a href="#/pack/${encodeURIComponent(prof.packUrl)}">Open the pack</a></span>` : ""}</div>
      </div></div>
      <div class="layout">
        <div><div class="phd" style="margin-bottom:12px"><span class="muted small">Pick the badge each Silo value shows. Values left on Silo's own text badge keep Silo's look.</span>
          <label class="toggle"><input type="checkbox" id="showAll"> Show every Silo value</label></div>
          <div id="values" class="stackp"></div></div>
        <aside class="sidecol">
          <section class="panel">
            <div class="phd"><h2>When Silo applies it</h2></div>
            <div class="stack">
              <label class="toggle"><input type="checkbox" id="oEnable" ${data.enableBadges ? "checked" : ""}> Turn on badges that get an image</label>
              <label class="toggle"><input type="checkbox" id="oReplace" ${data.replaceExisting ? "checked" : ""}> Remove images from earlier packs</label>
              <label class="toggle"><input type="checkbox" id="oCombined" ${data.fillCombined ? "checked" : ""}> Use the Dolby Vision badge for DV + HDR10</label>
            </div>
          </section>
          <section class="panel">
            <div class="stack">
              <button class="btn primary" id="save">Save profile</button>
              <a class="btn" href="#/servers">Send to a Silo server</a>
              <button class="btn ghost" id="pdel">Delete profile</button>
            </div>
            <p class="muted small" id="saveMsg" style="margin:10px 0 0">Silo servers using this profile pick up changes within ${Math.round(600 / 60)} minutes.</p>
          </section>
        </aside>
      </div>`;
    drawValues();
    const markDirty = () => { dirty = true; $("#save").textContent = "Save changes"; };
    $("#showAll").addEventListener("change", (e) => { showAll = e.target.checked; drawValues(); });
    $("#values").addEventListener("change", (e) => {
      const sel = e.target.closest("[data-target]");
      if (!sel) return;
      const target = sel.dataset.target;
      if (!sel.value) delete assigned[target];
      else if (!assigned[target] || assigned[target].imageURL !== sel.value) {
        const c = choices.find((x) => x.imageURL === sel.value) || assigned[target];
        assigned[target] = { target, name: c.name, imageURL: sel.value };
      }
      $("#pcount").textContent = `${count()} badge values`;
      markDirty();
      drawValues();
    });
    ["#pname", "#oEnable", "#oReplace", "#oCombined"].forEach((s) => $(s).addEventListener("input", markDirty));
    window.onbeforeunload = () => (dirty ? true : undefined);
    window.addEventListener("hashchange", () => { window.onbeforeunload = null; }, { once: true });
    $("#save").addEventListener("click", async (e) => {
      const btn = e.target;
      btn.disabled = true;
      const list = Object.values(assigned).map((a) => ({ ...a }));
      const failed = await withPngs(list, (t) => { $("#saveMsg").textContent = t; });
      try {
        const saved = await put("/api/profiles/" + id, {
          name: $("#pname").value, packUrl: prof.packUrl, packName: prof.packName,
          data: { assignments: list, enableBadges: $("#oEnable").checked, replaceExisting: $("#oReplace").checked, fillCombined: $("#oCombined").checked },
        });
        saved.data.assignments.forEach((a) => (assigned[a.target] = a));
        dirty = false;
        btn.textContent = "Saved";
        $("#saveMsg").textContent = failed.length ? `Saved, but ${failed.length} SVG badge(s) could not be drawn: ${failed.join("; ")}` : "Saved. Silo servers using this profile pick it up within 10 minutes.";
        toast("Profile saved.");
      } catch (err) { $("#saveMsg").textContent = err.message; toast(err.message); }
      btn.disabled = false;
    });
    $("#pdel").addEventListener("click", async () => {
      if (!confirm(`Delete the profile "${prof.name}"?`)) return;
      try { await del("/api/profiles/" + id); dirty = false; toast("Profile deleted."); location.hash = "#/profiles"; } catch (err) { toast(err.message); }
    });
  }

  // ---- Silo servers
  async function showServers() {
    if (needUser()) return;
    view.innerHTML = `<p class="muted">Loading…</p>`;
    let srv, profiles;
    try { [srv, profiles] = await Promise.all([api("/api/servers"), api("/api/profiles").then((r) => r.profiles)]); }
    catch (e) { view.innerHTML = `<div class="empty">${esc(e.message)}</div>`; return; }
    const profOpts = (sel) => `<option value="">No profile (change nothing)</option>` + profiles.map((p) => `<option value="${p.id}" ${sel === p.id ? "selected" : ""}>${esc(p.name)}</option>`).join("");
    const status = (v) => {
      if (!v.lastSeen) return `<span class="pill-s wait">Waiting for Silo</span><span class="muted small">Paste the link into the plug-in to connect.</span>`;
      const r = v.report;
      const head = r ? (r.ok ? `<span class="pill-s ok">Synced</span>` : `<span class="pill-s bad">Problem</span>`) : `<span class="pill-s ok">Connected</span>`;
      return `${head}<span class="muted small">Last check ${esc(ago(v.lastSeen))}${r && r.plugin ? ` · plug-in ${esc(r.plugin)}` : ""}</span>${r && r.message ? `<div class="rmsg ${r.ok ? "" : "bad"}">${esc(r.message)}</div>` : ""}`;
    };
    view.innerHTML = `
      <div class="phead"><div class="grow"><h1>Silo servers</h1>
        <p>Each Silo server gets a secret sync link. Paste it into the Badgarr plug-in in Silo and the server shows the profile you pick here, checking for changes every ${Math.round(srv.checkSeconds / 60)} minutes.</p></div></div>
      ${srv.secure ? "" : `<div class="msg warn" style="margin-bottom:16px">Badgarr runs on plain <b>http</b>, so sync links travel unencrypted. That is fine on your home network; on the internet put Badgarr behind HTTPS (for example a Cloudflare Tunnel) first.</div>`}
      <div class="layout">
        <div id="slist" class="stackp">${srv.servers.length ? srv.servers.map((v) => `
          <section class="panel" data-id="${v.id}">
            <div class="srow">
              <input class="field" data-f="name" value="${esc(v.name)}" maxlength="60" aria-label="Server name">
              <select class="field" data-f="profile" aria-label="Profile">${profOpts(v.profileId)}</select>
              <label class="toggle"><input type="checkbox" data-f="locked" ${v.locked ? "checked" : ""}> Lock badges in Silo</label>
            </div>
            <div class="sstat">${status(v)}</div>
            <div class="sbtns">
              <button class="btn primary sm" data-act="save">Save</button>
              <button class="btn sm" data-act="link">Make a new link</button>
              <button class="btn ghost sm" data-act="remove">Remove</button>
            </div>
            <div class="linkbox hidden"></div>
          </section>`).join("") : `<div class="empty">No Silo server yet. Add one on the right.</div>`}</div>
        <aside class="sidecol">
          <section class="panel">
            <div class="phd"><h2>Add a Silo server</h2></div>
            <form id="addForm" class="stack">
              <input class="field" id="nName" placeholder="Name, such as Living room" maxlength="60" required>
              <select class="field" id="nProfile">${profOpts(profiles[0] && profiles[0].id)}</select>
              <label class="toggle"><input type="checkbox" id="nLocked" checked> Lock badges in Silo</label>
              <button class="btn primary" type="submit">Add server</button>
            </form>
            <div class="linkbox hidden" id="newLink"></div>
            <p class="muted small" style="margin:12px 0 0"><b>Lock</b> means badges can only be changed here: the plug-in's page in Silo shows the sync status instead of the pack tools.</p>
          </section>
        </aside>
      </div>`;
    const showLink = (box, link) => {
      box.classList.remove("hidden");
      box.innerHTML = `<b>Sync link</b><span class="muted small">Copy it now: Badgarr shows it only this once.</span>
        <div class="custom" style="margin-top:6px"><input class="field mono" readonly value="${esc(link)}"><button class="btn primary" type="button" data-copylink>Copy</button></div>
        <ol class="steps"><li>In Silo, open <b>Admin › Plugins › Badgarr</b> settings.</li><li>Paste the link under <b>Badgarr sync link</b> and save.</li><li>The plug-in syncs within a minute; this page then shows <b>Synced</b>.</li></ol>`;
      box.querySelector("input").select();
      box.querySelector("[data-copylink]").onclick = async () => {
        try { await navigator.clipboard.writeText(link); toast("Link copied."); } catch { prompt("Copy the sync link:", link); }
      };
    };
    const profileValue = (s) => (s.value ? +s.value : null);
    $("#addForm").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        const r = await post("/api/servers", { name: $("#nName").value, profileId: profileValue($("#nProfile")), locked: $("#nLocked").checked });
        $("#addForm").classList.add("hidden");
        showLink($("#newLink"), r.link);
        $("#newLink").insertAdjacentHTML("beforeend", `<button class="btn sm" id="done" style="margin-top:10px">Done</button>`);
        $("#done").onclick = showServers;
      } catch (err) { toast(err.message); }
    });
    $("#slist").addEventListener("click", async (e) => {
      const b = e.target.closest("[data-act]");
      if (!b) return;
      const card = b.closest("[data-id]"), id = card.dataset.id;
      const f = (n) => card.querySelector(`[data-f="${n}"]`);
      try {
        if (b.dataset.act === "save") {
          await put("/api/servers/" + id, { name: f("name").value, profileId: profileValue(f("profile")), locked: f("locked").checked });
          toast("Saved. Silo picks it up at its next check.");
        } else if (b.dataset.act === "link") {
          if (!confirm("Make a new sync link? The current link stops working, so you must paste the new one into Silo.")) return;
          const r = await post(`/api/servers/${id}/link`);
          showLink(card.querySelector(".linkbox"), r.link);
        } else if (b.dataset.act === "remove") {
          if (!confirm(`Remove "${f("name").value}"? Its sync link stops working; Silo keeps the badges it has.`)) return;
          await del("/api/servers/" + id);
          toast("Removed.");
          showServers();
        }
      } catch (err) { toast(err.message); }
    });
  }

  // ---- account
  function showAccount() {
    const u = me.user;
    if (!u) { location.hash = "#/signin"; return; }
    view.innerHTML = `
      <div class="auth"><div class="panel">
        <div class="user" style="padding:0 0 16px"><span class="avatar" style="width:44px;height:44px;font-size:18px">${avatarHTML(u)}</span>
          <span class="nm"><b style="font-size:16px">${esc(u.name || u.email)}</b><span>${esc(u.email || "")}</span></span></div>
        <div class="facts" style="margin-bottom:16px">
          <div class="stat"><b>${favorites.size}</b><span>favorites</span></div>
          <div class="stat"><b>${u.isAdmin ? "Admin" : "Member"}</b><span>role</span></div>
        </div>
        <div class="stack">
          <a class="btn" href="#/favorites">${ICON.star}Your favorites</a>
          <button class="btn ghost" id="logout2">Sign out</button>
        </div>
        <p class="muted small" style="margin:14px 0 0">Badgarr ${esc(me.version)}</p>
      </div></div>`;
    $("#logout2").onclick = signOut;
  }

  // ---- boot
  loadMe().then(route).catch((e) => { view.innerHTML = `<div class="empty">${esc(e.message)}</div>`; });
})();
