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
  ];
  function route() {
    const h = location.hash || "#/";
    const tab = h === "#/favorites" ? "favorites" : h.startsWith("#/account") || h.startsWith("#/signin") ? "account" : "packs";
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
            <div class="phd"><h2>Use in Silo</h2><span class="tag hl">Soon</span></div>
            <p class="muted small" style="margin:0">Next, you'll add this pack to a profile here, connect your Silo server with a sync link, and the Badgarr plug-in will apply it to your posters.</p>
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
