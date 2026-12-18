// BadgARR in Silo's web player (MIT), next to Silo Rating Icons.
//
// - Roger Ebert: Silo Rating Icons has no icon for it, so on Silo's own
//   ratings row this puts a thumb up (3 stars of 4 and more) or down in place
//   of Silo's "Roger Ebert" text mark, or hides the rating, as chosen on
//   BadgARR's Rating Icons page: a solid gold thumb on a black badge with a
//   gold ring (Official) or MDBList's thumbs (Alternative).
// - The Reception look (when chosen): on a title page, a block like MDBList's
//   Reception in place of Silo's row: each source's icon, its score with its
//   scale (74%, 67/100, 3.0/5, 1.5/4) and the votes behind it, with the
//   awards on a line of their own: the IMDb Top 250 rank and Metacritic's
//   Must-See (Must-Watch for TV). Its size follows the overall icon size. Silo's row stays in the page, hidden, so Silo Rating Icons keeps
//   working on it; the icons are painted by that script's stylesheet (any
//   element with data-silo-ri), so they follow the choices made on BadgARR.
//   Without Silo Rating Icons the sources show as text marks. On a movie
//   page the poster's top then lines up with the title's, as on MDBList
//   (Silo lines its bottom up with the buttons', so a taller block moved it
//   down).
//
// Called as badgarrWebPlayer(SETTINGS, onSilo, OPTS): SETTINGS are BadgARR's
// saved rating icons (the userscript's own stored settings win, as they
// include changes made in its panel); onSilo says the page is known to be
// Silo, else it starts only once the page shows itself to be Silo; OPTS holds
// the look ("row" or "reception") and BadgARR's own icons as data: URIs.
function badgarrWebPlayer(SETTINGS, onSilo, OPTS) {
  "use strict";
  var KEY = "silo-rating-icons:settings";
  var TOP250_KEY = "silo-rating-icons:top250";
  var ITEM_URL = /\/api\/v2\/catalog\/items\/([^/?#]+)(?:[?#]|$)/;
  var SCORE = /^\d+(?:[.,]\d+)?\s*%?$/;
  var RECEPTION = OPTS && OPTS.look === "reception";
  var LOCAL = (OPTS && OPTS.icons) || {};
  var EBERT = "Roger Ebert";
  var NAMES = {
    imdb: "IMDb", tmdb: "TMDB", rt_critic: "RT", rt_audience: "RT Audience", metacritic: "Metacritic",
    letterboxd: "Letterboxd", trakt: "Trakt", tvdb: "TVDB", rogerebert: EBERT, mdblist: "MDBList",
  };
  var TITLES = {
    rt_critic: "Rotten Tomatoes critics", rt_audience: "Rotten Tomatoes audience", tvdb: "TheTVDB",
  };
  // The sources with icons in Silo Rating Icons.
  var ICONS = { imdb: 1, tmdb: 1, rt_critic: 1, rt_audience: 1, metacritic: 1, letterboxd: 1, trakt: 1, tvdb: 1 };
  // Sources added beyond the ones Silo shows, in this order: Silo Rating
  // Icons' own list, then BadgARR's extra one.
  var MORE = ["rt_critic", "rt_audience", "metacritic", "letterboxd", "trakt", "tvdb", "rogerebert"];
  var DEFAULT_SCALES = { imdb: 0.9, tmdb: 0.9, letterboxd: 0.8 };
  var FRESH_AT = 60;
  var items = new Map();

  function isSilo() {
    return document.documentElement.getAttribute("data-theme") === "midnight-cinema" || /^Silo\b/.test(document.title);
  }

  function settings() {
    try {
      var s = JSON.parse(localStorage.getItem(KEY) || "null");
      if (s && typeof s === "object" && s.modes) return s;
    } catch (e) {
      /* fall back to BadgARR's */
    }
    return SETTINGS;
  }

  function modeOf(s, source) {
    return (s.modes && s.modes[source]) || (ICONS[source] || source === "rogerebert" ? "logo" : "text");
  }

  function scaleOf(s, source, mode) {
    var key = source !== "top250" && mode === "mdblist" ? source + "@alt" : source;
    var k = Number.parseFloat(s.scales && s.scales[key]);
    return k > 0 ? k : DEFAULT_SCALES[key] || 1;
  }

  // Roger Ebert's thumb: up from 3 stars of 4 (75 of 100).
  function ebertIcon(score100, mode) {
    var key = (mode === "mdblist" ? "rogerebert_mdblist_" : "rogerebert_") + (score100 >= 75 ? "up" : "down");
    return LOCAL[key] ? key : "";
  }

  // ------------------------------------------------------------ item data --
  // Silo's title page asks GET /api/v2/catalog/items/{id}: "ratings" (the
  // sources Silo shows, with their names) and "rating_sources" (0-100 scores
  // with vote counts). The hook passes every response through untouched and
  // reads a copy. Only the Reception look needs it.
  function hookFetch() {
    var real = window.fetch;
    if (typeof real !== "function" || real.__badgarrReception) return;
    var hooked = function (input, init) {
      var promise = real.apply(this, arguments);
      try {
        var url = typeof input === "string" ? input : input instanceof URL ? input.href : input && input.url;
        var method = ((init && init.method) || (input && input.method) || "GET").toUpperCase();
        var m = method === "GET" && typeof url === "string" && ITEM_URL.exec(url);
        if (m) {
          var id = decodeURIComponent(m[1]);
          promise
            .then(function (res) {
              return res.ok ? res.clone().json() : null;
            })
            .then(function (body) {
              if (!body || !Array.isArray(body.ratings)) return;
              items.set(id, {
                kind: String(body.type || body.item_type || body.kind || "").toLowerCase(),
                imdbId: typeof body.imdb_id === "string" ? body.imdb_id : "",
                ratings: body.ratings,
                sources: Array.isArray(body.rating_sources) ? body.rating_sources : [],
              });
              schedule();
            })
            .catch(function () {});
        }
      } catch (e) {
        /* never break the page's own request */
      }
      return promise;
    };
    hooked.__badgarrReception = true;
    window.fetch = hooked;
  }

  // ---------------------------------------------------------------- styles --
  function addStyle() {
    if (document.getElementById("badgarr-web-player")) return;
    var css = [
      "[data-badgarr-hidden],[data-badgarr-off]{display:none!important;}",
      // BadgARR's own icons, sized like Silo Rating Icons' ones.
      "[data-badgarr-icon]{--bgr-h:calc(var(--silo-ri-px,13px) * var(--silo-ri-scale,1.5) * var(--silo-ri-k,1));display:inline-block;" +
        "flex:none;width:var(--bgr-h);height:var(--bgr-h);background:center/contain no-repeat;vertical-align:middle;font-style:normal;}",
    ];
    Object.keys(LOCAL).forEach(function (key) {
      if (/^[a-z0-9_]+$/.test(key) && /^data:image\/(png|svg\+xml);base64,[A-Za-z0-9+/=]+$/.test(LOCAL[key])) {
        css.push('[data-badgarr-icon="' + key + '"]{background-image:url("' + LOCAL[key] + '");}');
      }
    });
    if (RECEPTION) {
      // Sized from the overall icon size (Silo Rating Icons' --silo-ri-scale,
      // 1.5 by default): at 1.5, 21px icons and scores.
      css.push(
        "[data-badgarr-row]{display:none!important;}",
        "@media (min-width:1024px){[data-badgarr-hero]{align-items:flex-start!important;}}",
        "[data-badgarr-reception]{margin:10px 0 4px;color:inherit;}",
        "[data-badgarr-reception] .bgr-h{display:flex;align-items:center;gap:12px;margin:0 0 8px;font-size:11px;font-weight:700;" +
          "letter-spacing:.14em;text-transform:uppercase;opacity:.6;}",
        "[data-badgarr-reception] .bgr-h::after{content:'';flex:1;height:1px;background:currentColor;opacity:.3;}",
        "[data-badgarr-reception] .bgr-list{display:flex;flex-wrap:wrap;gap:10px 26px;align-items:flex-start;}",
        "[data-badgarr-reception] .bgr-r{display:flex;flex-direction:column;gap:3px;}",
        "[data-badgarr-reception] .bgr-top{display:flex;align-items:center;gap:7px;white-space:nowrap;}",
        "[data-badgarr-reception] i[data-silo-ri],[data-badgarr-reception] i[data-badgarr-icon]{--silo-ri-px:14px;font-style:normal;}",
        "[data-badgarr-reception] .bgr-award i[data-silo-ri]{--silo-ri-px:10px;}",
        "[data-badgarr-reception] .bgr-score{font-size:calc(var(--silo-ri-scale,1.5) * 14px);font-weight:700;line-height:1;letter-spacing:-.01em;}",
        "[data-badgarr-reception] .bgr-score small{margin-left:2px;font-size:calc(var(--silo-ri-scale,1.5) * 7.5px);font-weight:500;" +
          "opacity:.65;letter-spacing:0;}",
        "[data-badgarr-reception] .bgr-votes{font-size:12px;opacity:.6;}",
        "[data-badgarr-reception] .bgr-mark{display:inline-block;padding:3px 6px;border-radius:6px;font-size:12px;font-weight:700;" +
          "background:rgba(255,255,255,.12);}",
        "[data-badgarr-reception] .bgr-awards{display:flex;flex-wrap:wrap;align-items:center;gap:6px 22px;margin-top:10px;}",
        "[data-badgarr-reception] .bgr-award{display:flex;align-items:center;gap:6px;font-size:14px;}",
        "[data-badgarr-reception] .bgr-award b{font-weight:700;}",
        "[data-badgarr-reception] .bgr-award span{opacity:.75;}"
      );
    }
    var style = document.createElement("style");
    style.id = "badgarr-web-player";
    style.textContent = css.join("\n");
    (document.head || document.documentElement).appendChild(style);
  }

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text != null) n.textContent = text;
    return n;
  }

  function setAttr(node, name, value) {
    if (node.getAttribute(name) !== value) node.setAttribute(name, value);
  }

  function setFlag(node, name, on) {
    if (on && !node.hasAttribute(name)) node.setAttribute(name, "");
    else if (!on && node.hasAttribute(name)) node.removeAttribute(name);
  }

  // ------------------------------------------------- Roger Ebert on Silo's row --
  // The score that follows a mark, as Silo Rating Icons reads it.
  function scoreAfter(node) {
    var n = node.nextSibling;
    while (n && n.nodeType === Node.TEXT_NODE && !n.textContent.trim()) n = n.nextSibling;
    if (!n) return null;
    var text = n.textContent.trim();
    return SCORE.test(text) ? Number.parseFloat(text.replace(",", ".")) : null;
  }

  // A <i>, not a <span>: Silo Rating Icons only looks at spans.
  function markEbert(s) {
    var mode = modeOf(s, "rogerebert");
    var spans = document.querySelectorAll("span");
    for (var i = 0; i < spans.length; i++) {
      var mark = spans[i];
      if (mark.childElementCount !== 0 || mark.textContent.trim() !== EBERT || mark.closest("[data-badgarr-reception]")) continue;
      var stars = scoreAfter(mark);
      if (stars == null || !(stars > 0 && stars <= 4)) continue;
      var entry = mark.closest(".flex-wrap > span") || mark.closest(".whitespace-nowrap") || mark.parentElement;
      setFlag(entry, "data-badgarr-off", mode === "hide");
      var prev = mark.previousElementSibling;
      var ours = prev && prev.hasAttribute("data-badgarr-icon") ? prev : null;
      var key = mode === "text" ? "" : ebertIcon(stars * 25, mode);
      if (!key) {
        if (ours) ours.remove();
        setFlag(mark, "data-badgarr-hidden", false);
        continue;
      }
      if (!ours) {
        ours = el("i");
        // Measured while the text still shows, as Silo Rating Icons does.
        ours.style.setProperty("--silo-ri-px", (Number.parseFloat(getComputedStyle(mark).fontSize) || 13) + "px");
        ours.setAttribute("role", "img");
        mark.parentNode.insertBefore(ours, mark);
      }
      setAttr(ours, "data-badgarr-icon", key);
      setAttr(ours, "aria-label", EBERT);
      if (ours.title !== EBERT) ours.title = EBERT;
      var k = String(scaleOf(s, "rogerebert", mode));
      if (ours.style.getPropertyValue("--silo-ri-k") !== k) ours.style.setProperty("--silo-ri-k", k);
      setFlag(mark, "data-badgarr-hidden", true);
    }
  }

  // -------------------------------------------------------------- Reception --
  function currentId() {
    var m = /^\/item\/([^/?#]+)/.exec(location.pathname);
    return m ? decodeURIComponent(m[1]) : null;
  }

  // The title page's score row, found the way Silo Rating Icons finds it.
  function scoreRow() {
    var list = document.querySelectorAll("div.flex-wrap > span > span.whitespace-nowrap");
    for (var i = 0; i < list.length; i++) {
      var row = list[i].parentElement.parentElement;
      if (row.closest("[data-silo-ri-skip],[data-badgarr-reception]")) continue;
      return row;
    }
    return null;
  }

  function display(source, score) {
    switch (source) {
      case "imdb":
      case "tvdb":
        return [(score / 10).toFixed(1), "/10"];
      case "letterboxd":
        return [(score / 20).toFixed(1), "/5"];
      case "rogerebert":
        return [(score / 25).toFixed(1), "/4"];
      case "rt_critic":
      case "rt_audience":
      case "trakt":
        return [String(Math.round(score)), "%"];
      default:
        return [String(Math.round(score)), "/100"];
    }
  }

  function votesText(n) {
    if (!(n > 0)) return "";
    var short = function (v) {
      return v.toFixed(1).replace(/\.0$/, "");
    };
    if (n >= 1e6) return short(n / 1e6) + "M votes";
    if (n >= 1e3) return short(n / 1e3) + "K votes";
    return n + (n === 1 ? " vote" : " votes");
  }

  function iconFor(s, source, score) {
    if (source === "rt_critic") {
      if (s.certifiedFresh && score >= s.certifiedFreshAt) return "rt_certified";
      return score >= FRESH_AT ? "rt_fresh" : "rt_rotten";
    }
    if (source === "rt_audience") {
      if (s.verifiedHot && score >= s.verifiedHotAt) return "rt_verified_hot";
      return score >= FRESH_AT ? "rt_audience_fresh" : "rt_audience_rotten";
    }
    return source;
  }

  function icon(attr, key, set, k, title) {
    var i = el("i");
    i.setAttribute(attr, key);
    if (set) i.setAttribute("data-silo-ri-set", set);
    i.style.setProperty("--silo-ri-k", String(k));
    i.setAttribute("role", "img");
    i.setAttribute("aria-label", title);
    i.title = title;
    return i;
  }

  // The sources to show, in order, with their scores and votes.
  function entries(data, s) {
    var score = new Map();
    var votes = new Map();
    var names = {};
    var order = [];
    data.sources.forEach(function (r) {
      if (!r || typeof r.source !== "string") return;
      score.set(r.source, +r.score);
      if (+r.votes > 0) votes.set(r.source, +r.votes);
    });
    data.ratings.forEach(function (r) {
      if (!r || typeof r.source !== "string" || order.indexOf(r.source) >= 0) return;
      order.push(r.source);
      if (typeof r.name === "string") names[r.source] = r.name;
      if (!score.has(r.source)) score.set(r.source, +r.score);
    });
    MORE.forEach(function (src) {
      if (order.indexOf(src) < 0 && score.has(src)) order.push(src);
    });
    var out = [];
    order.forEach(function (src) {
      var v = score.get(src);
      var mode = modeOf(s, src);
      if (mode === "hide" || !(v > 0 && v <= 100)) return;
      out.push({ source: src, score: v, votes: votes.get(src) || 0, mode: mode, name: NAMES[src] || names[src] || src });
    });
    return out;
  }

  function top250Rank(data, s, tv) {
    if (!s.top250 || !data.imdbId || modeOf(s, "imdb") === "hide") return 0;
    try {
      var cached = JSON.parse(localStorage.getItem(TOP250_KEY) || "null");
      var list = cached && cached.data && (tv ? cached.data.show : cached.data.movie);
      return (list && +list[data.imdbId]) || 0;
    } catch (e) {
      return 0;
    }
  }

  function markFor(s, e, painted) {
    var title = TITLES[e.source] || e.name;
    var iconMode = e.mode === "logo" || e.mode === "mdblist";
    if (e.source === "rogerebert" && iconMode && ebertIcon(e.score, e.mode)) {
      return icon("data-badgarr-icon", ebertIcon(e.score, e.mode), "", scaleOf(s, e.source, e.mode), title);
    }
    if (painted && ICONS[e.source] && iconMode) {
      return icon("data-silo-ri", iconFor(s, e.source, e.score), e.mode === "mdblist" ? "mdblist" : "official", scaleOf(s, e.source, e.mode), title);
    }
    return el("span", "bgr-mark", e.name);
  }

  function build(list, s, tv, rank, painted) {
    var block = el("div");
    block.setAttribute("data-badgarr-reception", "");
    block.appendChild(el("div", "bgr-h", "Reception"));
    var row = el("div", "bgr-list");
    list.forEach(function (e) {
      var r = el("div", "bgr-r");
      r.title = TITLES[e.source] || e.name;
      var top = el("div", "bgr-top");
      top.appendChild(markFor(s, e, painted));
      var d = display(e.source, e.score);
      var sc = el("span", "bgr-score", d[0]);
      sc.appendChild(el("small", null, d[1]));
      top.appendChild(sc);
      r.appendChild(top);
      if (e.votes) r.appendChild(el("span", "bgr-votes", votesText(e.votes)));
      row.appendChild(r);
    });
    block.appendChild(row);
    // The awards, named, on a line of their own: the IMDb Top 250 rank, and
    // Metacritic's Must-See (Must-Watch for TV), which at icon size beside
    // the score read like a logo without a score.
    var awards = el("div", "bgr-awards");
    var award = function (source, name, words) {
      var a = el("div", "bgr-award");
      var mode = modeOf(s, source);
      if (painted && ICONS[source] && mode !== "text") a.appendChild(icon("data-silo-ri", source, mode === "mdblist" ? "mdblist" : "official", 1, name));
      else a.appendChild(el("span", "bgr-mark", name));
      words.forEach(function (w) {
        a.appendChild(w);
      });
      awards.appendChild(a);
    };
    if (rank) award("imdb", "IMDb", [el("b", null, "#" + rank), el("span", null, "Top 250")]);
    var meta = list.filter(function (e) {
      return e.source === "metacritic";
    })[0];
    if (meta && s.mustSee && meta.score >= s.mustSeeAt) award("metacritic", "Metacritic", [el("b", null, tv ? "Must-Watch" : "Must-See")]);
    if (awards.firstChild) block.appendChild(awards);
    return block;
  }

  function renderReception(s) {
    var id = currentId();
    var data = id && items.get(id);
    var row = data ? scoreRow() : null;
    var tv = data ? /series|show|season|episode|tv/.test(data.kind) : false;
    var list = data && row ? entries(data, s) : [];
    var rank = data ? top250Rank(data, s, tv) : 0;
    var painted = !!document.getElementById("silo-rating-icons");
    var sig = JSON.stringify([id, list, rank, painted, s.scale, s.scales, s.mustSee, s.mustSeeAt, s.certifiedFresh, s.certifiedFreshAt, s.verifiedHot, s.verifiedHotAt]);
    var old = document.querySelectorAll("[data-badgarr-reception]");
    var keep = null;
    for (var i = 0; i < old.length; i++) {
      if (row && !keep && old[i].previousElementSibling === row && old[i].getAttribute("data-sig") === sig) keep = old[i];
      else old[i].remove();
    }
    // Show every row again, then hide the one a block stands for. Both happen
    // before the page is painted, so the row never flickers.
    var marked = document.querySelectorAll("[data-badgarr-row]");
    for (var j = 0; j < marked.length; j++) marked[j].removeAttribute("data-badgarr-row");
    if (!row || !list.length) return alignPoster(null);
    row.setAttribute("data-badgarr-row", "");
    var block = keep;
    if (!block) {
      block = build(list, s, tv, rank, painted);
      block.setAttribute("data-sig", sig);
      row.parentNode.insertBefore(block, row.nextSibling);
    }
    alignPoster(block);
  }

  // The row that holds the poster and the info column with the block: Silo
  // draws the poster (.media-card-image) just before that column, and lines
  // their bottoms up from 1024px wide. Marked, the poster's top lines up with
  // the title's instead, as on MDBList: the top of the logo as drawn (Silo
  // centres it in its box), or of the title text, below the "MOVIE ·
  // STUDIO" line. Series pages have no poster, so nothing is marked.
  function alignPoster(block) {
    var hero = null, copy = null, poster = null;
    for (var n = block; n && n.parentElement; n = n.parentElement) {
      var prev = n.previousElementSibling;
      if (prev && prev.classList.contains("media-card-image")) {
        hero = n.parentElement;
        copy = n;
        poster = prev;
        break;
      }
    }
    var marked = document.querySelectorAll("[data-badgarr-hero]");
    for (var i = 0; i < marked.length; i++) if (marked[i] !== hero) marked[i].removeAttribute("data-badgarr-hero");
    var moved = document.querySelectorAll("[data-badgarr-poster]");
    for (var j = 0; j < moved.length; j++) {
      if (moved[j] !== poster) {
        moved[j].style.marginTop = "";
        moved[j].removeAttribute("data-badgarr-poster");
      }
    }
    if (!hero) return;
    setFlag(hero, "data-badgarr-hero", true);
    var top = getComputedStyle(hero).flexDirection === "row" ? titleTop(copy) : 0;
    var margin = top > 0 && top < 400 ? Math.round(top) + "px" : "";
    if (poster.style.marginTop !== margin) poster.style.marginTop = margin;
    setFlag(poster, "data-badgarr-poster", !!margin);
  }

  // How far below the top of the info column the title starts: its logo as
  // drawn, or its text. 0 when there is no title yet.
  function titleTop(copy) {
    var t = copy.querySelector('img[src], h1:not(.sr-only), [data-testid="detail-hero-title-pending"]');
    if (!t) return 0;
    var box = t.getBoundingClientRect();
    var top = box.top;
    if (t.tagName === "IMG") {
      if (!t.complete || !t.naturalWidth) {
        t.addEventListener("load", schedule, { once: true });
        return 0;
      }
      // object-fit: contain, at object-position's height (centre by default).
      var cs = getComputedStyle(t);
      if (cs.objectFit === "contain") {
        var drawn = t.naturalHeight * Math.min(box.width / t.naturalWidth, box.height / t.naturalHeight);
        var y = (cs.objectPosition.split(" ")[1] || "50%").trim();
        var at = /%$/.test(y) ? Number.parseFloat(y) / 100 : 0.5;
        top += Math.max(0, box.height - drawn) * at;
      }
    }
    return top - copy.getBoundingClientRect().top;
  }

  // ------------------------------------------------------------------ run --
  var queued = false;
  function schedule() {
    if (queued) return;
    queued = true;
    setTimeout(function () {
      queued = false;
      var s = settings();
      try {
        markEbert(s);
      } catch (e) {
        /* leave Silo's text mark */
      }
      if (!RECEPTION) return;
      try {
        renderReception(s);
      } catch (e) {
        /* leave Silo's own row */
      }
    }, 40);
  }

  function start() {
    if (RECEPTION) hookFetch();
    var watch = function () {
      addStyle();
      new MutationObserver(schedule).observe(document.documentElement, { childList: true, subtree: true });
      window.addEventListener("popstate", schedule);
      window.addEventListener("resize", schedule);
      schedule();
    };
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", watch, { once: true });
    else watch();
  }

  if (onSilo) start();
  else {
    var check = function () {
      if (isSilo()) start();
    };
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", check, { once: true });
    else check();
  }
}
