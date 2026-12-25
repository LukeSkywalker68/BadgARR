// Christmas in Silo's web player (MIT): a string of lights along the top,
// falling snow, a red and green glow in the corners and red buttons, between
// two days of the year chosen on BadgARR's Rating Icons page.
//
// Everything is drawn on one layer over the page that takes no clicks. It is
// below Silo's dialogs and its video player (z-index 50), and it goes away
// while a video plays. The snow is drawn 30 times a second, and not at all
// in a hidden tab; for people who ask for less motion it stands still.
//
// Called as badgarrChristmas(onSilo, OPTS): onSilo says the page is known to
// be Silo, else it starts only once the page shows itself to be Silo; OPTS
// has from and to, the first and last day ("12-01", "01-06"), by the clock
// of whoever looks.
function badgarrChristmas(onSilo, OPTS) {
  "use strict";
  var ID = "badgarr-christmas";
  var MARK = "data-badgarr-christmas";
  var SVG = "http://www.w3.org/2000/svg";
  var COLORS = ["#ff4b41", "#3fa9f5", "#2ecc71", "#ff9f43", "#ffd93b"];
  var GROUPS = 4; // of bulbs that twinkle together
  var calm = window.matchMedia("(prefers-reduced-motion: reduce)");
  var layer = null;
  var canvas = null;
  var flakes = [];
  var frame = 0;
  var last = 0;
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
    var here = "html[" + MARK + "]";
    var style = document.createElement("style");
    style.id = ID + "-style";
    style.textContent = [
      "#" + ID + "{position:fixed;inset:0;z-index:45;overflow:hidden;pointer-events:none;contain:layout paint style;" +
        "background:radial-gradient(48% 62% at 0 0,rgba(214,52,46,.24),transparent 72%),radial-gradient(46% 60% at 100% 0,rgba(24,140,84,.22),transparent 72%);}",
      "#" + ID + "[hidden]{display:none;}",
      "#" + ID + " canvas{position:absolute;inset:0;width:100%;height:100%;}",
      "#" + ID + " svg{position:absolute;left:0;top:env(safe-area-inset-top,0px);display:block;}",
      "#" + ID + " .bulbs{animation:" + ID + "-twinkle 3.2s ease-in-out infinite;}",
      "@keyframes " + ID + "-twinkle{50%{opacity:.4;}}",
      "@media (prefers-reduced-motion:reduce){#" + ID + " .bulbs{animation:none;}}",
      "@media print{#" + ID + "{display:none;}}",
      // Silo's own accent tokens, in a red its labels read on. High contrast
      // keeps its own marks and gets lighter reds.
      here + "{--primary:#d63a34;--primary-foreground:#fff;--primary-hover:#c33631;--sidebar-primary:#d63a34;--sidebar-primary-foreground:#fff;" +
        "--accent-on-dark:#f2706a;--accent-on-dark-foreground:#141417;--primary-text-high-contrast:#ffc4c0;--primary-mark-high-contrast:#ffa9a4;}",
      here + ':not([data-high-contrast="true"]){--ring:#e8605a;--primary-text:#fd9a94;--primary-mark:#e8605a;}',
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
    var k = window.innerWidth < 640 ? 0.78 : 1; // smaller on a phone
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
    makeFlakes();
    drawSnow(0);
    drawLights();
  }

  function show() {
    addStyle();
    document.documentElement.setAttribute(MARK, "");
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
    document.documentElement.removeAttribute(MARK);
    if (layer) layer.remove();
    layer = null;
  }

  // look is asked once a second: the day may change, and Silo changes pages
  // without loading a new one.
  function look() {
    if (!inSeason(OPTS.from, OPTS.to, new Date())) {
      if (layer) clear();
      return;
    }
    show();
    var away = watching();
    if (layer.hidden !== away) layer.hidden = away;
    if (away || calm.matches) stop();
    else if (!frame) frame = requestAnimationFrame(fall);
  }

  function start() {
    look();
    setInterval(look, 1000);
    var late = 0;
    window.addEventListener("resize", function () {
      clearTimeout(late);
      late = setTimeout(fit, 150);
    });
  }

  function ready() {
    if (onSilo || isSilo()) start();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ready, { once: true });
  else ready();
}
