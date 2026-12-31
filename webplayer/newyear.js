// New Year's welcome screen in Silo's web player (MIT): a clock strikes twelve
// over a city at night, fireworks go up and the clock turns into a play
// button. webplayer/christmas.js shows it once a year in each browser.
//
// Called as badgarrNewYear(year, calm, done): calm draws one still picture for
// people who ask for less motion, done is called when it closes, by itself
// after LONG seconds or by its button or Escape.
function badgarrNewYear(year, calm, done) {
  "use strict";
  var ID = "badgarr-new-year";
  var SVG = "http://www.w3.org/2000/svg";
  var LONG = 9.4;
  var STRIKE = 1.9; // seconds until the clock strikes
  var GOLD = "#f4eba6";
  var SILVER = "#ffffff";
  var AMBER = "#ffbe6b";
  // Each firework: when it bursts, where and how large, as parts of the screen,
  // and its colour. The first goes off around the clock.
  var BURSTS = [
    [STRIKE, 0.5, 0.26, 0.31, GOLD],
    [1.95, 0.32, 0.16, 0.13, SILVER],
    [2.25, 0.7, 0.2, 0.13, GOLD],
    [2.6, 0.41, 0.06, 0.13, GOLD],
    [2.8, 0.58, 0.05, 0.12, SILVER],
    [5.4, 0.17, 0.17, 0.14, GOLD],
    [6, 0.22, 0.4, 0.1, SILVER],
    [6.3, 0.84, 0.17, 0.15, GOLD],
    [6.7, 0.63, 0.1, 0.09, AMBER],
    [7, 0.36, 0.12, 0.13, SILVER],
    [7.4, 0.78, 0.36, 0.11, GOLD],
    [7.7, 0.12, 0.26, 0.13, AMBER],
  ];
  var CLIMB = 1; // seconds a rocket takes to where it bursts
  var LIFE = 1.9; // seconds a burst lasts
  var seed = 11;
  var time = 0;
  var last = 0;
  var frame = 0;
  var late = 0;
  var before = document.activeElement;

  // chance is a number from 0 to 1, the same row of them each time.
  function chance() {
    seed = (seed * 16807) % 2147483647;
    return seed / 2147483647;
  }

  // spread is a number from 0 to 1 that is always the same for a spark.
  function spread(i) {
    var v = Math.sin(i * 127.1) * 43758.5;
    return v - Math.floor(v);
  }

  function shape(parent, name, attrs, text) {
    var el = document.createElementNS(SVG, name);
    Object.keys(attrs).forEach(function (k) {
      el.setAttribute(k, attrs[k]);
    });
    if (text) el.textContent = text;
    parent.appendChild(el);
    return el;
  }

  function add(parent, name, cls, text) {
    var el = document.createElement(name);
    el.className = cls;
    if (text) el.textContent = text;
    parent.appendChild(el);
    return el;
  }

  // ---------------------------------------------------------------- styles --
  var here = "#" + ID;
  var style = document.createElement("style");
  style.textContent = [
    here + "{--u:min(1vh,1.7vw);position:fixed;inset:0;z-index:200;overflow:hidden;color:#fff;text-align:center;" +
      "background:radial-gradient(60% 50% at 62% 45%,rgba(60,110,160,.28),transparent),linear-gradient(#1a1a30,#1b2a4b 42%,#16365b 78%,#122848);}",
    here + " canvas," + here + " .bunting{position:absolute;inset:0;width:100%;height:100%;}",
    here + " .beam{position:absolute;bottom:9vh;width:14vh;height:46vh;margin-left:-7vh;transform-origin:50% 100%;" +
      "background:linear-gradient(to top,rgba(190,212,238,.42),rgba(190,212,238,.13) 55%,transparent 96%);clip-path:polygon(48% 100%,52% 100%,86% 0,14% 0);-webkit-mask-image:linear-gradient(90deg,transparent 14%,#000 45%,#000 55%,transparent 86%);mask-image:linear-gradient(90deg,transparent 14%,#000 45%,#000 55%,transparent 86%);}",
    here + " .beam.l{left:17%;transform:rotate(-17deg);animation:" + ID + "-beam 7s ease-in-out infinite alternate;}",
    here + " .beam.r{left:82%;transform:rotate(-12deg);animation:" + ID + "-beam 9s ease-in-out infinite alternate-reverse;}",
    "@keyframes " + ID + "-beam{from{transform:rotate(-26deg);}to{transform:rotate(12deg);}}",
    here + " .bunting g{transform-box:fill-box;transform-origin:50% 0;animation:" + ID + "-sway 3.4s ease-in-out infinite alternate;}",
    "@keyframes " + ID + "-sway{from{transform:rotate(-7deg);}to{transform:rotate(7deg);}}",
    here + " .mid{position:absolute;left:0;right:0;top:15.500vh;display:flex;flex-direction:column;align-items:center;}",
    here + " .clock{width:calc(var(--u)*21.5);height:calc(var(--u)*21.5);overflow:visible;filter:drop-shadow(0 0 26px rgba(255,214,140,.28));}",
    here + " .hand{transform-origin:100px 100px;opacity:0;animation:" + ID + "-hand 2.500s;}",
    here + " .minute{--from:-60deg;}",
    here + " .hour{--from:-5deg;}",
    // The hands reach twelve at STRIKE, 76% of the way, and go.
    "@keyframes " + ID + "-hand{0%{opacity:1;transform:rotate(var(--from));}76%,86%{opacity:1;transform:none;}100%{opacity:0;}}",
    here + " .play{transform-origin:100px 100px;animation:" + ID + "-play .5s 2.300s backwards;}",
    "@keyframes " + ID + "-play{from{opacity:0;transform:scale(.4);}}",
    here + " .year{margin-top:calc(var(--u)*3.4);font:400 calc(var(--u)*15.5)/1 Didot,'Bodoni 72','Bodoni MT','Times New Roman',serif;font-variant-numeric:lining-nums;letter-spacing:.03em;" +
      "background:linear-gradient(#fff 20%,#dfe6f5 45%,#a9a7b8 85%);-webkit-background-clip:text;background-clip:text;color:transparent;}",
    here + " .rule{width:calc(var(--u)*22);height:1px;margin:calc(var(--u)*2) 0;background:linear-gradient(90deg,transparent,rgba(255,255,255,.6),transparent);}",
    here + " .wish{font-size:calc(var(--u)*5.2);font-weight:800;line-height:1.1;letter-spacing:.07em;text-transform:uppercase;" +
      "background:linear-gradient(90deg,#fff 15%,#c9c8d2 60%,#8f8d99);-webkit-background-clip:text;background-clip:text;color:transparent;filter:drop-shadow(0 0 16px rgba(190,215,255,.35));}",
    here + " .line{margin-top:calc(var(--u)*2.3);font-size:max(14px,calc(var(--u)*1.7));font-weight:500;color:#d3d6e2;}",
    here + " .rise{animation:" + ID + "-rise .9s backwards;}",
    "@keyframes " + ID + "-rise{from{opacity:0;transform:translateY(18px);}}",
    here + " button{position:absolute;left:50%;bottom:max(28px,env(safe-area-inset-bottom));width:44px;height:44px;margin-left:-22px;padding:0;border:0;border-radius:50%;background:rgba(20,20,28,.78);cursor:pointer;}",
    here + " button:focus-visible{outline:2px solid #fff;outline-offset:3px;}",
    here + " button svg{display:block;width:44px;height:44px;}",
    here + " .left{animation:" + ID + "-left " + LONG + "s linear;}",
    "@keyframes " + ID + "-left{from{stroke-dashoffset:119;}}",
    here + ".calm *{animation:none!important;}",
    here + "{animation:" + ID + "-in .6s;}",
    "@keyframes " + ID + "-in{from{opacity:0;}}",
    here + ".out{opacity:0;transition:opacity .6s;}",
    "@media print{" + here + "{display:none;}}",
  ].join("\n");

  // ---------------------------------------------------------------- pieces --
  var root = document.createElement("div");
  root.id = ID;
  root.className = calm ? "calm" : "";
  root.setAttribute("role", "dialog");
  root.setAttribute("aria-modal", "true");
  root.setAttribute("aria-label", "Happy New Year " + year);
  root.appendChild(style);
  add(root, "div", "beam l");
  add(root, "div", "beam r");
  var city = add(root, "canvas", "");
  var sky = add(root, "canvas", "");
  var bunting = shape(root, "svg", { class: "bunting", "aria-hidden": "true" });
  var mid = add(root, "div", "mid");
  var clock = shape(mid, "svg", { class: "clock", viewBox: "0 0 200 200", "aria-hidden": "true" });
  add(mid, "div", "year rise", String(year));
  add(mid, "div", "rule");
  add(mid, "div", "wish rise", "Happy New Year").style.animationDelay = ".25s";
  add(mid, "div", "line rise", "Here's to a year of good watching.").style.animationDelay = ".5s";
  var button = add(root, "button", "");
  button.type = "button";
  button.setAttribute("aria-label", "Close");
  var cross = shape(button, "svg", { viewBox: "0 0 44 44", fill: "none", "stroke-linecap": "round", "aria-hidden": "true" });
  shape(cross, "circle", { cx: 22, cy: 22, r: 19, stroke: "rgba(255,255,255,.28)", "stroke-width": 1.5 });
  shape(cross, "circle", { class: "left", cx: 22, cy: 22, r: 19, stroke: "#fff", "stroke-width": 2, "stroke-dasharray": 120, transform: "rotate(-90 22 22)" });
  shape(cross, "path", { d: "M16 16l12 12M28 16L16 28", stroke: "#fff", "stroke-width": 2 });

  function drawClock() {
    var defs = shape(clock, "defs", {});
    var metal = shape(defs, "linearGradient", { id: ID + "-metal", x1: 0, y1: 0, x2: 1, y2: 1 });
    [["0", "#f7f7fb"], [".45", "#a9abb8"], [".6", "#ececf3"], ["1", "#85879a"]].forEach(function (stop) {
      shape(metal, "stop", { offset: stop[0], "stop-color": stop[1] });
    });
    var steel = "url(#" + ID + "-metal)";
    shape(clock, "circle", { cx: 100, cy: 100, r: 98, fill: "#0a0f26", stroke: steel, "stroke-width": 3.5 });
    shape(clock, "circle", { cx: 100, cy: 100, r: 92, fill: "none", stroke: steel, "stroke-width": 1 });
    shape(clock, "circle", { cx: 100, cy: 100, r: 63, fill: "#060a1c", stroke: steel, "stroke-width": 3.5 });
    for (var m = 0; m < 60; m++) shape(clock, "path", { d: "M100 8.5v" + (m % 5 ? 3 : 6), stroke: "#c9cbd6", "stroke-width": m % 5 ? 0.7 : 1.8, transform: "rotate(" + m * 6 + " 100 100)" });
    ["XII", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI"].forEach(function (hour, i) {
      shape(clock, "text", { x: 100, y: 33.500, fill: "#e6e7ee", "text-anchor": "middle", "font-size": 20, "font-family": "Didot,'Bodoni 72','Times New Roman',serif", "font-weight": 700, transform: "rotate(" + i * 30 + " 100 100)" }, hour);
    });
    shape(clock, "path", { class: "hand hour", d: "M97 108L98 62L100 56L102 62L103 108z", fill: "#f2f2f7" });
    shape(clock, "path", { class: "hand minute", d: "M98 112L98.800 40L100 34L101.200 40L102 112z", fill: "#fff" });
    shape(clock, "path", { class: "play", d: "M84 74v52l44-26z", fill: "#f4f4f9", stroke: "#f4f4f9", "stroke-width": 7, "stroke-linejoin": "round" });
  }

  // drawBunting hangs pennants on a gold wire, a glowing star below every other one.
  function drawBunting(w) {
    bunting.textContent = "";
    var defs = shape(bunting, "defs", {});
    [["#f3dca6", "#c9962f"], ["#f4f4f9", "#a5a5b6"], ["#8a5c00", "#d9ab4a"]].forEach(function (ends, i) {
      var sheen = shape(defs, "linearGradient", { id: ID + "-flag" + i, x1: 0, y1: 0, x2: 1, y2: 0.7 });
      shape(sheen, "stop", { offset: 0.2, "stop-color": ends[0] });
      shape(sheen, "stop", { offset: 0.9, "stop-color": ends[1] });
    });
    var wire = "M0 0";
    for (var x = 0, n = 0; x < w; x += 90, n++) {
      wire += "Q" + (x + 45) + " 15 " + (x + 90) + " 0";
      var hung = shape(bunting, "g", {});
      hung.style.animationDelay = -n * 0.7 + "s";
      shape(hung, "path", { d: "M" + (x + 37) + " 6h16v13l-8 7l-8-7z", fill: "url(#" + ID + "-flag" + (n % 3) + ")" });
      if (n % 2 === 0) continue;
      var y = n % 4 === 1 ? 54 : 45;
      shape(hung, "path", { d: "M" + (x + 45) + " 25V" + (y - 6), stroke: "#d9c08a", "stroke-width": 0.8 });
      shape(hung, "circle", { cx: x + 45, cy: y, r: 13, fill: "#ffcf7d", opacity: 0.13 });
      shape(hung, "circle", { cx: x + 45, cy: y, r: 8, fill: "#ffcf7d", opacity: 0.18 });
      shape(hung, "path", { d: "M0-7L1.800-2.300L6.700-2.200L2.900.9L4.100 5.700L0 3L-4.100 5.700L-2.900.9L-6.700-2.200L-1.800-2.300z", fill: "#ffe2a6", transform: "translate(" + (x + 45) + " " + y + ")" });
    }
    shape(bunting, "path", { d: wire, fill: "none", stroke: "#b9842a", "stroke-width": 2 });
    shape(bunting, "path", { d: wire, fill: "none", stroke: "#ffe9b4", "stroke-width": 1.2, "stroke-dasharray": "1.5 3" });
  }

  // drawCity draws the stars and the skyline. Its measures are in 250ths of
  // the skyline's height, x from the middle of the screen.
  function drawCity(c, w, h) {
    seed = 11;
    for (var i = 0; i < (w * h) / 900; i++) {
      c.globalAlpha = 0.12 + Math.pow(chance(), 3) * 0.85;
      c.fillStyle = i % 9 ? "#fff" : "#ffd9a0";
      var dot = 0.5 + chance() * 0.8;
      c.fillRect(chance() * w, chance() * h * 0.85, dot, dot);
    }
    c.globalAlpha = 1;
    var k = (h * 0.28) / 250;
    var half = w / 2 / k;
    c.save();
    c.translate(w / 2, h);
    c.scale(k, k);
    var shade = function (y, tall, top, foot) {
      var g = c.createLinearGradient(0, y, 0, y + tall);
      g.addColorStop(0, top);
      g.addColorStop(1, foot);
      return g;
    };
    // walls is a block from the ground (or from up) to high, with its windows.
    var walls = function (x, wide, high, up, lit) {
      var tall = high - (up || 0);
      c.fillStyle = shade(-high, high, "#1d2742", "#0a1122");
      c.fillRect(x, -high, wide, tall);
      c.fillStyle = "rgba(150,180,225,.13)";
      c.fillRect(x, -high, wide, 1.2);
      c.fillRect(x, -high, 1.2, tall);
      c.fillStyle = "rgba(4,8,20,.35)";
      c.fillRect(x + wide * 0.72, -high, wide * 0.28, tall);
      for (var row = -high + 5; row < -high + tall - 5; row += 6.4) {
        var floor = lit * (0.35 + chance() * 1.1); // some floors have more light on
        for (var col = x + 3.5; col < x + wide - 4; col += 4.4) {
          var on = chance() < floor;
          c.fillStyle = on ? ["#ffd27d", "#f0a64c", "#ffe6b3"][Math.floor(chance() * 3)] : "#7f9bc8";
          c.globalAlpha = on ? 0.3 + chance() * 0.6 : 0.08;
          c.fillRect(col, row, 1.8, 3.1);
        }
      }
      c.globalAlpha = 1;
      // Light from the street on its foot.
      if (!up) {
        c.fillStyle = shade(-34, 34, "rgba(255,170,80,0)", "rgba(255,170,80,.2)");
        c.fillRect(x, -34, wide, 34);
      }
    };
    var part = function (fill, points) {
      c.fillStyle = fill;
      c.beginPath();
      points.forEach(function (p) {
        c.lineTo(p[0], p[1]);
      });
      c.fill();
    };
    // glow lights a part of a building from below.
    var glow = function (x, wide, y, tall) {
      c.fillStyle = shade(y, tall, "rgba(255,180,90,0)", "rgba(255,180,90,.62)");
      c.fillRect(x, y, wide, tall);
    };
    var steps = function (x, wide, high, lit) {
      walls(x, wide, high, 0, lit);
      walls(x + wide * 0.14, wide * 0.72, high + 20, high, lit);
      glow(x + wide * 0.14, wide * 0.72, -high - 20, 20);
      walls(x + wide * 0.3, wide * 0.4, high + 34, high + 20, lit);
      glow(x + wide * 0.3, wide * 0.4, -high - 34, 14);
    };
    var needle = function (x, wide, high) {
      steps(x, wide, high, 0.55);
      var m = x + wide / 2;
      part(shade(-high - 84, 50, "#e8c27a", "#8a5a24"), [[m - wide * 0.2, -high - 34], [m - wide * 0.09, -high - 62], [m, -high - 84], [m + wide * 0.09, -high - 62], [m + wide * 0.2, -high - 34]]);
      part("#e9d9b0", [[m - 0.8, -high - 80], [m, -high - 112], [m + 0.8, -high - 80]]);
    };
    var dome = function (x, wide, high) {
      walls(x, wide, high, 0, 0.35);
      var m = x + wide / 2;
      walls(m - wide * 0.3, wide * 0.6, high + 10, high, 0.9);
      c.fillStyle = shade(-high - 10 - wide * 0.32, wide * 0.32, "#41506f", "#222c47");
      c.beginPath();
      c.ellipse(m, -high - 10, wide * 0.3, wide * 0.32, 0, Math.PI, 0);
      c.fill();
      part("#d9b06a", [[m - 2.5, -high - 9 - wide * 0.32], [m, -high - 26 - wide * 0.32], [m + 2.5, -high - 9 - wide * 0.32]]);
    };
    var hall = function (x) {
      // A town hall: two gabled wings and a clock tower between them.
      [[x, 44], [x + 84, 44]].forEach(function (wing) {
        walls(wing[0], wing[1], 84, 0, 0.45);
        part(shade(-124, 40, "#33405f", "#1a2440"), [[wing[0] - 2, -84], [wing[0] + 22, -124], [wing[0] + 46, -84]]);
      });
      walls(x + 40, 48, 100, 0, 0.5);
      walls(x + 49, 30, 172, 100, 0.25);
      glow(x + 49, 30, -172, 46);
      part(shade(-228, 56, "#4a5878", "#1f2946"), [[x + 46, -172], [x + 64, -228], [x + 82, -172]]);
      part("#e3c88f", [[x + 63.300, -226], [x + 64, -246], [x + 64.700, -226]]);
      [49, 79].forEach(function (at) {
        part("#38445f", [[x + at - 3, -172], [x + at, -188], [x + at + 3, -172]]);
      });
      c.fillStyle = "#ffe3a3";
      c.shadowColor = "#ffb95c";
      c.shadowBlur = 16 * k;
      c.beginPath();
      c.arc(x + 64, -153, 10, 0, 6.3);
      c.fill();
      c.shadowBlur = 0;
      c.strokeStyle = "#5a3b12";
      c.lineWidth = 1.3;
      c.beginPath();
      c.moveTo(x + 64, -153);
      c.lineTo(x + 64, -160.500);
      c.moveTo(x + 64, -153);
      c.lineTo(x + 64, -158);
      c.stroke();
    };
    // A big wheel, for a city of its own.
    var wheel = function (x, r) {
      var y = -r - 14;
      c.strokeStyle = "rgba(210,190,150,.55)";
      c.lineWidth = 1;
      c.beginPath();
      for (var a = 0; a < 12; a++) {
        c.moveTo(x, y);
        c.lineTo(x + Math.cos(a * 0.5236) * r, y + Math.sin(a * 0.5236) * r);
      }
      c.moveTo(x - r * 0.55, 0);
      c.lineTo(x, y);
      c.lineTo(x + r * 0.55, 0);
      c.stroke();
      c.lineWidth = 2;
      c.beginPath();
      c.arc(x, y, r, 0, 6.3);
      c.stroke();
      for (var lamp = 0; lamp < 24; lamp++) {
        c.fillStyle = lamp % 2 ? "#ffd27d" : "#fff1cf";
        c.fillRect(x + Math.cos(lamp * 0.2618) * r - 1.3, y + Math.sin(lamp * 0.2618) * r - 1.3, 2.6, 2.6);
      }
    };
    // Far away: shapes only.
    for (var far = -half; far < half; far += 26 + chance() * 20) {
      c.fillStyle = "rgba(34,56,90,.6)";
      c.fillRect(far, -(60 + chance() * 70), 24 + chance() * 20, 140);
    }
    // Houses between the tall ones, all along.
    for (var x = -half - 20; x < half; ) {
      var wide = 34 + chance() * 34;
      var kind = chance();
      if (kind < 0.14) dome(x, wide + 14, 46 + chance() * 14);
      else if (kind < 0.3) steps(x, wide, 62 + chance() * 34, 0.45);
      else walls(x, wide, 46 + chance() * 56, 0, 0.42);
      x += wide + (kind < 0.14 ? 18 : 3);
    }
    wheel(268, 46);
    walls(-392, 58, 150, 0, 0.4);
    walls(-320, 46, 112, 0, 0.5);
    dome(-262, 66, 66);
    hall(-172);
    needle(20, 48, 132);
    steps(98, 60, 86, 0.6);
    steps(174, 52, 142, 0.5);
    walls(340, 78, 128, 0, 0.62);
    dome(432, 62, 62);
    // The dark in front.
    c.fillStyle = shade(-22, 22, "rgba(12,15,32,0)", "rgba(12,15,32,.95)");
    c.fillRect(-half, -22, 2 * half, 22);
    c.restore();
  }

  // ------------------------------------------------------------- fireworks --
  var paper = [];
  for (var p = 0; p < 70; p++) paper.push([chance(), chance(), 0.02 + chance() * 0.035, chance() * 6.3, p % 3 ? GOLD : SILVER]);

  function drawSky() {
    var w = root.clientWidth;
    var h = root.clientHeight;
    var c = sky.getContext("2d");
    if (!c) return;
    c.clearRect(0, 0, w, h);
    c.lineCap = "round";
    paper.forEach(function (bit) {
      var y = (bit[1] + bit[2] * time) % 1;
      c.save();
      c.translate(bit[0] * w + Math.sin(time * 0.8 + bit[3]) * 10, y * h);
      c.rotate(bit[3] + time);
      c.globalAlpha = 0.65;
      c.fillStyle = bit[4] === GOLD ? "#d9a13f" : "#e8ecf5";
      c.fillRect(-2, -1.2, 4, 2.4 * Math.abs(Math.cos(time * 1.6 + bit[3])) + 0.4);
      c.restore();
    });
    BURSTS.forEach(function (b, n) {
      var age = time - b[0];
      if (age < -CLIMB || age > LIFE) return;
      var x = b[1] * w;
      var y = b[2] * h;
      var size = b[3] * Math.min(h, w * 1.5);
      if (age < 0) {
        if (!n) return; // the clock needs no rocket
        var at = function (when) {
          var left = Math.min(1, -when / CLIMB);
          return y + (h * 0.86 - y) * left * left;
        };
        c.strokeStyle = AMBER;
        c.lineWidth = 1.6;
        c.globalAlpha = 0.7;
        c.beginPath();
        c.moveTo(x, at(age - 0.1));
        c.lineTo(x, at(age));
        c.stroke();
        return;
      }
      var left = 1 - age / LIFE;
      var glow = c.createRadialGradient(x, y, 0, x, y, size);
      glow.addColorStop(0, b[4]);
      glow.addColorStop(0.4, b[4] + "44");
      glow.addColorStop(1, b[4] + "00");
      c.fillStyle = glow;
      c.globalAlpha = 0.3 * left * left * left;
      c.fillRect(x - size, y - size, 2 * size, 2 * size);
      // A ring of sparks that fly fast, are slowed by the air and sink a little.
      var sparks = n ? 76 : 120;
      c.beginPath();
      for (var i = 0; i < sparks; i++) {
        if (left < 0.4 && Math.sin(age * 15 + i * 2.4) < 0) continue; // twinkles out
        var way = ((i + spread(i)) * 6.2832) / sparks;
        var far = size * (0.88 + 0.2 * spread(i + 200));
        [Math.max(0, age - 0.17), age].forEach(function (when, end) {
          var out = far * (1 - Math.exp(-2.5 * when));
          c[end ? "lineTo" : "moveTo"](x + Math.cos(way) * out, y + Math.sin(way) * out + size * 0.05 * when * when);
        });
      }
      c.strokeStyle = b[4];
      c.globalAlpha = 0.22 * Math.min(1, left * 2);
      c.lineWidth = 5;
      c.stroke();
      c.globalAlpha = Math.min(1, left * 1.8);
      c.lineWidth = 1.7;
      c.stroke();
    });
    c.globalAlpha = 1;
  }

  // ------------------------------------------------------------------- run --
  function fit() {
    var w = root.clientWidth;
    var h = root.clientHeight;
    var scale = Math.min(2, window.devicePixelRatio || 1);
    [city, sky].forEach(function (canvas) {
      canvas.width = Math.round(w * scale);
      canvas.height = Math.round(h * scale);
      var c = canvas.getContext("2d");
      if (c) c.setTransform(scale, 0, 0, scale, 0, 0);
    });
    var c = city.getContext("2d");
    if (c) drawCity(c, w, h);
    drawBunting(w);
    // The first burst goes off around the clock, wherever that is.
    var box = clock.getBoundingClientRect();
    BURSTS[0][2] = (box.top + box.height / 2) / h;
    drawSky();
  }

  function play(now) {
    frame = requestAnimationFrame(play);
    time += Math.min(0.1, (now - last) / 1000);
    last = now;
    if (time > LONG) return close();
    drawSky();
  }

  function onKey(e) {
    if (e.key === "Escape") close();
  }

  function close() {
    if (!done) return;
    cancelAnimationFrame(frame);
    clearTimeout(late);
    window.removeEventListener("resize", fit);
    document.removeEventListener("keydown", onKey);
    root.classList.add("out");
    setTimeout(function () {
      root.remove();
    }, 600);
    if (before && before.focus) before.focus({ preventScroll: true });
    done();
    done = null;
  }

  drawClock();
  document.body.appendChild(root);
  if (calm) time = STRIKE + 0.7;
  fit();
  button.addEventListener("click", close);
  button.focus({ preventScroll: true });
  window.addEventListener("resize", fit);
  document.addEventListener("keydown", onKey);
  if (calm) {
    late = setTimeout(close, LONG * 1000);
  } else {
    last = performance.now();
    frame = requestAnimationFrame(play);
  }
}
