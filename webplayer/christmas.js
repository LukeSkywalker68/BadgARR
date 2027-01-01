// Christmas in Silo's web player (MIT): a string of lights along the top,
// falling snow, a red and green glow in the corners, red buttons, and snow and
// a Santa hat on a title's Play button, between two days of the year chosen on
// BadgARR's Rating Icons page. On New Year's Eve and in January there is a
// golden garland with sparks, a golden glow and golden buttons instead, after
// a welcome screen with fireworks (newyear.js), once a year in each browser.
//
// All but the snow and hat on Play is drawn on one layer over the page that
// takes no clicks. It is below Silo's dialogs and its video player (z-index
// 50), and it goes away while a video plays. The snow is drawn 30 times a second, and not at all
// in a hidden tab; for people who ask for less motion it stands still.
//
// Called as badgarrChristmas(onSilo, OPTS, badgarrNewYear): onSilo says the page is known to
// be Silo, else it starts only once the page shows itself to be Silo; OPTS
// has from and to, the first and last day ("12-01", "01-06"), by the clock
// of whoever looks.
function badgarrChristmas(onSilo, OPTS, badgarrNewYear) {
  "use strict";
  var ID = "badgarr-christmas";
  var MARK = "data-badgarr-christmas";
  var SVG = "http://www.w3.org/2000/svg";
  var COLORS = ["#ff4b41", "#3fa9f5", "#2ecc71", "#ff9f43", "#ffd93b"];
  var GROUPS = 4; // of bulbs or sparks that twinkle together
  var SEEN = "badgarr-new-year-2"; // the year whose welcome screen this browser has had; the one without 2 is the first, plainer screen's
  var calm = window.matchMedia("(prefers-reduced-motion: reduce)");
  var layer = null;
  var canvas = null;
  var flakes = [];
  var party = false; // New Year's days, with none of Christmas
  var welcomed = false; // the welcome screen is up, or was
  var frame = 0;
  var last = 0;
  var hat = null; // the box with the snow and the hat on Play
  var seed = (Date.now() % 2147483646) + 1;

  // chance is a number from 0 to 1, for where a flake falls.
  function chance() {
    seed = (seed * 16807) % 2147483647;
    return seed / 2147483647;
  }

  // inSeason says whether a day is between two days of the year; from after
  // to goes over New Year.
  function inSeason(from, to, date) {
    var two = function (n) {
      return (n < 10 ? "0" : "") + n;
    };
    var day = two(date.getMonth() + 1) + "-" + two(date.getDate());
    return from <= to ? day >= from && day <= to : day >= from || day <= to;
  }

  function isNewYear(date) {
    return inSeason("12-31", "01-31", date);
  }

  function isSilo() {
    return document.documentElement.getAttribute("data-theme") === "midnight-cinema" || /^Silo\b/.test(document.title);
  }

  // watching: Silo's player is open, or a video fills much of the page.
  function watching() {
    if (/\/watch\//.test(location.pathname)) return true;
    return Array.prototype.some.call(document.querySelectorAll("video"), function (v) {
      if (v.paused || v.ended) return false;
      var box = v.getBoundingClientRect();
      return box.width * box.height > 0.3 * window.innerWidth * window.innerHeight;
    });
  }

  // ---------------------------------------------------------------- styles --
  function addStyle() {
    if (document.getElementById(ID + "-style")) return;
    var here = "html[" + MARK + "=christmas]";
    var gold = "html[" + MARK + "=new-year]";
    var style = document.createElement("style");
    style.id = ID + "-style";
    style.textContent = [
      "#" + ID + "{position:fixed;inset:0;z-index:45;overflow:hidden;pointer-events:none;contain:layout paint style;}",
      here + " #" + ID + "{background:radial-gradient(48% 62% at 0 0,rgba(214,52,46,.24),transparent 72%),radial-gradient(46% 60% at 100% 0,rgba(24,140,84,.22),transparent 72%);}",
      gold + " #" + ID + " .bulbs{animation-name:" + ID + "-spark;}",
      "@keyframes " + ID + "-spark{0%,100%{opacity:.06;}50%{opacity:1;}}",
      gold + " #" + ID + "{background:radial-gradient(44% 60% at 38% 0,rgba(196,138,28,.2),transparent 72%),radial-gradient(40% 52% at 100% 100%,rgba(170,112,16,.18),transparent 72%);}",
      "#" + ID + "[hidden]{display:none;}",
      "#" + ID + " canvas{position:absolute;inset:0;width:100%;height:100%;}",
      "#" + ID + " svg{position:absolute;left:0;top:env(safe-area-inset-top,0px);display:block;}",
      "#" + ID + " .bulbs{animation:" + ID + "-twinkle 3.2s ease-in-out infinite;}",
      "@keyframes " + ID + "-twinkle{50%{opacity:.4;}}",
      "@media (prefers-reduced-motion:reduce){#" + ID + " .bulbs{animation:none;}}",
      "#" + ID + "-hat{position:absolute;z-index:1;pointer-events:none;}",
      "#" + ID + "-hat svg{position:absolute;overflow:visible;}",
      "[" + MARK + "-row]{position:relative;}",
      "@media print{#" + ID + ",#" + ID + "-hat{display:none;}}",
      // Silo's own accent tokens, in a red its labels read on. High contrast
      // keeps its own marks and gets lighter reds.
      here + "{--primary:#d63a34;--primary-foreground:#fff;--primary-hover:#c33631;--sidebar-primary:#d63a34;--sidebar-primary-foreground:#fff;" +
        "--accent-on-dark:#f2706a;--accent-on-dark-foreground:#141417;--primary-text-high-contrast:#ffc4c0;--primary-mark-high-contrast:#ffa9a4;}",
      here + ':not([data-high-contrast="true"]){--ring:#e8605a;--primary-text:#fd9a94;--primary-mark:#e8605a;}',
      // And in gold.
      gold + "{--primary:#956300;--primary-foreground:#fff;--primary-hover:#835700;--sidebar-primary:#956300;--sidebar-primary-foreground:#fff;" +
        "--accent-on-dark:#e0b045;--accent-on-dark-foreground:#141417;--primary-text-high-contrast:#ffe7ad;--primary-mark-high-contrast:#f7d584;}",
      gold + ':not([data-high-contrast="true"]){--ring:#d9a62f;--primary-text:#efca70;--primary-mark:#d9a62f;}',
    ].join("\n");
    document.head.appendChild(style);
  }

  // ---------------------------------------------------------------- lights --
  function shape(parent, name, attrs) {
    var el = document.createElementNS(SVG, name);
    Object.keys(attrs).forEach(function (k) {
      el.setAttribute(k, attrs[k]);
    });
    parent.appendChild(el);
    return el;
  }

  // drawLights hangs a wire from hooks 100 units apart, three bulbs to each
  // part. The bulbs are in a few drawings of their own, so the browser can
  // fade each as a whole.
  function drawLights() {
    Array.prototype.slice.call(layer.querySelectorAll("svg")).forEach(function (old) {
      old.remove();
    });
    var k = (party ? 1.28 : 1) * (window.innerWidth < 640 ? 0.78 : 1); // smaller on a phone
    var width = Math.max(window.innerWidth, (window.screen && window.screen.width) || 0);
    var sheet = function (cls) {
      return shape(layer, "svg", { class: cls, width: width, height: 34 * k, viewBox: "0 0 " + width / k + " 34" });
    };
    var wire = sheet("wire");
    var bulbs = [];
    for (var g = 0; g < GROUPS; g++) {
      bulbs.push(sheet("bulbs"));
      bulbs[g].style.animationDelay = -g * 0.8 + "s";
    }
    if (party) return drawSparks(wire, bulbs, width / k);
    var path = "M-20 3";
    var n = 0;
    for (var x = -20; x < width / k; x += 100) {
      path += " Q" + (x + 50) + " 21 " + (x + 100) + " 3";
      [0.22, 0.5, 0.78].forEach(function (at) {
        var place = "translate(" + (x + 100 * at) + " " + (3 + 36 * at * (1 - at)) + ") rotate(" + (0.5 - at) * 28 + ")";
        var color = COLORS[(n * 3) % COLORS.length];
        shape(wire, "rect", { x: -1.7, y: -0.4, width: 3.4, height: 3.6, rx: 0.9, fill: "#26483b", transform: place });
        var bulb = shape(bulbs[n % GROUPS], "g", { transform: place });
        shape(bulb, "ellipse", { cy: 8, rx: 8, ry: 9, fill: color, opacity: 0.22 });
        shape(bulb, "path", { d: "M0 14.2C-3.2 11.5-3 6-1.7 3.2H1.7C3 6 3.2 11.5 0 14.2z", fill: color });
        shape(bulb, "path", { d: "M-1 5.5c-.7 1.8-.7 3.5-.2 5", fill: "none", stroke: "#fff", "stroke-opacity": 0.7, "stroke-width": 0.9, "stroke-linecap": "round" });
        n++;
      });
    }
    shape(wire, "path", { d: path, fill: "none", stroke: "#2f6b52", "stroke-width": 1.6 });
  }

  // drawSparks hangs a golden cord in small bows, a spark on every other one.
  function drawSparks(cord, sparks, width) {
    var path = "M0 0";
    for (var x = 0, n = 0; x < width; x += 27.5, n++) {
      path += "q13.75 14 27.5 0";
      if (n % 2) continue;
      var size = 0.24 + ((n * 5) % 7) * 0.05;
      var spark = shape(sparks[((n / 2) * 3) % GROUPS], "g", { transform: "translate(" + (x + 13.75) + " 7) scale(" + size + ")" });
      shape(spark, "circle", { r: 7, fill: "#ffdf9a", opacity: 0.25 });
      shape(spark, "path", { d: "M0-11Q.9-.9 11 0Q.9.9 0 11Q-.9.9-11 0Q-.9-.9 0-11z", fill: "#fff6dc" });
    }
    shape(cord, "path", { d: path, fill: "none", stroke: "#a87a2a", "stroke-width": 1.5 });
    shape(cord, "path", { d: path, fill: "none", stroke: "#ffe0a0", "stroke-width": 0.9, "stroke-dasharray": "2 2.4" });
  }

  // ------------------------------------------------------------------ Play --
  // snowOn is the outline of snow lying on a pill w by h: along its top edge,
  // a little way down its round ends, thin at both sides.
  function snowOn(w, h) {
    var r = h / 2;
    var bend = 0.98; // how far down the ends, as an angle
    var arc = r * bend;
    var long = 2 * arc + w - 2 * r;
    var steps = Math.round(long / 1.8);
    var over = [];
    var under = [];
    for (var i = 0; i <= steps; i++) {
      var s = (long * i) / steps;
      // The point on the edge, and the way up from it.
      var a = s < arc ? s / r - bend : s > long - arc ? (s - long + arc) / r : 0;
      var x = s < arc ? r : s > long - arc ? w - r : r + s - arc;
      var nx = Math.sin(a);
      var ny = -Math.cos(a);
      var thick = (h / 37.5) * Math.min(1, Math.sin((Math.PI * i) / steps) * 2.6);
      var up = r + thick * (1.9 + 0.75 * Math.sin(s / 10.6 + 0.6) + 0.45 * Math.sin(s / 5 + 1.2));
      var drip = Math.max(0, Math.sin(s / 7.3 + 1));
      var down = r - thick * (1.1 + 1.5 * drip * drip);
      over.push((x + nx * up).toFixed(1) + " " + (r + ny * up).toFixed(1));
      under.unshift((x + nx * down).toFixed(1) + " " + (r + ny * down).toFixed(1));
    }
    return "M" + over.concat(under).join("L") + "z";
  }

  // [shape, its attributes] of the hat, 50 by 34.
  var HAT = [
    ["path", { d: "M6 25C8 12 17 3.5 27 4c8.5.4 14 6 16.5 13.5-3.5-3.3-6.5-4.3-9.5-3.8 1.8 3.4 2.4 7 2 11.3z", fill: "#d8352f" }],
    ["path", { d: "M34 13.7c-3.2-3.6-7.2-5-11.5-4.7 5 .9 8.3 3.3 9.6 7.3.9 2.9.9 5.8.4 8.7h3.5c.4-4.3-.2-7.9-2-11.3z", fill: "#a9211d" }],
    ["path", { d: "M9.5 21C11.5 13 16.5 8 22 6.8", fill: "none", stroke: "#f0736c", "stroke-width": 1.5, "stroke-linecap": "round", opacity: 0.8 }],
    ["rect", { x: 2.5, y: 22.5, width: 37.5, height: 9, rx: 4.5, fill: "#fff" }],
    ["path", { d: "M7 29.6c8 1.3 20 1.3 29 0", fill: "none", stroke: "#c9d9e8", "stroke-width": 1.5, "stroke-linecap": "round" }],
    ["circle", { cx: 44, cy: 19.5, r: 4.7, fill: "#fff" }],
    ["path", { d: "M41 22.6c1.5 1.4 4 1.5 5.7.2", fill: "none", stroke: "#c9d9e8", "stroke-width": 1.3, "stroke-linecap": "round" }],
  ];

  // dress puts snow and the hat on a title page's Play button. Silo cuts off
  // what is drawn inside the button, so they go in a box of their own at the
  // end of its row, laid over the same place.
  function dress() {
    var mark = layer && !party && document.querySelector(".detail-action-bar button .lucide-play");
    var button = mark && mark.closest("button");
    var w = button ? button.offsetWidth : 0;
    var h = button ? button.offsetHeight : 0;
    if (!w || w < h) return undress();
    var row = button.parentElement;
    if (!hat || hat.parentElement !== row) {
      undress();
      hat = document.createElement("span");
      hat.id = ID + "-hat";
      hat.setAttribute("aria-hidden", "true");
      row.setAttribute(MARK + "-row", "");
      row.appendChild(hat);
    }
    var place = [button.offsetLeft, button.offsetTop, w, h].join(" ");
    if (hat.getAttribute("data-at") === place) return;
    hat.setAttribute("data-at", place);
    hat.style.left = button.offsetLeft + "px";
    hat.style.top = button.offsetTop + "px";
    hat.textContent = "";
    var snow = shape(hat, "svg", { width: w, height: h, viewBox: "0 0 " + w + " " + h });
    var line = snowOn(w, h);
    shape(snow, "path", { d: line, fill: "#b9d3ea", transform: "translate(0 1)" });
    shape(snow, "path", { d: line, fill: "#fff" });
    var k = h / 37.5;
    var cap = shape(hat, "svg", { width: 34 * k, height: 25 * k, viewBox: "0 0 50 34" });
    cap.style.cssText = "left:" + (w - 27 * k) + "px;top:" + -19.5 * k + "px;transform:rotate(17deg)";
    HAT.forEach(function (part) {
      shape(cap, part[0], part[1]);
    });
  }

  function undress() {
    if (!hat) return;
    if (hat.parentElement) hat.parentElement.removeAttribute(MARK + "-row");
    hat.remove();
    hat = null;
  }

  // ------------------------------------------------------------------ snow --
  function makeFlakes() {
    var many = Math.min(170, Math.round((window.innerWidth * window.innerHeight) / 7500));
    flakes = [];
    for (var i = 0; i < many; i++) {
      var near = chance();
      flakes.push({ x: chance(), y: chance(), size: 0.55 + near * near * 1.25, speed: 10 + near * 26, sway: 6 + chance() * 14, at: chance() * 6.3, alpha: 0.3 + near * 0.45 });
    }
  }

  function drawSnow(seconds) {
    var w = window.innerWidth;
    var h = window.innerHeight;
    var c = canvas.getContext("2d");
    if (!c) return;
    c.clearRect(0, 0, w, h);
    c.fillStyle = "#fff";
    flakes.forEach(function (f) {
      f.at += seconds * 0.6;
      f.y += (f.speed * seconds) / h;
      if (f.y > 1.01) {
        f.y = -0.01;
        f.x = chance();
      }
      c.globalAlpha = f.alpha;
      c.beginPath();
      c.arc(f.x * w + Math.sin(f.at) * f.sway, f.y * h, f.size, 0, 6.3);
      c.fill();
    });
  }

  function fall(now) {
    frame = requestAnimationFrame(fall);
    if (now - last < 32) return;
    var seconds = Math.min(0.1, (now - last) / 1000);
    last = now;
    drawSnow(seconds);
  }

  function stop() {
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
  }

  // ------------------------------------------------------------------- run --
  function fit() {
    if (!layer) return;
    var scale = Math.min(1.5, window.devicePixelRatio || 1);
    canvas.width = Math.round(window.innerWidth * scale);
    canvas.height = Math.round(window.innerHeight * scale);
    var c = canvas.getContext("2d");
    if (c) c.setTransform(scale, 0, 0, scale, 0, 0);
    drawLights();
    if (party) return;
    makeFlakes();
    drawSnow(0);
  }

  function show() {
    addStyle();
    document.documentElement.setAttribute(MARK, party ? "new-year" : "christmas");
    if (layer && layer.isConnected) return;
    layer = document.createElement("div");
    layer.id = ID;
    layer.setAttribute("aria-hidden", "true");
    canvas = document.createElement("canvas");
    layer.appendChild(canvas);
    document.body.appendChild(layer);
    fit();
  }

  function clear() {
    stop();
    undress();
    document.documentElement.removeAttribute(MARK);
    if (layer) layer.remove();
    layer = null;
  }

  // welcome shows New Year's welcome screen, once a year. On New Year's Eve it
  // is the coming year's.
  function welcome(now) {
    var year = now.getFullYear() + (now.getMonth() === 11 ? 1 : 0);
    welcomed = true;
    try {
      if (localStorage.getItem(SEEN) === String(year)) return;
    } catch {
      return; // it could not be kept, and would come up on every page
    }
    badgarrNewYear(year, calm.matches, function () {
      localStorage.setItem(SEEN, year);
    });
  }

  // look is asked once a second: the day may change, and Silo changes pages
  // without loading a new one.
  function look() {
    var now = new Date();
    var on = inSeason(OPTS.from, OPTS.to, now);
    if (layer && (!on || party !== isNewYear(now))) clear();
    if (!on) return;
    party = isNewYear(now);
    show();
    var away = watching();
    if (party && !welcomed && !away && !document.hidden) welcome(now);
    if (layer.hidden !== away) layer.hidden = away;
    if (away || party || calm.matches) stop();
    else if (!frame) frame = requestAnimationFrame(fall);
    dress();
  }

  function start() {
    look();
    setInterval(look, 1000);
    var late = 0;
    window.addEventListener("resize", function () {
      clearTimeout(late);
      late = setTimeout(function () {
        fit();
        dress();
      }, 150);
    });
    // A title's page opens: Play is dressed at once, not at the next look.
    var soon = 0;
    new MutationObserver(function () {
      if (soon) return;
      soon = setTimeout(function () {
        soon = 0;
        dress();
      }, 60);
    }).observe(document.body, { childList: true, subtree: true });
  }

  function ready() {
    if (onSilo || isSilo()) start();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ready, { once: true });
  else ready();
}
