// BadgARR in Silo's web player (MIT), next to Silo Rating Icons.
//
// - Roger Ebert: Silo Rating Icons has no icon for it, so on Silo's own
//   ratings row this puts a thumb up (3 stars of 4 and more) or down in place
//   of Silo's "Roger Ebert" text mark, or hides the rating, as chosen on
//   BadgARR's Rating Icons page: a solid gold thumb on a black badge with a
//   gold ring (Official) or MDBList's thumbs (Alternative).
// - The Reception look (when chosen): on a title page, a block like MDBList's
//   Reception in place of Silo's row: each source's icon, its score with its
//   scale (74%, 67/100, 3.0/5, 1.5/4) and the votes behind it, Metacritic's
//   icon being its own Must-See badge (Must-Watch for TV) on a title that
//   earns it, and its score in Metacritic's green, yellow or red box
//   (unless turned off). The title's ranks are on a line below: IMDb's Top 250, its
//   place on IMDb's popularity chart and JustWatch's streaming charts with
//   the places it moved, and among MDBList's most voted (BadgARR's
//   rankcharts.go). Each opens the title on its site in a new tab (reviewLink). Its size follows the overall icon
//   size. Silo's row stays in the page, hidden, so Silo Rating Icons keeps
//   working on it; the icons are painted by that script's stylesheet (any
//   element with data-silo-ri), so they follow the choices made on BadgARR.
//   Without Silo Rating Icons the sources show as text marks. On a movie
//   page the poster's top then lines up with the title's, as on MDBList
//   (Silo lines its bottom up with the buttons', so a taller block moved it
//   down).
// - Title page badges (unless turned off): on a title page, right above the
//   ratings, the poster badge images Silo has for the title's values
//   (2160p, DV, Atmos, a studio or network logo...), as set by the BadgARR
//   profile: Silo's own poster badge settings (the profile's, or the
//   server's) and the title's values, read as Silo's own page loads them.
//   Only badges turned on with an image for the value show (Studio and
//   Network also when they are shown on title pages only: off on posters);
//   a combined badge (Resolution + HDR...) stands for its parts, as on
//   posters, and BadgARR's invisible images (that hide a value on posters)
//   are left out. On Silo's chip line, the year (an episode's air date),
//   runtime and a series' season and episode counts become badges with a
//   calendar, a clock, layers and a play button, the age rating its rating board's official mark (from
//   age-rating-kit, for the countries chosen on BadgARR's Rating Icons page),
//   else the image of the profile's Age rating badge when that badge is on,
//   else Silo's own chip stays, and Silo's
//   resolution, HDR and audio chips step aside for the badges that show
//   them. The badges are those of the edition or version picked on the page
//   (pickVersion), at first the one Silo picks.
//   All are as tall as Silo's chips, times the size chosen for the row or
//   for the year, rating and runtime.
//
// Called as badgarrWebPlayer(SETTINGS, onSilo, OPTS): SETTINGS are BadgARR's
// saved rating icons (the userscript's own stored settings win, as they
// include changes made in its panel); onSilo says the page is known to be
// Silo, else it starts only once the page shows itself to be Silo; OPTS holds
// the look ("row" or "reception"), titleBadges (false turns the badges off),
// pageOnly (the badges, studio or network, shown here though off on posters),
// badgeSize and chipSize (the badge row's and the year, rating and runtime
// badges' heights in Silo's chip heights), BadgARR's own icons as data: URIs
// ageMarks (the chosen age rating boards' marks, as agerating.go writes
// them), metaColors (the Metascore in its colour), and, through BadgARR's Silo proxy, ranks (the address of the rank
// charts, when they are shown) and pages (of a title's review pages).
function badgarrWebPlayer(SETTINGS, onSilo, OPTS) {
  "use strict";
  var KEY = "silo-rating-icons:settings";
  var TOP250_KEY = "silo-rating-icons:top250";
  var ITEM_URL = /\/api\/v2\/catalog\/items\/([^/?#]+)(?:[?#]|$)/;
  var SEASONS_URL = /\/api\/v2\/catalog\/series\/([^/?#]+)\/seasons(?:[?#]|$)/;
  var CONFIG_URL = /\/api\/v2\/settings\/overlay-config(?:[?#]|$)/;
  var EFFECTIVE_URL = /\/api\/v2\/settings\/values\/effective(?:[?#]|$)/;
  var BADGES_KEY = "badgarr:poster-badges";
  var SCORE = /^\d+(?:[.,]\d+)?\s*%?$/;
  var RECEPTION = OPTS && OPTS.look === "reception";
  var BADGES = !(OPTS && OPTS.titleBadges === false);
  var SIZE = OPTS && OPTS.badgeSize >= 0.5 && OPTS.badgeSize <= 3 ? OPTS.badgeSize : 1;
  var CHIP_SIZE = OPTS && OPTS.chipSize >= 0.5 && OPTS.chipSize <= 3 ? OPTS.chipSize : SIZE;
  // Badges shown on title pages only (studio, network): turned off on
  // posters, so Silo draws no text for them, but in the row here.
  var PAGE_ONLY = {};
  (OPTS && Array.isArray(OPTS.pageOnly) ? OPTS.pageOnly : []).forEach(function (b) {
    if (b === "studio" || b === "network") PAGE_ONLY[b] = true;
  });
  var LOCAL = (OPTS && OPTS.icons) || {};
  var AGE = ageIndex(OPTS && OPTS.ageMarks);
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
  // Pictures shown from their own sites (player.tsx has them too):
  // Metacritic's award badges and MDBList's icon. One that does not load is
  // not asked for again on this page (picture).
  var MUST = "https://www.metacritic.com/a/neutron/nodev4/images/logos/badge/";
  var MDBLIST_ICON = "https://mdblist.com/static/mdblist.png";
  var JUSTWATCH_ICON = "https://mdblist.com/static/justwatch.png";
  var failed = {};
  var META_COLORS = !!(OPTS && OPTS.metaColors);
  // The rank charts: {popular, streaming, voted} -> {movie, show} -> ID -> [rank, places climbed].
  var RANKS = (RECEPTION && OPTS && typeof OPTS.ranks === "string" && OPTS.ranks) || "";
  var charts = null;
  var chartsAt = 0;
  // Titles' own pages on Rotten Tomatoes, Metacritic and RogerEbert.com, by IMDb ID.
  var PAGES = (RECEPTION && OPTS && typeof OPTS.pages === "string" && OPTS.pages) || "";
  var pages = {};
  var items = new Map();
  // Each season's series: Silo shows a season on its series' page (shownItem).
  var seriesOf = new Map();
  var shown = null;
  // Silo's poster badge settings: the server's (overlay-config's defaults),
  // the profile's own when it has chosen, and the image library's refs. Kept
  // between visits, as Silo may load them before a page opens a title.
  var posterBadges = loadBadges();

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
  // with vote counts) for the Reception look, and the values its poster
  // badges show (overlay_summary, content_rating, studios...) for the
  // badges. GET /api/v2/catalog/series/{id}/seasons tells which seasons a
  // series has. Silo also asks for its poster badge settings: GET
  // /api/v2/settings/overlay-config (the server's, and the image library)
  // and GET /api/v2/settings/values/effective (the profile's own). The hook
  // passes every response through untouched and reads a copy.
  function read(url, method) {
    if (method !== "GET" || typeof url !== "string") return null;
    var m = ITEM_URL.exec(url);
    if (m) return { item: decodeURIComponent(m[1]) };
    m = SEASONS_URL.exec(url);
    if (m) return { seasons: decodeURIComponent(m[1]) };
    if (BADGES && CONFIG_URL.test(url)) return { config: true };
    if (BADGES && EFFECTIVE_URL.test(url)) return { effective: true };
    return null;
  }

  function took(what, body) {
    if (!body || typeof body !== "object") return;
    if (what.item) {
      var kind = String(body.type || body.item_type || body.kind || "").toLowerCase();
      if (kind === "season" && typeof body.series_id === "string" && body.series_id) seriesOf.set(what.item, body.series_id);
      items.set(what.item, {
        kind: kind,
        imdbId: typeof body.imdb_id === "string" ? body.imdb_id : "",
        // What the links to the review sites need (reviewLink).
        tmdbId: String(body.tmdb_id || ""),
        tvdbId: String(body.tvdb_id || ""),
        title: String(body.series_title || body.title || ""),
        ratings: Array.isArray(body.ratings) ? body.ratings : [],
        sources: Array.isArray(body.rating_sources) ? body.rating_sources : [],
        values: badgeValues(body, body.overlay_summary),
        versions: versionList(body),
        // What picks between age rating boards (ageMark).
        countries: Array.isArray(body.countries) ? body.countries.filter(function (c) {
          return typeof c === "string";
        }) : [],
        lang: typeof body.original_language === "string" ? body.original_language : "",
      });
    } else if (what.seasons) {
      (Array.isArray(body.items) ? body.items : []).forEach(function (it) {
        if (it && typeof it.content_id === "string") seriesOf.set(it.content_id, what.seasons);
      });
    } else if (what.config) {
      var doc = badgeDoc(body.defaults);
      var refs = Array.isArray(body.images)
        ? body.images.map(function (i) {
            return i && typeof i.ref === "string" ? i.ref : "";
          }).filter(Boolean)
        : null;
      saveBadges({ server: doc, profile: posterBadges.profile, refs: refs });
    } else if (what.effective && Array.isArray(body.items)) {
      for (var i = 0; i < body.items.length; i++) {
        var it = body.items[i];
        if (!it || it.key !== "ui.card_overlays") continue;
        // "default": the profile has not chosen, so the server's apply.
        var own = it.source && it.source !== "default" ? badgeDoc(it.value) : null;
        saveBadges({ server: posterBadges.server, profile: own, refs: posterBadges.refs });
      }
    }
    schedule();
  }

  function hookFetch() {
    var real = window.fetch;
    if (typeof real !== "function" || real.__badgarrReception) return;
    var hooked = function (input, init) {
      var promise = real.apply(this, arguments);
      try {
        var url = typeof input === "string" ? input : input instanceof URL ? input.href : input && input.url;
        var method = ((init && init.method) || (input && input.method) || "GET").toUpperCase();
        var what = read(url, method);
        if (what) {
          promise
            .then(function (res) {
              return res.ok ? res.clone().json() : null;
            })
            .then(function (body) {
              took(what, body);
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
    if (BADGES) {
      // Silo's chip height times the size chosen (renderChips): --bgr-h for
      // the badge row, --bgr-ch for the year, rating, runtime, seasons and
      // episodes.
      var R = "var(--bgr-h,26px)";
      var H = "var(--bgr-ch,26px)";
      css.push(
        "[data-badgarr-swapped]{display:none!important;}",
        "[data-badgarr-badges]{display:flex;flex-wrap:wrap;align-items:center;gap:8px 10px;margin:0 0 14px;}",
        "[data-badgarr-badges]:empty{display:none;}",
        "[data-badgarr-badges] img{display:block;flex:none;width:auto;max-width:calc(" + R + " * 10);height:" + R + ";object-fit:contain;}",
        "img[data-badgarr-chip]{display:block;flex:none;width:auto;max-width:calc(" + H + " * 10);height:" + H + ";object-fit:contain;}",
        "span[data-badgarr-chip]{display:inline-flex;align-items:center;box-sizing:border-box;flex:none;height:" + H + ";" +
          "gap:calc(" + H + " * .24);padding:0 calc(" + H + " * .34);border-radius:calc(" + H + " * .2);background:#161b1a;" +
          "border:1.5px solid rgba(220,230,226,.42);color:#fff;font-size:calc(" + H + " * .54);font-weight:800;line-height:1;" +
          "letter-spacing:.01em;text-transform:uppercase;white-space:nowrap;}",
        "span[data-badgarr-chip] svg{flex:none;width:calc(" + H + " * .56);height:calc(" + H + " * .56);fill:none;stroke:#8fd3b5;" +
          "stroke-width:2.2;stroke-linecap:round;stroke-linejoin:round;}",
        // Two people need a little more room than a clock.
        'span[data-badgarr-chip="advice"] svg{width:calc(' + H + " * .64);height:calc(" + H + " * .64);}"
      );
    }
    if (OPTS && OPTS.bigPoster) {
      // Trakt's size where the poster is beside the text; not Silo's square
      // covers (audiobooks) nor its compact pages.
      css.push(
        '@media (min-width:1024px){.item-detail-hero:not([data-variant="compact"]) .detail-hero-primary-content>.media-card-image:has(>.aspect-\\[2\\/3\\]){' +
          "flex:none;width:clamp(220px,22.6vw,320px);}}"
      );
    }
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
        "[data-badgarr-reception] .bgr-list{display:flex;flex-wrap:wrap;gap:10px var(--bgr-gap,26px);align-items:flex-start;}",
        "[data-badgarr-reception] .bgr-r{display:flex;flex-direction:column;gap:3px;}",
        "[data-badgarr-reception] a{color:inherit;text-decoration:none;cursor:pointer;}",
        "[data-badgarr-reception] a:hover .bgr-score,[data-badgarr-reception] a:hover b{text-decoration:underline;text-underline-offset:3px;" +
          "text-decoration-thickness:1px;}",
        "[data-badgarr-reception] a:focus-visible{outline:2px solid currentColor;outline-offset:4px;border-radius:4px;}",
        // As tall as the row's tallest mark (build), so the scores share one
        // line and the vote counts another.
        "[data-badgarr-reception] .bgr-top{display:flex;align-items:center;gap:7px;min-height:calc(var(--silo-ri-scale,1.5) * var(--bgr-top,14px));" +
          "white-space:nowrap;}",
        "[data-badgarr-reception] i[data-silo-ri],[data-badgarr-reception] i[data-badgarr-icon]{--silo-ri-px:14px;font-style:normal;}",
        "[data-badgarr-reception] .bgr-score{font-size:calc(var(--silo-ri-scale,1.5) * 14px);font-weight:700;line-height:1;letter-spacing:-.01em;}",
        // Metacritic's own colours for a Metascore.
        "[data-badgarr-reception] .bgr-meta{display:inline-block;box-sizing:border-box;min-width:1.5em;padding:.2em .26em;border-radius:.2em;" +
          "background:#00ce7a;color:#262626;text-align:center;}",
        "[data-badgarr-reception] .bgr-meta-mixed{background:#ffbd3f;}",
        "[data-badgarr-reception] .bgr-meta-low{background:#ff6874;}",
        "[data-badgarr-reception] .bgr-score small{margin-left:2px;font-size:calc(var(--silo-ri-scale,1.5) * 7.5px);font-weight:500;" +
          "opacity:.65;letter-spacing:0;}",
        "[data-badgarr-reception] .bgr-votes{font-size:12px;opacity:.6;}",
        "[data-badgarr-reception] .bgr-mark{display:inline-block;padding:3px 6px;border-radius:6px;font-size:12px;font-weight:700;" +
          "background:rgba(255,255,255,.12);}",
        "[data-badgarr-reception] .bgr-awards{display:flex;flex-wrap:wrap;align-items:center;gap:8px 26px;margin-top:14px;}",
        // A rank is as big as a score: its icon as IMDb's above, its number as the scores.
        "[data-badgarr-reception] .bgr-award{display:flex;align-items:center;gap:7px;font-size:calc(var(--silo-ri-scale,1.5) * 12px);" +
          "line-height:1;white-space:nowrap;}",
        "[data-badgarr-reception] .bgr-award b{font-weight:700;font-size:calc(var(--silo-ri-scale,1.5) * 14px);letter-spacing:-.01em;}",
        "[data-badgarr-reception] .bgr-award .bgr-up{color:#4ade80;font-weight:700;opacity:1;}",
        "[data-badgarr-reception] .bgr-award .bgr-down{color:#f87171;font-weight:700;opacity:1;}",
        "[data-badgarr-reception] img{display:block;flex:none;width:auto;}",
        // Taller than the icons, as its words are small (markHeight).
        "[data-badgarr-reception] .bgr-must{height:calc(var(--silo-ri-scale,1.5) * var(--silo-ri-k,1) * 24px);}",
        // MDBList's icon has an empty border of its own, a sixth on each side.
        "[data-badgarr-reception] .bgr-mdb{height:calc(var(--silo-ri-scale,1.5) * var(--bgr-rank,14px));transform:scale(1.5);}",
        "[data-badgarr-reception] .bgr-jw{height:calc(var(--silo-ri-scale,1.5) * var(--bgr-rank,14px));}",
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

  // ----------------------------------------------------------------- Badges --
  // Silo's poster badges in the order of its settings page: the file's
  // format, then the title's age rating, language, studio or network and
  // status. A combined badge (with an image for this title) stands for its
  // parts, as it does on posters.
  var BADGE_ORDER = ["resolution_hdr_audio", "resolution_hdr", "resolution", "hdr", "audio", "audio_channels", "video_codec",
    "container", "aspect_ratio", "release_type", "edition", "content_rating", "original_language", "studio", "network", "show_status"];
  // The age rating is on Silo's chip line (renderChips), so the row leaves
  // it out.
  var ROW_SKIP = { content_rating: true };
  var PARTS = { resolution_hdr_audio: ["resolution_hdr", "resolution", "hdr", "audio"], resolution_hdr: ["resolution", "hdr"] };
  var BADGE_NAMES = {
    resolution_hdr_audio: "Resolution + HDR + Audio", resolution_hdr: "Resolution + HDR", resolution: "Resolution",
    hdr: "HDR", audio: "Audio", audio_channels: "Audio channels", video_codec: "Video codec", container: "Container",
    aspect_ratio: "Aspect ratio", release_type: "Release", edition: "Edition", content_rating: "Age rating",
    original_language: "Language", studio: "Studio", network: "Network", show_status: "Status",
  };
  var REF = /^[A-Za-z0-9_.-]{1,128}$/;

  function loadBadges() {
    try {
      var b = JSON.parse(localStorage.getItem(BADGES_KEY) || "null");
      if (b && typeof b === "object") {
        return { server: b.server || null, profile: b.profile || null, refs: Array.isArray(b.refs) ? b.refs : null };
      }
    } catch (e) {
      /* none kept */
    }
    return { server: null, profile: null, refs: null };
  }

  function saveBadges(next) {
    posterBadges = next;
    try {
      localStorage.setItem(BADGES_KEY, JSON.stringify(next));
    } catch (e) {
      /* storage blocked or full: kept for this page */
    }
  }

  // badgeDoc keeps what the badges need of a poster badge document (stored
  // as JSON text or as an object): each badge's switch and value images.
  function badgeDoc(v) {
    if (typeof v === "string") {
      try {
        v = JSON.parse(v);
      } catch (e) {
        return null;
      }
    }
    if (!v || typeof v !== "object" || !v.items || typeof v.items !== "object") return null;
    var out = {};
    BADGE_ORDER.forEach(function (id) {
      var it = v.items[id];
      if (it && typeof it === "object" && it.valueImages && typeof it.valueImages === "object") {
        out[id] = { enabled: it.enabled === true, valueImages: it.valueImages };
      }
    });
    return { items: out };
  }

  function text(v) {
    return typeof v === "string" ? v.trim() : typeof v === "number" && Number.isFinite(v) ? String(v) : "";
  }

  function firstText(list) {
    if (!Array.isArray(list)) return "";
    for (var i = 0; i < list.length; i++) {
      var t = text(list[i]);
      if (t) return t;
    }
    return "";
  }

  // The status key Silo's show status badge matches (its showStatusKey).
  function showStatusKey(v) {
    switch (v.toLowerCase()) {
      case "":
        return "";
      case "returning":
      case "returning series":
      case "continuing":
      case "in_production":
      case "in production":
        return "Returning";
      case "ended":
        return "Ended";
      case "cancelled":
      case "canceled":
        return "Cancelled";
      case "upcoming":
      case "planned":
        return "Upcoming";
      default:
        return v;
    }
  }

  // The value key each badge matches, as Silo's own badges build it
  // (card-overlays.md, "Value keys"). o is the file's overlay summary.
  function badgeValues(body, o) {
    if (!o || typeof o !== "object") o = {};
    var res = text(o.resolution), hdr = text(o.hdr), audio = text(o.audio);
    var langs = Array.isArray(body.original_languages) && body.original_languages.length === 1 ? body.original_languages : null;
    return {
      resolution_hdr_audio: [res, hdr, audio].filter(Boolean).join(" "),
      resolution_hdr: res ? [res, hdr].filter(Boolean).join(" ") : "",
      resolution: res, hdr: hdr, audio: audio,
      audio_channels: text(o.audio_channels), video_codec: text(o.video_codec), container: text(o.container),
      aspect_ratio: text(o.aspect_ratio), release_type: text(o.release_type), edition: text(o.edition),
      content_rating: text(body.content_rating),
      original_language: text(body.original_language) || firstText(langs),
      studio: firstText(body.studios) || text(body.studio),
      network: firstText(body.networks) || text(body.network),
      show_status: showStatusKey(text(body.show_status)),
    };
  }

  // -------------------------------------------------------------- Versions --
  // Silo's overlay summary is its best file's. A title with several files
  // (editions, or versions of one) lists them all in "versions"; the badges
  // of the one picked on the page are worked out here the way Silo's
  // internal/overlays/summary.go does it for the best one.
  function tracksOf(v) {
    return Array.isArray(v) ? v.filter(function (t) {
      return t && typeof t === "object";
    }) : [];
  }

  function hdrOf(v) {
    var dv = false, type = "";
    tracksOf(v.video_tracks).forEach(function (t) {
      var range = text(t.video_range_type), transfer = text(t.color_transfer).toLowerCase();
      if (text(t.dolby_vision) || t.dv_profile > 0 || /^DOVI/.test(range)) dv = true;
      if (type) return;
      if (t.hdr10_plus === true || range.indexOf("HDR10Plus") >= 0) type = "HDR10+";
      else if (/^HDR10$|WithHDR10$/.test(range)) type = "HDR10";
      else if (/^HLG$|WithHLG$/.test(range)) type = "HLG";
      else if (transfer.indexOf("smpte2084") >= 0) type = "HDR10";
      else if (transfer.indexOf("arib-std-b67") >= 0) type = "HLG";
    });
    if (dv) return type ? "DV " + type : "DV";
    return type || (v.hdr === true ? "HDR" : "");
  }

  // The audio format the first of these texts names.
  function audioName() {
    for (var i = 0; i < arguments.length; i++) {
      var t = text(arguments[i]).toLowerCase();
      if (/atmos/.test(t)) return "Atmos";
      if (/truehd/.test(t)) return "TrueHD";
      if (/dts-hd|dts:x|dtsx/.test(t)) return "DTS-HD";
      if (/dts/.test(t)) return "DTS";
      if (/eac3|e-ac-3|dd\+/.test(t)) return "EAC3";
      if (/ac3|ac-3/.test(t)) return "AC3";
      if (/aac/.test(t)) return "AAC";
      if (/flac/.test(t)) return "FLAC";
    }
    return "";
  }

  // A track's format; its title only refines a codec it can belong to.
  function trackAudio(t) {
    if (/atmos/i.test(text(t.profile))) return "Atmos";
    var codec = audioName(t.codec), title = audioName(t.title, t.embedded_title);
    if (!codec) return title;
    if (codec === "DTS" && title === "DTS-HD") return title;
    return (codec === "EAC3" || codec === "TrueHD") && title === "Atmos" ? title : codec;
  }

  function audioOf(v) {
    var tracks = tracksOf(v.audio_tracks);
    var first = function (list) {
      return list.map(trackAudio).filter(Boolean)[0] || "";
    };
    var chosen = tracks.filter(function (t) {
      return t.default === true;
    });
    return first(chosen) || (chosen.length && audioName(v.codec_audio)) || first(tracks) || audioName(v.codec_audio);
  }

  function channelsOf(v) {
    var tracks = tracksOf(v.audio_tracks).filter(function (t) {
      return t.channels > 0;
    });
    var chosen = tracks.filter(function (t) {
      return t.default === true;
    })[0];
    var n = chosen ? chosen.channels : tracks.reduce(function (most, t) {
      return Math.max(most, t.channels);
    }, 0);
    return n > 0 ? { 1: "Mono", 2: "Stereo", 6: "5.1", 7: "6.1", 8: "7.1" }[n] || n + "ch" : "";
  }

  var CODECS = {
    hevc: "H.265", h265: "H.265", "h.265": "H.265", x265: "H.265", h264: "H.264", "h.264": "H.264", avc: "H.264", x264: "H.264",
    mpeg4: "MPEG-4", xvid: "MPEG-4", mpeg2video: "MPEG-2", vc1: "VC-1",
  };
  function codecOf(v) {
    var c = tracksOf(v.video_tracks).map(function (t) {
      return text(t.codec);
    }).filter(Boolean)[0] || text(v.codec_video);
    return CODECS[c.toLowerCase()] || c.toUpperCase();
  }

  var RATIOS = [[4 / 3, "4:3"], [16 / 9, "16:9"], [1.6, "16:10"], [1.85, "1.85:1"], [2, "2:1"], [2.2, "2.20:1"], [2.35, "2.35:1"],
    [2.39, "2.39:1"], [2.4, "2.39:1"], [2.76, "2.76:1"]];
  function ratioOf(v) {
    var tracks = tracksOf(v.video_tracks);
    for (var i = 0; i < tracks.length; i++) {
      var m = /^([\d.]+):([\d.]+)$/.exec(text(tracks[i].aspect_ratio));
      var r = m && m[2] > 0 ? m[1] / m[2] : 0;
      if (!(r > 0)) r = tracks[i].width > 0 && tracks[i].height > 0 ? tracks[i].width / tracks[i].height : 0;
      if (!(r > 0)) continue;
      for (var k = 0; k < RATIOS.length; k++) if (Math.abs(r - RATIOS[k][0]) <= 0.02) return RATIOS[k][1];
      return r.toFixed(2) + ":1";
    }
    return "";
  }

  // Where the file came from, by its name, which Silo gives only to those
  // who may see file paths.
  var SOURCES = { bluray: "BluRay", bdrip: "BluRay", brrip: "BluRay", "web-dl": "WEB-DL", webrip: "WEBRip", hdtv: "HDTV", dvdrip: "DVD", remux: "REMUX" };
  function releaseOf(v) {
    var name = (text(v.file_name) || text(v.file_path)).split(/[\\/]/).pop().replace(/\.[^.]*$/, "");
    var m = /\b(?:BluRay|BDRip|WEB-DL|WEBRip|HDTV|DVDRip|BRRip|REMUX)\b/i.exec(name);
    return m ? SOURCES[m[0].toLowerCase()] : "";
  }

  // An edition's name from its key ("director_cut", "imax"), as Silo's badge
  // writes it.
  var EDITIONS = {
    director_cut: "Director's Cut", editor_cut: "Editor's Cut", collectors_edition: "Collector's Edition", black_and_white: "Black and White",
    extended_director_cut: "Extended Directors Cut", extended_director_cut_fan_edit: "Extended Directors Cut Fan Edit",
  };
  function words(key) {
    return key.split(/[\s_-]+/).filter(Boolean).map(function (w) {
      return w.toLowerCase() === "imax" ? "IMAX" : w.charAt(0).toUpperCase() + w.slice(1);
    }).join(" ");
  }

  // The label of Silo's audio chip: the best format among the file's tracks.
  function chipAudio(codec, track) {
    var c = text(codec).toLowerCase();
    var about = track ? [track.profile, track.title, track.embedded_title].map(text).join(" ") : "";
    var hd = /truehd/.test(c), dd = /eac3|e-ac-3/.test(c);
    if (/atmos/.test(c) || (/atmos/i.test(about) && (hd || dd))) return hd ? "TrueHD Atmos" : dd ? "DD+ Atmos" : "Atmos";
    var name = audioName(c);
    return name && name !== "AC3" ? name : c.toUpperCase();
  }
  var AUDIO_RANK = { Atmos: 6, "TrueHD Atmos": 5.5, TrueHD: 5, "DTS-HD": 4, DTS: 3, FLAC: 2, "DD+ Atmos": 1.5, EAC3: 1, AAC: 0 };
  function bestAudio(v) {
    var best = "", top = -1;
    var tracks = tracksOf(v.audio_tracks);
    [fileAudio(v)].concat(tracks.map(function (t) {
      return chipAudio(t.codec, t);
    })).forEach(function (label) {
      if (AUDIO_RANK[label] > top) {
        top = AUDIO_RANK[label];
        best = label;
      }
    });
    return best;
  }
  // The file's own codec is its first track's.
  function fileAudio(v) {
    var t = tracksOf(v.audio_tracks)[0];
    return chipAudio(v.codec_audio, t && text(t.codec).toLowerCase() === text(v.codec_audio).toLowerCase() ? t : null);
  }

  // versionList: a title's files when it has several, in Silo's order, each
  // with its badges' values and what the page shows while it is picked:
  // Silo's chips, the edition's name and the version button's words.
  function versionList(body) {
    var list = tracksOf(body.versions);
    if (list.length < 2) return [];
    var own = badgeValues(body, body.overlay_summary), found = false;
    return list.map(function (v) {
      var res = text(v.resolution).toLowerCase(), key = text(v.edition_key).toLowerCase();
      var values = badgeValues(body, {
        resolution: res === "4k" || res === "uhd" ? "2160p" : res, hdr: hdrOf(v), audio: audioOf(v), audio_channels: channelsOf(v),
        video_codec: codecOf(v), container: text(v.container).toUpperCase(), aspect_ratio: ratioOf(v), release_type: releaseOf(v),
        edition: EDITIONS[key] || words(key),
      });
      // Silo's own values for its best file, whose name may not be given.
      if (!found && !text(v.file_name) && !text(v.file_path)) {
        found = Object.keys(own).every(function (k) {
          return k === "release_type" || own[k] === values[k];
        });
        if (found) values = own;
      }
      return {
        res: res, hdr: hdrOf(v), audio: bestAudio(v), edition: text(v.edition_raw) || words(key),
        summary: [text(v.resolution), text(v.codec_video).toUpperCase(), hdrOf(v), text(v.codec_audio) && fileAudio(v)].filter(Boolean).join(" \u00b7 "),
        values: values,
      };
    });
  }

  // pickVersion is the file of these the page has picked, by Silo's chips
  // ({res, hdr, audio}) and the words on its edition and version buttons;
  // null when none has the chips' resolution. Files alike in all of it: the
  // first, which is the one Silo prefers.
  function pickVersion(versions, chips, labels) {
    var says = function (t) {
      return !!t && labels.some(function (l) {
        return l === t || l.slice(-t.length - 3) === " \u00b7 " + t;
      });
    };
    var named = versions.some(function (v) {
      return says(v.edition);
    });
    var best = null, top = -1;
    versions.forEach(function (v) {
      if (resKey(v.res) !== resKey(chips.res)) return;
      var score = (v.hdr === chips.hdr ? 2 : 0) + (v.audio.toLowerCase() === chips.audio.toLowerCase() ? 2 : 0)
        + (says(v.summary) ? 2 : 0) + ((v.edition ? says(v.edition) : !named) ? 1 : 0);
      if (score > top) {
        top = score;
        best = v;
      }
    });
    return best;
  }

  // qualityChips are Silo's resolution, HDR and audio chips on its chip line.
  function qualityChips(facts) {
    return Array.prototype.map.call(facts.querySelectorAll('span[class*="border-primary"]:not(.metadata-badge)'), function (q) {
      var t = q.textContent.trim();
      return { node: q, text: t, kind: RES_CHIP.test(t) ? "res" : HDR_CHIP.test(t) ? "hdr" : "audio" };
    });
  }

  // pageValues: the badge values of the file picked on the title page, or
  // the title's own when it has one file or the page does not say.
  function pageValues(data) {
    if (!data || !data.versions || !data.versions.length) return data && data.values;
    var facts = document.querySelector(".detail-hero-facts");
    var chips = { res: "", hdr: "", audio: "" };
    var list = facts ? qualityChips(facts) : [];
    list.forEach(function (c) {
      chips[c.kind] = chips[c.kind] || c.text;
    });
    if (!list.length) return data.values;
    var labels = Array.prototype.map.call(document.querySelectorAll("button > span.truncate"), function (n) {
      return n.textContent.trim();
    });
    var v = pickVersion(data.versions, chips, labels);
    return v ? v.values : data.values;
  }

  function imageFor(entry, key) {
    var vi = entry.valueImages;
    if (!key) return "";
    var ref = Object.prototype.hasOwnProperty.call(vi, key) ? vi[key] : null;
    if (typeof ref !== "string") {
      var low = key.toLowerCase();
      for (var k in vi) {
        if (Object.prototype.hasOwnProperty.call(vi, k) && k.toLowerCase() === low) {
          ref = vi[k];
          break;
        }
      }
    }
    return typeof ref === "string" && REF.test(ref) ? ref : "";
  }

  // badgeList: the badges turned on (or shown on title pages only) that
  // have an image for this title's value, each image once. The invisible
  // images that hide a value on posters (blankRefs) are left out.
  function badgeList(values, doc, refs) {
    var known = refs ? new Set(refs) : null;
    var skip = {}, seen = {}, out = [];
    BADGE_ORDER.forEach(function (id) {
      var entry = doc.items[id];
      if (ROW_SKIP[id] || skip[id] || !entry || !(entry.enabled || PAGE_ONLY[id])) return;
      var key = values[id];
      var ref = imageFor(entry, key);
      if (!ref || blankRefs[ref] || (known && !known.has(ref))) return;
      (PARTS[id] || []).forEach(function (p) {
        skip[p] = true;
      });
      if (seen[ref]) return;
      seen[ref] = true;
      out.push({ id: id, key: key, ref: ref });
    });
    return out;
  }

  // renderBadges puts the row right above the ratings (Silo's row, or the
  // Reception block that stands for it), or at the end of the title's facts
  // when it has no ratings.
  function renderBadges() {
    var it = shownItem();
    var id = it.id, data = it.data;
    var doc = posterBadges.profile || posterBadges.server;
    var values = pageValues(data);
    var list = values && doc ? badgeList(values, doc, posterBadges.refs) : [];
    var row = list.length ? scoreRow() : null;
    var facts = list.length && !row ? document.querySelector(".detail-hero-facts") : null;
    var sig = JSON.stringify([id, list]);
    var old = document.querySelectorAll("[data-badgarr-badges]");
    var keep = null;
    for (var i = 0; i < old.length; i++) {
      var o = old[i];
      // Right above the ratings row, or last in the facts when there is none.
      var next = o.nextElementSibling;
      var placed = row ? !!next && next.isSameNode(row) : !!facts && !next && !!o.parentElement && o.parentElement.isSameNode(facts);
      if (!keep && placed && o.getAttribute("data-sig") === sig) keep = o;
      else o.remove();
    }
    if (keep || (!row && !facts)) return renderChips(data, doc, values);
    var block = el("div");
    block.setAttribute("data-badgarr-badges", "");
    block.setAttribute("data-sig", sig);
    block.setAttribute("role", "list");
    block.setAttribute("aria-label", "Badges");
    list.forEach(function (b) {
      var img = el("img");
      img.setAttribute("role", "listitem");
      img.setAttribute("data-id", b.id);
      img.alt = b.key;
      img.title = (BADGE_NAMES[b.id] || b.id) + ": " + b.key;
      img.decoding = "async";
      // An image deleted from Silo's library leaves the rest.
      img.addEventListener("error", function () {
        img.remove();
      }, { once: true });
      // BadgARR's invisible image (2 by 120 pixels) hides a value on
      // posters; here it would only leave a gap.
      img.addEventListener("load", function () {
        if (img.naturalWidth > 0 && img.naturalWidth <= 4 && img.naturalHeight >= img.naturalWidth * 20) {
          blankRefs[b.ref] = true;
          img.remove();
          schedule();
        }
      }, { once: true });
      img.src = "/api/v2/overlay-images/" + encodeURIComponent(b.ref);
      block.appendChild(img);
    });
    if (row) row.parentNode.insertBefore(block, row);
    else facts.appendChild(block);
    renderChips(data, doc, values);
  }

  // ------------------------------------------------------------------ Chips --
  // Silo's chip line (MetadataBadges, then QualityBadges): the year, age
  // rating, suggested age and runtime chips (span.metadata-badge) become badges, each put
  // just before Silo's chip, which is hidden; the resolution, HDR and audio
  // chips (QualityBadges') are hidden while the badge row shows them.
  var CHIP_ICONS = {
    year: ["rect", { x: "3.5", y: "5", width: "17", height: "15.5", rx: "2.5" }, "path", { d: "M3.5 10h17M8 3v4M16 3v4" }],
    runtime: ["circle", { cx: "12", cy: "12", r: "8.5" }, "path", { d: "M12 7.5V12l3 2" }],
    seasons: ["path", { d: "M12 3.5 3.5 8 12 12.5 20.5 8z" }, "path", { d: "M3.5 12 12 16.5 20.5 12" }, "path", { d: "M3.5 16 12 20.5 20.5 16" }],
    episodes: ["rect", { x: "3", y: "5", width: "18", height: "14", rx: "2.5" }, "path", { d: "M10 9.2v5.6l4.6-2.8z" }],
    // A grown-up and a child: the age a service such as Common Sense suggests.
    advice: ["circle", { cx: "8.5", cy: "6.8", r: "3.3" }, "path", { d: "M2.6 20.5v-2.2a5.9 5.9 0 0 1 9.4-4.7" }, "circle", { cx: "17", cy: "12.2", r: "2.4" }, "path", { d: "M12.8 20.5v-.6a4.2 4.2 0 0 1 8.4 0v.6" }],
  };
  // An episode's air date has the year's calendar.
  CHIP_ICONS.date = CHIP_ICONS.year;
  var CHIP_NAMES = { year: "Year", date: "Air date", rating: "Age rating", runtime: "Runtime", seasons: "Seasons", episodes: "Episodes" };
  var YEAR_CHIP = /^\d{4}(?:\s*[\u2013\u2014-]\s*(?:\d{4})?)?$/;
  // An episode page's air date, as Silo writes it in the browser's language:
  // "Mar 26, 2021", "26 Mar 2021", "26. März 2021", "2021-03-26", "26/03/2021".
  var DATE_CHIP = /^(?:\p{L}{3,12}\.?\s+\d{1,2},?\s+\d{4}|\d{1,2}\.?\s+\p{L}{3,12}\.?,?\s+\d{4}|\d{4}-\d{1,2}-\d{1,2}|\d{1,2}[./-]\d{1,2}[./-]\d{2,4})$/u;
  var RUNTIME_CHIP = /^\d+\s*(?:h|hr|hrs|min|m)\b/i;
  // A series' season and episode counts (Silo's "1 Season", "12 Episodes").
  var SEASONS_CHIP = /^\d[\d,.\s]*seasons?$/i;
  var EPISODES_CHIP = /^\d[\d,.\s]*episodes?$/i;
  var RES_CHIP = /^(?:\d{3,4}\s*[pi]|[248]k|sd|hd|fhd|uhd)$/i;
  var HDR_CHIP = /hdr|dolby\s*vision|^dv\b|hlg|sdr/i;
  var chipH = 0;
  var failedRefs = {};
  // Images found to be BadgARR's invisible one (renderBadges).
  var blankRefs = {};

  // Age rating marks: Silo's chip text ("PG-13", "FSK 16", "Livre") the way
  // age-rating-kit matches it: no accents, no case, spaces for _ and /.
  function ageKey(t) {
    var s = String(t == null ? "" : t);
    if (s.normalize) s = s.normalize("NFD").replace(/[\u0300-\u036f]/g, "");
    return s.trim().toLowerCase().replace(/[_/]+/g, " ").replace(/\s+/g, " ");
  }

  // ageIndex reads the chosen boards' marks (agerating.go): each rating's
  // names lead to its marks, one per board, in the boards' order.
  function ageIndex(a) {
    if (!a || !Array.isArray(a.marks) || !Array.isArray(a.boards)) return null;
    var has = Object.prototype.hasOwnProperty;
    var boards = {}, order = {}, prefixes = [];
    a.boards.forEach(function (b, i) {
      if (!b || typeof b.id !== "string" || has.call(boards, b.id)) return;
      boards[b.id] = {
        credit: typeof b.credit === "string" ? b.credit : "",
        languages: (Array.isArray(b.languages) ? b.languages : []).map(ageKey),
      };
      order[b.id] = i;
      (Array.isArray(b.prefixes) ? b.prefixes : []).forEach(function (p) {
        p = ageKey(p);
        if (p) prefixes.push({ p: p, board: b.id });
      });
    });
    // "Rated R" names no board.
    prefixes.push({ p: "rated", board: "" });
    // The longest first, so "us tv" goes before "us".
    prefixes.sort(function (x, y) {
      return y.p.length - x.p.length;
    });
    // byKey: names for a mark everywhere; homeByKey: names for it only on
    // its board's own titles ("19" for R-18 on Filipino ones).
    var byKey = {}, homeByKey = {};
    function add(map, m, names) {
      (Array.isArray(names) ? names : []).forEach(function (al) {
        var k = ageKey(al);
        if (!k) return;
        var list = has.call(map, k) ? map[k] : (map[k] = []);
        // One mark per board and name: the board's first (a film mark
        // before a TV one with the same name).
        if (!list.some(function (x) { return x.board === m.board; })) list.push(m);
      });
    }
    // A mark is a file BadgARR serves (on the Silo proxy, or BadgARR's own
    // address for the add-on), loaded only when a title shows it.
    var MARK_SRC = /^(https?:\/\/[^\s"'<>?#]+)?\/(__badgarr\/)?age-marks\/[a-z0-9-]+\/[a-z0-9.+-]+\.(svg|png)\?v=[0-9a-f]+$/;
    a.marks.forEach(function (m) {
      if (!m || !has.call(boards, m.board) || typeof m.src !== "string" || !MARK_SRC.test(m.src)) return;
      var home = Array.isArray(m.home) ? m.home : [];
      // A name for the mark only on its board's titles ("19") is no name for it elsewhere,
      // also when it is the mark's label or code.
      var homeKeys = home.map(ageKey);
      add(byKey, m, [m.label].concat(Array.isArray(m.aliases) ? m.aliases : []).filter(function (n) {
        return homeKeys.indexOf(ageKey(n)) < 0;
      }));
      add(homeByKey, m, home);
      // "@adult" names each board's adult rating, for a rating read as it (nearest).
      if (m.adult === true) add(byKey, m, ["@adult"]);
    });
    [byKey, homeByKey].forEach(function (map) {
      Object.keys(map).forEach(function (k) {
        map[k].sort(function (x, y) {
          return order[x.board] - order[y.board];
        });
      });
    });
    // nearest: a rating no board has for a title (19) is read as another
    // ("@adult": the adult rating of the title's country, by the usual order).
    var nearest = {};
    if (a.nearest && typeof a.nearest === "object") {
      Object.keys(a.nearest).forEach(function (from) {
        if (typeof a.nearest[from] === "string") nearest[ageKey(from)] = ageKey(a.nearest[from]);
      });
    }
    return { byKey: byKey, homeByKey: homeByKey, prefixes: prefixes, boards: boards, nearest: nearest };
  }

  // ageHome tells if a title is a board's own: made in its country, or in
  // one of the languages of its country's titles.
  function ageHome(board, title) {
    if (!title) return false;
    var countries = Array.isArray(title.countries) ? title.countries : [];
    for (var c = 0; c < countries.length; c++) {
      var cc = ageKey(countries[c]);
      if ((cc === "uk" ? "gb" : cc) === board) return true;
    }
    var lang = ageKey(title.lang);
    return !!lang && AGE.boards[board].languages.indexOf(lang) >= 0;
  }

  // ageMark is the mark for a rating's text, also after a board's or a
  // country's name before it ("FSK 16", "BR-14", "Rated R"); null if none.
  // A name that means a rating only on a board's own titles goes to that
  // board on them ("19" on a Filipino film is MTRCB R-18). A rating several
  // boards share (16, PG) goes to the title's production country, then the
  // language of its country's titles, then the order the boards were chosen
  // in.
  function ageMark(text, title) {
    if (!AGE) return null;
    var has = Object.prototype.hasOwnProperty;
    var k = ageKey(text);
    var marks = (has.call(AGE.homeByKey, k) ? AGE.homeByKey[k] : []).filter(function (m) {
      return ageHome(m.board, title);
    });
    if (!marks.length) marks = has.call(AGE.byKey, k) ? AGE.byKey[k] : [];
    if (!marks.length) {
      for (var i = 0; i < AGE.prefixes.length && !marks.length; i++) {
        var p = AGE.prefixes[i].p;
        if (k.length <= p.length || k.indexOf(p) !== 0) continue;
        var rest = k.slice(p.length);
        // A separator after the name, or a number right after it ("FSK16").
        if (!/^[\s:-]/.test(rest) && !(/^\d/.test(rest) && /[a-z]$/.test(p))) continue;
        rest = rest.replace(/^[\s:-]+/, "");
        var board = AGE.prefixes[i].board;
        marks = (has.call(AGE.byKey, rest) ? AGE.byKey[rest] : []).filter(function (m) {
          return !board || m.board === board;
        });
      }
    }
    if (!marks.length) {
      // No board has this rating for the title: its nearest common one, once.
      var near = has.call(AGE.nearest, k) ? AGE.nearest[k] : "";
      return near && near !== k && !has.call(AGE.nearest, near) ? ageMark(near, title) : null;
    }
    if (marks.length < 2) return marks[0];
    var countries = title && Array.isArray(title.countries) ? title.countries : [];
    for (var c = 0; c < countries.length; c++) {
      var cc = ageKey(countries[c]);
      if (cc === "uk") cc = "gb";
      for (var j = 0; j < marks.length; j++) if (marks[j].board === cc) return marks[j];
    }
    var lang = title ? ageKey(title.lang) : "";
    if (lang) {
      for (var l = 0; l < marks.length; l++) {
        if (AGE.boards[marks[l].board].languages.indexOf(lang) >= 0) return marks[l];
      }
    }
    return marks[0];
  }

  // adviceAge is the age on Silo's chip for the one a service suggests
  // ("Common Sense 11+", "MDBList 11+", "11+"), "" for any other chip. It is
  // written so in every language of Silo's, and is the only chip with a hover
  // text, which tells it from an age rating such as Korea's 19+.
  function adviceAge(text, hover) {
    var m = hover ? /(?:^|\s)(\d{1,2}\+)$/.exec(text) : null;
    return m ? m[1] : "";
  }

  function chipIcon(kind) {
    var NS = "http://www.w3.org/2000/svg";
    var svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    var parts = CHIP_ICONS[kind];
    for (var i = 0; i < parts.length; i += 2) {
      var n = document.createElementNS(NS, parts[i]);
      var attrs = parts[i + 1];
      for (var k in attrs) n.setAttribute(k, attrs[k]);
      svg.appendChild(n);
    }
    return svg;
  }

  // chipBadge is the badge put before Silo's chip: the age rating's mark or
  // the profile's image for it, or the year, runtime, seasons or episodes
  // with its icon.
  function chipBadge(kind, text, ref, mark) {
    var n;
    if (mark) {
      n = el("img");
      n.alt = text;
      n.decoding = "async";
      n.setAttribute("data-badgarr-mark", "");
      // Only the mark itself (the MPA's box, without the ® beside it).
      if (mark.ratio >= 0.3 && mark.ratio <= 6) {
        n.style.width = "calc(var(--bgr-ch,26px) * " + mark.ratio + ")";
        n.style.objectFit = "cover";
        n.style.objectPosition = "left center";
      }
      // A black line mark on a clear background, on a white backing.
      if (mark.plate === true) {
        n.style.background = "#fff";
        n.style.borderRadius = "50%";
      }
      n.addEventListener("error", function () {
        mark.failed = true;
        schedule();
      }, { once: true });
      n.src = mark.src;
    } else if (ref) {
      n = el("img");
      n.alt = text;
      n.decoding = "async";
      // An image gone from Silo's library: Silo's chip instead.
      n.addEventListener("error", function () {
        failedRefs[ref] = true;
        schedule();
      }, { once: true });
      n.src = "/api/v2/overlay-images/" + encodeURIComponent(ref);
    } else {
      n = el("span");
      if (CHIP_ICONS[kind]) n.appendChild(chipIcon(kind));
      n.appendChild(document.createTextNode(text));
    }
    n.setAttribute("data-badgarr-chip", kind);
    var credit = mark && AGE.boards[mark.board].credit;
    n.title = CHIP_NAMES[kind] + ": " + (mark ? mark.title + (credit ? " (" + credit + ")" : "") : text);
    return n;
  }

  function resKey(t) {
    t = t.toLowerCase().replace(/\s+/g, "");
    return { "4k": "2160p", uhd: "2160p", "8k": "4320p", fhd: "1080p", hd: "720p" }[t] || t;
  }

  // values are those of the badge row (pageValues).
  function renderChips(data, doc, values) {
    // Put back what the last pass hid, then hide again: both before the page
    // is painted, so nothing flickers.
    var swapped = document.querySelectorAll("[data-badgarr-swapped]");
    for (var i = 0; i < swapped.length; i++) swapped[i].removeAttribute("data-badgarr-swapped");
    var facts = document.querySelector(".detail-hero-facts");
    var keep = new Set();
    if (facts) {
      // Silo's chip height, as drawn with nothing of ours beside it: the
      // smallest seen, as a chip the line stretches to a taller badge must
      // not make the badges taller still. A resize measures again.
      var metas = facts.querySelectorAll("span.metadata-badge");
      for (var j = 0; j < metas.length; j++) {
        var mh = metas[j].offsetHeight;
        if (mh > 0) {
          chipH = chipH ? Math.min(chipH, mh) : mh;
          break;
        }
      }
      var rating = values ? values.content_rating : "";
      var ratings = doc && doc.items.content_rating;
      Array.prototype.forEach.call(metas, function (chip) {
        var text = chip.textContent.trim();
        // The age rating: its board's official mark (Rating Icons), else the
        // image of the profile's Age rating badge when that badge is on;
        // with neither (NR, another country...), Silo's chip stays.
        var mark = null, ref = "";
        var advice = adviceAge(text, chip.title);
        if (rating && text === rating && !advice) {
          mark = ageMark(text, data);
          if (mark && mark.failed) mark = null;
          if (!mark && ratings && ratings.enabled) ref = imageFor(ratings, text);
          if (failedRefs[ref]) ref = "";
        }
        var kind = advice ? "advice" : YEAR_CHIP.test(text) ? "year" : mark || ref ? "rating" : RUNTIME_CHIP.test(text) ? "runtime"
          : SEASONS_CHIP.test(text) ? "seasons" : EPISODES_CHIP.test(text) ? "episodes" : DATE_CHIP.test(text) ? "date" : "";
        if (!kind) return;
        var sig = kind + "|" + text + "|" + (advice ? chip.title : mark ? "mark:" + mark.title : ref);
        var ours = chip.previousElementSibling;
        if (!ours || ours.getAttribute("data-badgarr-chip") !== kind || ours.getAttribute("data-sig") !== sig) {
          ours = chipBadge(kind, advice || text, ref, mark);
          if (advice) {
            // Who suggests it, in Silo's words: "Common Sense suggests age 11 and up."
            ours.title = chip.title;
            ours.setAttribute("role", "img");
            ours.setAttribute("aria-label", chip.title);
          }
          ours.setAttribute("data-sig", sig);
          chip.parentNode.insertBefore(ours, chip);
        }
        keep.add(ours);
        chip.setAttribute("data-badgarr-swapped", "");
      });
      // What the badge row shows (its images that loaded).
      var shown = {};
      var imgs = document.querySelectorAll("[data-badgarr-badges] img[data-id]");
      for (var m = 0; m < imgs.length; m++) shown[imgs[m].getAttribute("data-id")] = true;
      var cover = {
        res: shown.resolution || shown.resolution_hdr || shown.resolution_hdr_audio,
        hdr: shown.hdr || shown.resolution_hdr || shown.resolution_hdr_audio,
        audio: shown.audio || shown.resolution_hdr_audio,
      };
      var quality = qualityChips(facts);
      var res = "";
      quality.forEach(function (q) {
        if (q.kind === "res" && !res) res = q.text;
      });
      // Silo's chips follow the version picked. Another resolution than the
      // badges' means a file the badges do not know: its chips stay.
      var want = values ? values.resolution : "";
      if (!res || !want || resKey(res) === resKey(want)) {
        quality.forEach(function (q) {
          if (cover[q.kind]) q.node.setAttribute("data-badgarr-swapped", "");
        });
      }
    }
    var ours = document.querySelectorAll("[data-badgarr-chip]");
    for (var o = 0; o < ours.length; o++) if (!keep.has(ours[o])) ours[o].remove();
    var root = document.documentElement;
    var sizes = { "--bgr-h": SIZE, "--bgr-ch": CHIP_SIZE };
    for (var v in sizes) {
      var px = Math.round((chipH || 26) * sizes[v] * 10) / 10 + "px";
      if (root.style.getPropertyValue(v) !== px) root.style.setProperty(v, px);
    }
  }

  // -------------------------------------------------------------- Reception --
  function currentId() {
    var m = /^\/item\/([^/?#]+)/.exec(location.pathname);
    return m ? decodeURIComponent(m[1]) : null;
  }

  // shownItem is the title the page shows, as {id, data}: the address's, but
  // for a season its series, as Silo opens a season on the series' page and
  // asks for the season itself only when the page is loaded at its address.
  // While an episode loads, Silo keeps the page before it, inert.
  function shownItem() {
    var id = currentId();
    var series = id && seriesOf.get(id);
    if (series && items.has(series)) id = series;
    if (id && items.has(id)) shown = { id: id, data: items.get(id) };
    else if (!id || !shown || !document.querySelector("[inert] .detail-hero-facts")) shown = null;
    return shown || { id: id, data: null };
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

  // metaClass is the colour of a movie's or series' Metascore: green from
  // 61, yellow from 40, red below (games, which Silo has none of, differ).
  function metaClass(score) {
    var v = Math.round(score);
    return "bgr-meta" + (v >= 61 ? "" : v >= 40 ? " bgr-meta-mixed" : " bgr-meta-low");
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

  // iconFor is the icon of a score. Rotten Tomatoes' two awards also need
  // enough reviews, as on its site: 80 for a film (its rule for a wide
  // release, which BadgARR cannot tell from a limited one) and 20 for TV,
  // or 500 audience ratings, and Verified Hot is for films only. A score
  // that came without a count stays a plain one.
  function iconFor(s, source, score, votes, tv) {
    if (source === "rt_critic") {
      if (s.certifiedFresh && score >= s.certifiedFreshAt && votes >= (tv ? 20 : 80)) return "rt_certified";
      return score >= FRESH_AT ? "rt_fresh" : "rt_rotten";
    }
    if (source === "rt_audience") {
      if (s.verifiedHot && score >= s.verifiedHotAt && !tv && votes >= 500) return "rt_verified_hot";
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

  // titleRanks are the title's places on the rank charts, as {source, name,
  // rank, up, words}. A season or an episode has none.
  function titleRanks(data, s, tv) {
    if (!charts || /season|episode/.test(data.kind)) return [];
    var out = [];
    var add = function (chart, source, name, words) {
      var ids = charts[chart] && charts[chart][tv ? "show" : "movie"];
      var r = ids && (ids[data.imdbId] || ids[data.tmdbId]);
      if (Array.isArray(r) && r[0] > 0) out.push({ source: source, name: name, rank: +r[0], up: +r[1] || 0, words: words });
    };
    if (modeOf(s, "imdb") !== "hide") add("popular", "imdb", "IMDb", "Popular");
    add("streaming", "justwatch", "JustWatch", "Streaming");
    add("voted", "mdblist", "MDBList", "Most voted");
    return out;
  }

  // askCharts gets the rank charts from BadgARR, again each hour; a minute
  // after an answer without all of them.
  function askCharts() {
    if (!RANKS || Date.now() < chartsAt) return;
    chartsAt = Date.now() + 60000;
    fetch(RANKS)
      .then(function (res) {
        if (!res.ok) return null;
        if (/max-age/.test(res.headers.get("Cache-Control") || "")) chartsAt = Date.now() + 3600000;
        return res.json();
      })
      .then(function (body) {
        if (body && typeof body === "object") charts = body;
        schedule();
      })
      .catch(function () {});
  }

  // askPages gets the title's review pages from BadgARR, once per visit.
  function askPages(data, tv, list) {
    var id = data.imdbId;
    if (!PAGES || pages[id] || !/^tt\d{5,10}$/.test(id) || /season|episode/.test(data.kind)) return;
    var want = [];
    list.forEach(function (e) {
      var site = { rt_critic: "rt", rt_audience: "rt", metacritic: "metacritic", rogerebert: "ebert" }[e.source];
      if (site && want.indexOf(site) < 0) want.push(site);
    });
    if (!want.length) return;
    pages[id] = {};
    fetch(PAGES + "?imdb=" + id + "&kind=" + (tv ? "show" : "movie") + "&want=" + want.join(","))
      .then(function (res) {
        return res.ok ? res.json() : null;
      })
      .then(function (body) {
        if (!body) return;
        if (/^https:\/\/www\.rottentomatoes\.com\/(m|tv)\//.test(body.rt)) pages[id].rt = body.rt;
        if (/^https:\/\/www\.metacritic\.com\/(movie|tv)\//.test(body.metacritic)) pages[id].metacritic = body.metacritic;
        if (/^https:\/\/www\.rogerebert\.com\/reviews\//.test(body.ebert)) pages[id].ebert = body.ebert;
        schedule();
      })
      .catch(function () {});
  }

  // mustSee says whether the title earns Metacritic's badge, by its score.
  function mustSee(s, e) {
    return e.source === "metacritic" && !!s.mustSee && e.score >= s.mustSeeAt;
  }

  // markHeight is a mark's height in pixels at an overall icon size of 1: 14
  // times its source's own size. The awards are pictures with words in them,
  // so they are taller: Metacritic's 24, and 28 for Rotten Tomatoes' Certified
  // Fresh and Verified Hot, which have the smallest ones.
  function markHeight(s, e, tv, painted) {
    if (e.mode !== "logo" && e.mode !== "mdblist") return 14;
    var k = scaleOf(s, e.source, e.mode);
    if (mustSee(s, e)) return 24 * k;
    if (e.source === "rogerebert") return 14 * k;
    if (!painted || !ICONS[e.source]) return 14;
    var name = iconFor(s, e.source, e.score, e.votes, tv);
    return (name === "rt_certified" || name === "rt_verified_hot" ? 28 : 14) * k;
  }

  // picture is an image from its own site; it turns into plain() when it
  // does not load.
  function picture(src, cls, name, plain) {
    if (failed[src]) return plain();
    var img = el("img", cls);
    img.alt = name;
    img.referrerPolicy = "no-referrer";
    img.onerror = function () {
      failed[src] = true;
      if (img.parentNode) img.parentNode.replaceChild(plain(), img);
    };
    img.src = src;
    return img;
  }

  function markFor(s, e, tv, painted) {
    var title = TITLES[e.source] || e.name;
    var iconMode = e.mode === "logo" || e.mode === "mdblist";
    if (mustSee(s, e)) {
      var words = tv ? "Must-Watch" : "Must-See";
      var text = function () {
        return el("span", "bgr-mark", e.name + " " + words);
      };
      if (!iconMode) return text();
      var k = scaleOf(s, e.source, e.mode);
      var badge = picture(MUST + (tv ? "must-watch.svg" : "must-see.svg"), "bgr-must", title + " " + words, function () {
        // Silo Rating Icons has the badge too, as a small picture.
        return painted ? icon("data-silo-ri", tv ? "metacritic_must_watch" : "metacritic_must_see", "official", k * 1.7, title + " " + words) : text();
      });
      badge.style.setProperty("--silo-ri-k", String(badge.tagName === "IMG" ? k : k * 1.7));
      return badge;
    }
    if (e.source === "rogerebert" && iconMode && ebertIcon(e.score, e.mode)) {
      return icon("data-badgarr-icon", ebertIcon(e.score, e.mode), "", scaleOf(s, e.source, e.mode), title);
    }
    if (painted && ICONS[e.source] && iconMode) {
      return icon("data-silo-ri", iconFor(s, e.source, e.score, e.votes, tv), e.mode === "mdblist" ? "mdblist" : "official", markHeight(s, e, tv, painted) / 14, title);
    }
    return el("span", "bgr-mark", e.name);
  }

  // reviewLink is where a source has the title: its own page there, by ID
  // or as BadgARR found it (own), else the site's search for the title (no
  // guessed page names, which open the wrong title for remakes). A season's
  // or an episode's TMDB and TVDB IDs are not a page of their own.
  function reviewLink(source, d, tv, own) {
    own = own || {};
    var imdb = /^tt\d{5,12}$/.test(d.imdbId) ? d.imdbId : "";
    var whole = !/season|episode/.test(d.kind);
    var tmdb = whole && /^\d{1,12}$/.test(d.tmdbId) ? d.tmdbId : "";
    var tvdb = whole && /^\d{1,12}$/.test(d.tvdbId) ? d.tvdbId : "";
    var q = "";
    try {
      q = encodeURIComponent(d.title.replace(/[\/\\\s]+/g, " ").trim());
    } catch (e) {
      /* half a character: no search */
    }
    var find = function (url) {
      return q ? url : "";
    };
    switch (source) {
      case "imdb":
        return imdb ? "https://www.imdb.com/title/" + imdb + "/" : find("https://www.imdb.com/find/?s=tt&q=" + q);
      case "tmdb":
        return tmdb
          ? "https://www.themoviedb.org/" + (tv ? "tv/" : "movie/") + tmdb
          : find("https://www.themoviedb.org/search/" + (tv ? "tv" : "movie") + "?query=" + q);
      case "tvdb":
        return tvdb
          ? "https://www.thetvdb.com/dereferrer/" + (tv ? "series/" : "movie/") + tvdb
          : find("https://www.thetvdb.com/search?query=" + q);
      case "trakt":
        // Its app takes an IMDb ID in the place of the page's name.
        if (imdb && whole) return "https://app.trakt.tv/" + (tv ? "shows/" : "movies/") + imdb + "?mode=" + (tv ? "show" : "movie");
        if (tmdb) return "https://trakt.tv/search/tmdb/" + tmdb + "?id_type=" + (tv ? "show" : "movie");
        return imdb ? "https://trakt.tv/search/imdb/" + imdb : find("https://trakt.tv/search?query=" + q);
      case "letterboxd":
        // Its TMDB links are for films only: a series' number is another film's there.
        if (imdb && whole) return "https://letterboxd.com/imdb/" + imdb + "/";
        return tmdb && !tv ? "https://letterboxd.com/tmdb/" + tmdb + "/" : find("https://letterboxd.com/search/" + q + "/");
      case "rt_critic":
      case "rt_audience":
        return own.rt || find("https://www.rottentomatoes.com/search?search=" + q);
      case "metacritic":
        return own.metacritic || find("https://www.metacritic.com/search/" + q + "/?page=1&category=" + (tv ? "1" : "2"));
      case "rogerebert":
        return own.ebert || find("https://www.rogerebert.com/search?q=" + q);
      case "justwatch":
        return find("https://www.justwatch.com/us/search?q=" + q);
      case "mdblist":
        return imdb && whole ? "https://mdblist.com/" + (tv ? "show/" : "movie/") + imdb : "";
    }
    return "";
  }

  // linked is a link to the title on a review site, or a plain box without one.
  function linked(url, cls, name) {
    var n = el(url ? "a" : "div", cls);
    n.title = name;
    if (url) {
      n.href = url;
      n.target = "_blank";
      n.rel = "noopener noreferrer";
      n.title = name + " (opens in a new tab)";
    }
    return n;
  }

  function build(list, s, data, tv, ranks, painted) {
    var block = el("div");
    block.setAttribute("data-badgarr-reception", "");
    block.appendChild(el("div", "bgr-h", "Reception"));
    var row = el("div", "bgr-list");
    // The Metascore's box is 1.4 times as tall as a score's 14px.
    var heights = list.map(function (e) {
      return Math.max(markHeight(s, e, tv, painted), META_COLORS && e.source === "metacritic" ? 19.6 : 14);
    });
    row.style.setProperty("--bgr-top", Math.max.apply(null, heights).toFixed(1) + "px");
    list.forEach(function (e) {
      var r = linked(reviewLink(e.source, data, tv, pages[data.imdbId]), "bgr-r", TITLES[e.source] || e.name);
      var top = el("div", "bgr-top");
      top.appendChild(markFor(s, e, tv, painted));
      var d = display(e.source, e.score);
      var boxed = META_COLORS && e.source === "metacritic";
      var sc = el("span", "bgr-score", boxed ? "" : d[0]);
      if (boxed) sc.appendChild(el("span", metaClass(e.score), d[0]));
      sc.appendChild(el("small", null, d[1]));
      top.appendChild(sc);
      r.appendChild(top);
      if (e.votes) r.appendChild(el("span", "bgr-votes", votesText(e.votes)));
      row.appendChild(r);
    });
    block.appendChild(row);
    // The ranks, named, on a line of their own; their icons as tall as IMDb's.
    var awards = el("div", "bgr-awards");
    awards.style.setProperty("--bgr-rank", markHeight(s, { source: "imdb", mode: modeOf(s, "imdb") }, tv, painted).toFixed(1) + "px");
    ranks.forEach(function (r) {
      var a = linked(reviewLink(r.source, data, tv), "bgr-award", r.name);
      var mode = modeOf(s, r.source);
      var mark = function () {
        return el("span", "bgr-mark", r.name);
      };
      if (r.source === "mdblist") a.appendChild(picture(MDBLIST_ICON, "bgr-mdb", r.name, mark));
      else if (r.source === "justwatch") a.appendChild(picture(JUSTWATCH_ICON, "bgr-jw", r.name, mark));
      else a.appendChild(painted && mode !== "text" ? icon("data-silo-ri", r.source, mode === "mdblist" ? "mdblist" : "official", scaleOf(s, r.source, mode), r.name) : mark());
      a.appendChild(el("b", null, "#" + r.rank));
      a.appendChild(el("span", null, r.words));
      if (r.up) {
        var places = Math.abs(r.up);
        var move = el("span", r.up > 0 ? "bgr-up" : "bgr-down", (r.up > 0 ? "\u25b2" : "\u25bc") + places);
        move.title = (r.up > 0 ? "Up " : "Down ") + places + (places === 1 ? " place" : " places");
        a.appendChild(move);
      }
      awards.appendChild(a);
    });
    if (awards.firstChild) block.appendChild(awards);
    return block;
  }

  // rowFit is how n ratings fit side by side in a row this wide: the gap
  // between them, in pixels, and their size. The gaps give way first, from 26
  // to 16, then the ratings, by 15% at most. When that is not enough (a phone),
  // they keep their size and wrap. width(size) is the ratings' width together.
  function rowFit(n, room, width) {
    if (n < 2) return { gap: 26, size: 1 };
    for (var percent = 100; percent >= 85; percent -= 3) {
      var gap = Math.floor(((room - width(percent / 100)) / (n - 1)) * 10) / 10;
      if (gap >= 16) return { gap: Math.min(gap, 26), size: percent / 100 };
    }
    return { gap: 26, size: 1 };
  }

  // fitRow keeps a block's ratings on one row (rowFit), measured as drawn.
  function fitRow(block) {
    var list = block.querySelector(".bgr-list");
    if (!list || !list.offsetWidth) return;
    var room = list.getBoundingClientRect().width;
    var zoom = room / list.offsetWidth; // while Silo animates the page
    var resize = function (size) {
      block.style.removeProperty("--silo-ri-scale");
      if (size === 1) return;
      var whole = Number.parseFloat(getComputedStyle(block).getPropertyValue("--silo-ri-scale")) || 1.5;
      block.style.setProperty("--silo-ri-scale", (whole * size).toFixed(3));
    };
    var fit = rowFit(list.children.length, room / zoom, function (size) {
      resize(size);
      var sum = 0;
      for (var i = 0; i < list.children.length; i++) sum += list.children[i].getBoundingClientRect().width;
      return sum / zoom;
    });
    resize(fit.size);
    list.style.setProperty("--bgr-gap", fit.gap + "px");
  }

  // watchRow fits the row again when the window, an icon that loads late or
  // Silo's font changes a width.
  var rowWatch = null;
  function watchRow(block) {
    if (rowWatch) rowWatch.disconnect();
    if (!window.ResizeObserver) return;
    var queuedFit = false;
    rowWatch = new ResizeObserver(function () {
      if (queuedFit) return;
      queuedFit = true;
      requestAnimationFrame(function () {
        queuedFit = false;
        fitRow(block);
      });
    });
    var list = block.querySelector(".bgr-list");
    rowWatch.observe(list);
    for (var i = 0; i < list.children.length; i++) rowWatch.observe(list.children[i]);
  }

  function renderReception(s) {
    var it = shownItem();
    var id = it.id, data = it.data;
    var row = data ? scoreRow() : null;
    var tv = data ? /series|show|season|episode|tv/.test(data.kind) : false;
    var list = data && row ? entries(data, s) : [];
    if (data) {
      askCharts();
      if (list.length) askPages(data, tv, list);
    }
    var ranks = data ? titleRanks(data, s, tv) : [];
    var top = data ? top250Rank(data, s, tv) : 0;
    if (top) ranks.unshift({ source: "imdb", name: "IMDb", rank: top, up: 0, words: "Top 250" });
    var painted = !!document.getElementById("silo-rating-icons");
    var sig = JSON.stringify([id, list, ranks, painted, data && [data.title, data.imdbId, data.tmdbId, data.tvdbId, pages[data.imdbId]], s.scale, s.scales, s.mustSee, s.mustSeeAt, s.certifiedFresh, s.certifiedFreshAt, s.verifiedHot, s.verifiedHotAt]);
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
      block = build(list, s, data, tv, ranks, painted);
      block.setAttribute("data-sig", sig);
      row.parentNode.insertBefore(block, row.nextSibling);
      fitRow(block);
      watchRow(block);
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
      if (BADGES) {
        try {
          renderBadges();
        } catch (e) {
          /* leave the title page as Silo draws it */
        }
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
    if (RECEPTION || BADGES) hookFetch();
    var watch = function () {
      addStyle();
      new MutationObserver(schedule).observe(document.documentElement, { childList: true, subtree: true });
      window.addEventListener("popstate", schedule);
      window.addEventListener("resize", function () {
        chipH = 0;
        schedule();
      });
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
