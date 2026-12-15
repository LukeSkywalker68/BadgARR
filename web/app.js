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
  const gallery = { q: "", collection: "", type: "", sort: "popular" };

  async function loadMe() {
    me = await api("/api/me");
    $("#ver").textContent = me.version;
    renderWho();
    if (me.user) {
      try { favorites = new Set((await api("/api/favorites")).favorites); } catch { /* keep */ }
    } else favorites = new Set();
  }
  function renderWho() {
    const u = me && me.user;
    $("#who").innerHTML = u
      ? `${u.avatar ? `<img src="${esc(u.avatar)}" alt="" referrerpolicy="no-referrer">` : ""}<span class="name">${esc(u.name || u.email)}</span><button class="ghost" id="logout">Sign out</button>`
      : `<a class="btn" href="#/signin">Sign in</a>`;
    const out = $("#logout");
    if (out) out.onclick = async () => { await post("/auth/logout"); await loadMe(); route(); toast("Signed out."); };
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
  ];
  function route() {
    const h = location.hash || "#/";
    document.querySelectorAll("[data-nav]").forEach((a) => a.classList.toggle("on",
      (a.dataset.nav === "packs" && (h === "#/" || h.startsWith("#/pack"))) || (a.dataset.nav === "favorites" && h === "#/favorites")));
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
      <section class="hero">
        <h1>${favOnly ? "Your <em>favorite</em> packs" : "Every Nuvio badge pack, <em>ready for Silo</em>."}</h1>
        <p>${favOnly ? "Packs you starred. Star more from the full list." : "Browse community badge packs, test them on real release names, and (next) build your own setup for the Badgarr plug-in in Silo."}</p>
      </section>
      ${favOnly ? "" : `<div class="stats"><span><b>${cat.packs.length}</b>packs</span><span><b>${totalBadges.toLocaleString()}</b>badges</span><span><b>${creators}</b>creators</span></div>`}
      <div class="filters">
        <input type="search" id="q" placeholder="Search packs, creators, styles…" value="${esc(gallery.q)}" aria-label="Search">
        <select id="type" aria-label="Type">
          <option value="">All types</option><option value="image">Image badges</option><option value="mixed">Image + text</option>
          <option value="animated">Animated</option><option value="light">For light screens</option>
        </select>
        <select id="sort" aria-label="Sort">
          <option value="popular">Most popular</option><option value="most">Most badges</option><option value="fewest">Fewest badges</option><option value="az">A – Z</option>
        </select>
      </div>
      <div class="chips" id="chips">
        <button data-col="" class="${gallery.collection ? "" : "on"}">All<span>${cat.packs.length}</span></button>
        ${(cat.collections || []).map((c) => `<button data-col="${esc(c.id)}" class="${gallery.collection === c.id ? "on" : ""}">${esc(c.name)}<span>${counts[c.id] || 0}</span></button>`).join("")}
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
      $("#grid").innerHTML = list.length ? list.map((p) => cardHTML(p, colName)).join("")
        : `<div class="empty" style="grid-column:1/-1">${favOnly ? (me.user ? "No favorites yet. Press ☆ on a pack to add it." : `<a href="#/signin">Sign in</a> to keep favorites.`) : "No pack matches."}</div>`;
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
    $("#grid").addEventListener("click", async (e) => {
      const star = e.target.closest("[data-star]"), copy = e.target.closest("[data-copy]"), frame = e.target.closest("[data-open]");
      if (star) {
        const on = await toggleFavorite(star.dataset.star);
        star.classList.toggle("on", on); star.textContent = on ? "★" : "☆";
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
      <div class="frame ${p.bg === "light" ? "light" : "dark"}" data-open="${esc(p.url)}" title="Open ${esc(p.name)}">
        ${(p.preview || []).map((x) => `<img loading="lazy" src="${esc(x.i)}" alt="${esc(x.n)}" title="${esc(x.n)}">`).join("") || '<span class="muted">No preview</span>'}
        ${p.animated ? '<span class="flag">Animated</span>' : ""}
      </div>
      <div class="body">
        <div class="title">
          <h3><a href="${link}">${esc(p.name)}</a></h3>
          <button class="star ${fav ? "on" : ""}" data-star="${esc(p.url)}" title="${fav ? "Remove from favorites" : "Add to favorites"}" aria-label="Favorite">${fav ? "★" : "☆"}</button>
        </div>
        <div class="meta">by <b>${esc(p.creator || "unknown")}</b> · ${p.badges} badges${groups ? ` · ${groups} groups` : ""}</div>
        <div class="tags">${p.collection ? `<span class="tag">${esc(colName[p.collection] || p.collection)}</span>` : ""}</div>
        ${p.note ? `<div class="note">${esc(p.note)}</div>` : ""}
        <div class="url" title="${esc(p.url)}">${esc(p.url.replace(/^https?:\/\//, ""))}</div>
        <div class="actions">
          <a class="btn" href="${link}">Live test</a>
          <button class="ghost" data-copy="${esc(p.url)}">Copy badge URL</button>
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
    const light = info && info.bg === "light";
    const groups = pack.groups.length ? pack.groups : [{ id: "", name: "Badges" }];
    const groupOf = (f) => (pack.groups.length ? f.groupId : "");
    const enabled = pack.filters.filter((f) => f.isEnabled !== false).length;
    const fav = favorites.has(url);
    let sample = 0, custom = "", hits = new Set(), onlyHits = false, opened = -1;
    view.innerHTML = `
      <a class="back" href="#/">← All packs</a>
      <div class="packhead">
        <div class="grow">
          <h1>${esc(name)}</h1>
          <div class="meta">${info ? `by <b>${esc(info.creator)}</b> · ` : ""}${pack.filters.length} badges · ${enabled} on · ${pack.groups.length} groups${info && info.note ? " · " + esc(info.note) : ""}</div>
        </div>
        <button class="ghost" id="fav">${fav ? "★ Favorite" : "☆ Add to favorites"}</button>
        <button class="ghost" id="copy">Copy badge URL</button>
      </div>
      <section class="panel">
        <h2>Live test</h2>
        <div class="seg" id="samples">${SAMPLES.map(([t], i) => `<button data-s="${i}" class="${i === 0 ? "on" : ""}">${esc(t)}</button>`).join("")}</div>
        <div class="custom hidden" id="customRow"><input type="text" id="customName" placeholder="Paste a release or file name…" aria-label="Release name"><button id="customGo">Test</button></div>
        <div class="stream ${light ? "light" : ""}">
          <div class="fname" id="fname"></div>
          <div class="row" id="matched"></div>
        </div>
      </section>
      <section class="panel">
        <div style="display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;margin-bottom:12px">
          <h2 style="margin:0">All badges</h2>
          <label class="toggle"><input type="checkbox" id="onlyHits"> Only badges that match the test</label>
        </div>
        <div id="groups"></div>
        ${pack.broken && pack.broken.length ? `<p class="muted">${pack.broken.length} badge pattern(s) could not be read and never match.</p>` : ""}
      </section>`;
    const drawGroups = () => {
      $("#groups").innerHTML = groups.map((g) => {
        const items = pack.filters.map((f, i) => [f, i]).filter(([f, i]) => groupOf(f) === g.id && (!onlyHits || hits.has(i)));
        if (!items.length) return "";
        return `<div class="group"><h3>${esc(g.name)} <span>(${items.length})</span></h3><div class="badges">${items.map(([f, i]) =>
          `<div class="badge ${hits.has(i) ? "hit" : ""} ${f.isEnabled === false ? "off" : ""}" data-i="${i}" title="${esc(f.name)}${f.isEnabled === false ? " (off in this pack)" : ""}">${badgeHTML(f)}<span class="lbl">${esc(f.name)}</span></div>`
        ).join("")}</div>${items.some(([, i]) => i === opened) ? `<div class="pattern"><b>${esc(pack.filters[opened].name)}</b> matches: ${esc(pack.filters[opened].pattern || "(no pattern)")}</div>` : ""}</div>`;
      }).join("") || `<p class="muted">No badge in this pack matches the test name.</p>`;
    };
    const runTest = async () => {
      const text = sample === 3 ? custom : SAMPLES[sample][1];
      $("#fname").textContent = text || "Paste a release name above to test it.";
      if (!text) { hits = new Set(); $("#matched").innerHTML = ""; drawGroups(); return; }
      $("#matched").innerHTML = `<span class="muted">Testing…</span>`;
      try {
        const r = await post("/api/test", { url, names: [text] });
        const idx = r.matches[0];
        hits = new Set(idx);
        $("#matched").innerHTML = idx.length ? idx.map((i) => badgeHTML(pack.filters[i])).join("") : `<span class="muted">No badges match this name.</span>`;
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
      $("#fav").textContent = on ? "★ Favorite" : "☆ Add to favorites";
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
          ${s.github ? `<a class="btn ghost" href="/auth/github/start">Continue with GitHub</a>` : ""}
          ${s.google ? `<a class="btn ghost" href="/auth/google/start">Continue with Google</a>` : ""}
        </div><div class="or">or</div>` : ""}
        <form id="emailForm">
          <label for="email">Email</label>
          <input type="email" id="email" required autocomplete="email" placeholder="you@example.com">
          <button type="submit">Send code</button>
        </form>
        <form id="codeForm" class="hidden">
          <label for="code">6-digit code</label>
          <input type="text" id="code" class="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required>
          <button type="submit">Sign in</button>
          <button type="button" class="ghost" id="restart">Use another email</button>
        </form>
        <div id="authMsg" style="margin-top:12px"></div>
        ${me.emailByLog ? `<p class="muted" style="font-size:13px;margin-bottom:0">This server has no email set up yet, so codes are written to its log: run <code>docker logs badgarr</code>.</p>` : ""}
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

  // ---- boot
  loadMe().then(route).catch((e) => { view.innerHTML = `<div class="empty">${esc(e.message)}</div>`; });
})();
