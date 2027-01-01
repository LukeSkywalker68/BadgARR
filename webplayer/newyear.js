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
  var STRIKE = 2.4; // seconds until the clock strikes
  var GOLD = "#f4eba6";
  var SILVER = "#ffffff";
  var AMBER = "#ffbe6b";
  // Each firework: when it bursts, where and how large, as parts of the screen,
  // and its colour. The first goes off around the clock.
  var BURSTS = [
    [STRIKE, 0.5, 0.26, 0.31, GOLD],
    [2.45, 0.1, 0.16, 0.13, SILVER],
    [2.75, 0.9, 0.12, 0.13, GOLD],
    [3.1, 0.3, 0.07, 0.12, GOLD],
    [3.3, 0.72, 0.05, 0.12, SILVER],
    [5.4, 0.13, 0.15, 0.14, GOLD],
    [6, 0.2, 0.42, 0.1, SILVER],
    [6.3, 0.87, 0.14, 0.15, GOLD],
    [6.7, 0.66, 0.08, 0.09, AMBER],
    [7, 0.34, 0.1, 0.13, SILVER],
    [7.4, 0.9, 0.37, 0.11, GOLD],
    [7.7, 0.08, 0.28, 0.13, AMBER],
  ];
  var CLIMB = 1; // seconds a rocket takes to where it bursts
  var LIFE = 1.9; // seconds a burst lasts
  // The digits 0 to 9, 100 high: how wide each is, and its outline, from
  // Playfair Display (SIL Open Font License 1.1).
  var DIGITS = [
    [84.1, "M42.1 0Q52.4 0 60 6Q67.7 11.9 72 23.1Q76.3 34.2 76.3 50.1Q76.3 65.7 71.9 77.3Q67.5 88.9 59.7 95.4Q51.9 101.9 42 101.9Q31.7 101.9 24 96Q16.3 90 12 78.8Q7.8 67.6 7.8 51.8Q7.8 36.3 12.2 24.7Q16.6 13 24.4 6.5Q32.1 0 42.1 0zM41.6 2.5Q31.4 2.5 26.5 15.1Q21.6 27.7 21.6 51.2Q21.6 75.5 27.2 87.5Q32.8 99.4 42.5 99.4Q52.8 99.4 57.6 86.8Q62.5 74.2 62.5 50.7Q62.5 26.5 56.9 14.5Q51.2 2.5 41.6 2.5z"],
    [49.4, "M33.4 .6L33.4 85.3Q33.4 90.3 34.2 92.8Q35 95.3 37.5 96.1Q39.9 97 44.6 97.2L44.6 100Q41.7 99.7 37 99.7Q32.3 99.6 26.9 99.6Q21.3 99.6 15.9 99.7Q10.5 99.7 6.9 100L6.9 97.2Q12.7 97 15.8 96.1Q18.8 95.3 19.9 92.8Q20.9 90.3 20.9 85.3L20.9 22.7Q20.9 17.9 19.5 15.6Q18.1 13.3 14.6 12.6Q11.1 11.9 4.8 11.9L4.8 9Q15.9 7.3 22.5 5.1Q29.1 2.8 33.4 .6z"],
    [69, "M33.4 0Q40.7 0 46.5 2.6Q52.4 5.1 55.8 10Q59.3 15 59.3 22.3Q59.3 29.6 55.6 36.9Q51.9 44.2 45.7 52.1Q39.5 60 31.9 69.1Q24.4 78.3 16.6 89.3L47.6 89.3Q52.1 89.3 54.6 86.6Q57.1 83.9 57.9 76.5L61.1 76.5Q60.9 78 60.8 80.2Q60.7 82.4 60.7 84.3Q60.7 87.1 60.9 91.3Q61.1 95.6 61.6 100L31.9 100Q22.7 100 17 99.9Q11.4 99.7 6 100L6 97.2Q10.1 92.5 15.4 86.3Q20.6 80.1 26 72.7Q31.3 65.4 35.8 57.4Q40.3 49.4 43.1 41.1Q45.8 32.7 45.8 24.5Q45.8 17.3 43.7 12.5Q41.6 7.8 37.7 5.4Q33.9 3 29.1 3Q24.2 3 19.7 5.4Q15.1 7.8 13.3 12.5Q16.5 13 18.9 14.8Q21.3 16.5 21.3 19.8Q21.3 23 19.1 25Q16.9 27 13.7 27Q10.1 27 8.2 24.7Q6.4 22.3 6.4 19.4Q6.4 17.2 7.5 14.4Q8.7 11.6 11.2 8.9Q15.7 4 21.5 2Q27.4 0 33.4 0z"],
    [74.1, "M37.3 0Q48.2 0 55 5.6Q61.8 11.2 61.8 20.8Q61.8 27.7 57.8 33.2Q53.9 38.6 48 42.3Q42.1 46 36.1 47.6Q44 47.9 51.1 50.8Q58.2 53.7 62.6 59.3Q67 64.8 67 73.4Q67 80.2 64.2 85.5Q61.4 90.7 56.4 94.4Q51.5 98.1 44.9 100Q38.4 101.9 30.9 101.9Q24.1 101.9 19.6 100.3Q15.1 98.8 12.6 97.1Q9.7 95.2 7.9 92.6Q6.1 90 6.1 87.1Q6.1 83.9 8.2 81.9Q10.2 79.8 13.6 79.8Q16.6 79.8 18.8 81.7Q21.1 83.7 21.1 87.3Q21.1 90.2 19.5 92Q17.9 93.8 15.2 94.3Q16.5 96.4 21 98Q25.5 99.6 30.7 99.6Q38.5 99.6 43.6 96.2Q48.8 92.8 51.3 87Q53.9 81.2 53.9 74.2Q53.9 62.7 48.1 56.2Q42.2 49.7 32.7 48.9Q30.5 49.7 29.3 50.2Q28.1 50.7 27 50.7Q25.6 50.7 24.9 50Q24.1 49.3 24.1 48.5Q24.1 47.6 24.9 47Q25.8 46.3 27.3 46.3Q28.5 46.3 29.8 46.5Q31 46.8 32.4 47.1Q41 45.3 44.7 38.7Q48.3 32.1 48.3 23.7Q48.3 14.1 44.4 8.7Q40.4 3.2 32.7 3.2Q27.7 3.2 22.8 5.5Q17.9 7.8 15.8 12.5Q19 13 21.4 14.8Q23.8 16.5 23.8 19.8Q23.8 23 21.6 25Q19.4 27 16.2 27Q12.6 27 10.7 24.7Q8.9 22.3 8.9 19.5Q8.9 17.2 10.1 14.3Q11.4 11.5 13.7 8.9Q17.9 4.3 24.2 2.1Q30.6 0 37.3 0z"],
    [74.7, "M50.7 0L52.9 0L52.9 65.1L70.4 65.1L70.4 74.4L52.9 74.4L52.9 85.3Q52.9 90.3 53.7 92.8Q54.6 95.3 57 96.1Q59.4 97 64.1 97.2L64.1 100Q61.2 99.7 56.5 99.7Q51.8 99.6 46.4 99.6Q40.9 99.6 35.5 99.7Q30.1 99.7 26.5 100L26.5 97.2Q32.3 97 35.3 96.1Q38.4 95.3 39.4 92.8Q40.4 90.3 40.4 85.3L40.4 74.4L2.4 74.4L2.4 71.6zM40.4 65.1L40.4 19.4L9.8 65.1z"],
    [70.1, "M57.9 -5Q57.8 -3.5 57.6 -1.2Q57.5 1.1 57.5 2.8Q57.5 4.8 57.7 7.3Q57.9 9.8 58.4 12.6L15.7 12.6L14.4 45.8Q18.7 43.1 23.5 41.9Q28.3 40.7 33.4 40.7Q41 40.7 48 43.8Q55 47 59.5 53.3Q64 59.7 64 69.5Q64 80.1 59.3 87.3Q54.7 94.6 47 98.3Q39.2 101.9 29.5 101.9Q24.5 101.9 20.7 100.7Q16.9 99.4 14.1 97.8Q10.1 95.4 8.2 92.5Q6.2 89.6 6.2 87.1Q6.2 83.9 8.3 81.9Q10.4 79.8 13.6 79.8Q16.8 79.8 19 81.7Q21.2 83.7 21.2 87.3Q21.2 90.2 19.6 92Q18 93.8 15.4 94.3Q16.5 96.4 20.6 98Q24.8 99.6 29.1 99.6Q33.7 99.6 37.6 98.1Q41.6 96.5 44.5 93Q47.4 89.5 49 83.7Q50.6 78 50.6 69.7Q50.6 60.2 47.9 54.5Q45.2 48.8 40.7 46.1Q36.3 43.5 31.2 43.5Q28.1 43.5 23.1 44.7Q18.1 45.8 13.7 49L11.5 48.1L13.3 1.4Q16.1 1.9 19.5 1.9L45.3 1.9Q50.1 1.9 52.5 .4Q54.8 -1.1 55.5 -5z"],
    [77.4, "M45 0Q47.5 0 49.9 .3Q52.2 .7 54.4 1.3Q56.5 1.9 58.2 2.9Q60.9 4.3 63.5 6.9Q66.1 9.6 66.1 13.2Q66.1 16.2 63.9 18.4Q61.6 20.6 58.4 20.6Q55.4 20.6 53.2 18.6Q51 16.6 51 13.6Q51 11.1 52.5 9Q54 6.9 56.6 5.8Q55 3.9 51.3 3.1Q47.6 2.4 44.9 2.4Q40.3 2.4 36.1 4.6Q31.9 6.9 28.5 12.7Q25.2 18.4 23.3 28.4Q21.3 38.4 21.3 53.7Q21.3 55.7 21.3 57.5Q22.4 53.3 24.2 50.1Q27.7 43.6 33 40.8Q38.2 38 44.2 38Q51.1 38 57.2 41.3Q63.3 44.7 67 51.6Q70.8 58.4 70.8 68.8Q70.8 79.8 66.6 87.1Q62.3 94.5 55.3 98.2Q48.2 101.9 39.6 101.9Q24.4 101.9 16.1 90.2Q7.9 78.4 7.9 56Q7.9 38.6 12.6 26.1Q17.3 13.6 25.7 6.8Q34.1 0 45 0zM21.7 65.8Q22 71.9 23 76.6Q24.5 85.5 27.2 90.4Q29.9 95.3 33.3 97.2Q36.7 99.2 40.2 99.2Q44.9 99.2 48.8 96.3Q52.6 93.4 55 86.7Q57.3 80.1 57.3 69.1Q57.3 54 53 47.4Q48.6 40.7 41.8 40.7Q39.3 40.7 36.3 41.8Q33.2 42.9 30.3 45.8Q27.3 48.8 24.9 54.2Q22.9 58.7 21.7 65.8z"],
    [65.8, "M65 1.9L65 4.8Q62 10.5 58.2 17.2Q54.3 24 50.2 31.6Q46.1 39.3 42.6 47.8Q39.1 56.2 36.9 65.3Q34.8 74.4 34.9 83.9Q34.9 87.3 35.2 90Q35.5 92.7 35.5 94.9Q35.5 97.9 33.7 99.9Q31.9 101.9 28.9 101.9Q25.8 101.9 24.2 99.6Q22.7 97.2 22.7 94.2Q22.7 84.8 25.5 75.2Q28.3 65.7 32.8 56.2Q37.3 46.7 42.6 37.6Q47.9 28.5 53.2 20.2Q55.7 16.3 57.9 12.6L21.7 12.6Q15 12.6 11.6 15.4Q8.3 18.1 7.6 25.1L4.4 25.1Q4.8 20.6 4.8 14.1Q4.8 12.3 4.6 8.9Q4.4 5.5 3.9 1.9Q8.6 2.1 14.4 2.2Q20.2 2.4 26 2.4L36 2.4Q46.3 2.4 52.6 2.2Q59 2.1 65 1.9z"],
    [77.8, "M40 0Q47 0 52.8 2.1Q58.6 4.3 62.1 8.5Q65.7 12.7 65.7 19Q65.7 27.4 59.4 33.9Q53.9 39.6 45.4 44.6Q46.1 45 47 45.4Q53 49.3 58.6 53.5Q64.1 57.8 67.6 63.1Q71.1 68.4 71.1 75.5Q71.1 83.4 66.8 89.3Q62.5 95.3 55 98.6Q47.5 101.9 38 101.9Q29.9 101.9 22.9 99.4Q15.8 96.8 11.4 91.6Q6.9 86.4 6.9 78.7Q6.9 71.5 10.7 65.7Q14.4 60 20.6 55.5Q25.8 51.9 32 49.2Q27.8 46.3 24.1 43.2Q18.7 38.9 15.3 33.7Q11.9 28.4 11.9 21.6Q11.9 15.1 15.7 10.2Q19.4 5.4 25.8 2.7Q32.1 0 40 0zM34.3 50.7Q26.5 55.4 23 61.8Q19.1 68.7 19.1 76.6Q19.1 82.5 21.1 87.7Q23.1 92.9 27.5 96.2Q31.9 99.4 38.8 99.4Q44.2 99.4 48.8 97.4Q53.5 95.3 56.4 91.2Q59.3 87.1 59.3 81.3Q59.3 74.5 55.9 69.4Q52.5 64.3 47.1 59.9Q41.7 55.5 35.6 51.5Q34.9 51.1 34.3 50.7zM43.2 43.2Q47 40.4 49.3 37.4Q52.1 33.8 53.3 29.6Q54.6 25.3 54.6 20.8Q54.6 12.6 50.4 7.5Q46.3 2.5 38.5 2.5Q31.7 2.5 27.2 6.4Q22.7 10.4 22.7 17.3Q22.7 23.8 26.2 28.7Q29.6 33.7 35.2 37.7Q39.1 40.4 43.2 43.2z"],
    [77.4, "M37.8 0Q53 0 61.3 11.8Q69.5 23.5 69.5 46Q69.5 63.2 64.8 75.8Q60.1 88.4 51.8 95.2Q43.5 101.9 32.4 101.9Q28.7 101.9 25.3 101.2Q21.9 100.4 19.3 99Q16.5 97.5 13.9 94.9Q11.4 92.2 11.4 88.8Q11.4 85.6 13.6 83.4Q15.8 81.3 19 81.3Q22 81.3 24.2 83.2Q26.5 85.2 26.5 88.4Q26.5 90.9 24.9 92.9Q23.4 95 20.8 96.1Q22.4 97.9 26.1 98.8Q29.8 99.6 32.5 99.6Q37.1 99.6 41.3 97.3Q45.6 95 48.9 89.3Q52.2 83.5 54.2 73.5Q56.1 63.6 56.1 48.2Q56.1 46.3 56.1 44.5Q55 48.6 53.3 51.8Q49.7 58.3 44.5 61.1Q39.3 64 33.2 64Q26.3 64 20.2 60.6Q14.1 57.2 10.4 50.3Q6.6 43.5 6.6 33.1Q6.6 22.2 10.9 14.8Q15.1 7.5 22.2 3.7Q29.4 0 37.8 0zM55.7 36.1Q55.4 30.1 54.6 25.3Q52.9 16.5 50.2 11.6Q47.5 6.6 44.2 4.7Q40.9 2.8 37.3 2.8Q32.5 2.8 28.7 5.7Q24.8 8.6 22.4 15.2Q20.1 21.7 20.1 32.8Q20.1 47.9 24.4 54.6Q28.8 61.2 35.6 61.2Q38.1 61.2 41.1 60.1Q44.2 59 47.2 56.1Q50.1 53.2 52.6 47.8Q54.6 43.2 55.7 36.1z"],
  ];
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

  // sheen is a gradient in an SVG, from corner to corner or from top to bottom.
  function sheen(defs, id, down, colours) {
    var g = shape(defs, "linearGradient", { id: ID + id, x1: 0, y1: 0, x2: down ? 0 : 1, y2: 1 });
    colours.forEach(function (colour, i) {
      shape(g, "stop", { offset: i / (colours.length - 1), "stop-color": colour });
    });
    return "url(#" + ID + id + ")";
  }

  // ---------------------------------------------------------------- styles --
  // --u is a hundredth of the screen's height, less on a narrow screen (fit
  // sets it): everything but the sky is measured in it.
  var here = "#" + ID;
  var style = document.createElement("style");
  style.textContent = [
    here + "{position:fixed;inset:0;z-index:200;overflow:hidden;color:#fff;text-align:center;" +
      "background:radial-gradient(calc(var(--u)*46) calc(var(--u)*40) at 50% 24%,rgba(74,66,60,.72),rgba(62,58,66,.4) 50%,transparent),linear-gradient(#171b31,#222c45 36%,#202f4a 56%,#1a2a45 70%,#172f4e 86%,#1a2238);}",
    here + " canvas," + here + " .bunting{position:absolute;inset:0;width:100%;height:100%;}",
    here + " .beam{position:absolute;bottom:calc(var(--u)*13);left:50%;width:calc(var(--u)*24);height:calc(var(--u)*50);transform-origin:50% 100%;" +
      "background:conic-gradient(from -9deg at 50% 100%,transparent,rgba(182,196,226,.34) 7deg,rgba(182,196,226,.34) 11deg,transparent 18deg);-webkit-mask-image:linear-gradient(to top,#000,rgba(0,0,0,.75) 50%,transparent);mask-image:linear-gradient(to top,#000,rgba(0,0,0,.75) 50%,transparent);}",
    here + " .beam.l{margin-left:calc(var(--u)*-32);--turn:-11deg;animation:" + ID + "-beam 7s ease-in-out infinite alternate;}",
    here + " .beam.r{margin-left:calc(var(--u)*5.5);--turn:-20deg;animation:" + ID + "-beam 9s ease-in-out infinite alternate;}",
    here + " .beam{transform:rotate(var(--turn));}",
    "@keyframes " + ID + "-beam{to{transform:rotate(calc(var(--turn) + 24deg));}}",
    here + " .bunting g{transform-box:fill-box;transform-origin:50% 0;animation:" + ID + "-sway 3.4s ease-in-out infinite alternate;}",
    "@keyframes " + ID + "-sway{from{transform:rotate(-6deg);}to{transform:rotate(6deg);}}",
    here + " .mid{position:absolute;inset:calc(var(--u)*10) 0 calc(var(--u)*34.5);display:flex;flex-direction:column;align-items:center;justify-content:center;}",
    here + " .clock{flex:none;width:calc(var(--u)*25);height:calc(var(--u)*25);overflow:visible;filter:drop-shadow(0 calc(var(--u)*1.2) calc(var(--u)*3) rgba(6,8,20,.6));}",
    here + " .hand{transform-origin:100px 100px;opacity:0;animation:" + ID + "-hand " + STRIKE / 0.76 + "s cubic-bezier(.5,0,.3,1);}",
    here + " .minute{--from:-88deg;}",
    here + " .hour{--from:-4deg;}",
    // The hands reach twelve at STRIKE, 76% of the way, and go.
    "@keyframes " + ID + "-hand{0%,14%{opacity:1;transform:rotate(var(--from));}76%,86%{opacity:1;transform:none;}100%{opacity:0;}}",
    here + " .play{transform-origin:100px 100px;animation:" + ID + "-play .5s " + (STRIKE + 0.4) + "s backwards;}",
    "@keyframes " + ID + "-play{from{opacity:0;transform:scale(.4);}}",
    here + " .year{flex:none;height:calc(var(--u)*10.4);margin-top:calc(var(--u)*5.6);overflow:visible;filter:drop-shadow(0 2px 10px rgba(10,14,34,.5));}",
    here + " .wish{margin-top:calc(var(--u)*4.7);font:700 calc(var(--u)*4.6)/1.1 Roboto,system-ui,-apple-system,'Segoe UI',Arial,sans-serif;letter-spacing:.075em;padding-left:.075em;white-space:nowrap;text-transform:uppercase;" +
      "background:linear-gradient(90deg,#fff 12%,#c9c8d2 58%,#8d8b97);-webkit-background-clip:text;background-clip:text;color:transparent;filter:drop-shadow(0 0 14px rgba(170,195,240,.28));}",
    here + " .rise{animation:" + ID + "-rise .9s backwards;}",
    "@keyframes " + ID + "-rise{from{opacity:0;transform:translateY(18px);}}",
    here + " button{position:absolute;left:50%;bottom:max(calc(var(--u)*5),env(safe-area-inset-bottom));width:44px;height:44px;margin-left:-22px;padding:0;border:0;border-radius:50%;background:radial-gradient(#1d1c1f 18.500px,transparent 19.500px);cursor:pointer;}",
    here + " button:focus-visible{outline:2px solid #fff;outline-offset:2px;}",
    here + " button svg{display:block;width:44px;height:44px;}",
    here + " .left{animation:" + ID + "-left " + LONG + "s linear;}",
    "@keyframes " + ID + "-left{from{stroke-dashoffset:110;}}",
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
  drawYear(shape(mid, "svg", { class: "year rise", "aria-hidden": "true" }));
  add(mid, "div", "wish rise", "Happy New Year").style.animationDelay = ".25s";
  var button = add(root, "button", "");
  button.type = "button";
  button.setAttribute("aria-label", "Close");
  var cross = shape(button, "svg", { viewBox: "0 0 44 44", fill: "none", "stroke-linecap": "round", "aria-hidden": "true" });
  shape(cross, "circle", { cx: 22, cy: 22, r: 15.5, stroke: "#b9b8bd", "stroke-width": 1.6 });
  shape(cross, "circle", { class: "left", cx: 22, cy: 22, r: 17.5, stroke: "#fff", "stroke-width": 2, "stroke-dasharray": 110, transform: "rotate(-90 22 22)" });
  shape(cross, "path", { d: "M16 16l12 12M28 16L16 28", stroke: "#fff", "stroke-width": 1.8 });

  function drawYear(svg) {
    var fill = sheen(shape(svg, "defs", {}), "-digits", true, ["#f3f7ff", "#eef4ff", "#dfe3ee", "#b6b4bf"]);
    var x = 0;
    String(year).split("").forEach(function (digit) {
      var d = DIGITS[digit];
      // The fill goes by each digit's own height, which is the same for all.
      shape(svg, "path", { d: d[1], fill: fill, transform: "translate(" + x + " 0)" });
      x += d[0] + 4;
    });
    svg.setAttribute("viewBox", "0 0 " + (x - 4) + " 102");
  }

  function drawClock() {
    var defs = shape(clock, "defs", {});
    var steel = sheen(defs, "-steel", false, ["#ffffff", "#9a9ca6", "#f2f2f5", "#77798a", "#dcdce2"]);
    var white = sheen(defs, "-white", true, ["#ffffff", "#c9c9d1"]);
    var ring = function (r, width, stroke, fill) {
      shape(clock, "circle", { cx: 100, cy: 100, r: r, fill: fill || "none", stroke: stroke, "stroke-width": width });
    };
    var at = function (hour) {
      return "rotate(" + hour * 30 + " 100 100)";
    };
    ring(97.6, 4, "#4a4b50", "#050a22");
    ring(99.2, 1.6, steel);
    ring(93.4, 1.5, steel);
    ring(88.4, 0.9, steel);
    // Stars on the dial.
    for (var s = 0; s < 260; s++) {
      var far = Math.sqrt(chance()) * 86;
      var way = chance() * 6.3;
      shape(clock, "circle", { cx: (100 + Math.cos(way) * far).toFixed(1), cy: (100 + Math.sin(way) * far).toFixed(1), r: (0.14 + chance() * 0.28).toFixed(2), fill: s % 3 ? "#8fa0c8" : "#ffe2b0", opacity: (0.25 + chance() * 0.7).toFixed(2) });
    }
    for (var m = 0; m < 60; m++) shape(clock, "path", { d: m % 5 ? "M100 7v4" : "M100 6.200v5.8", stroke: "#d7d8de", "stroke-width": m % 5 ? 0.6 : 2, transform: "rotate(" + m * 6 + " 100 100)" });
    // The hours, each between two bars: thick and thin strokes of I, V and X.
    var WIDE = { I: 5.6, V: 10.4, X: 10.4 };
    ["XII", "I", "II", "III", "IIII", "V", "VI", "VII", "VIII", "IX", "X", "XI"].forEach(function (hour, i) {
      var long = 0;
      var thick = "";
      var thin = "";
      hour.split("").forEach(function (sign) {
        var x = long;
        long += WIDE[sign];
        if (sign === "I") thick += "M" + (x + 2.8) + " 0V19";
        else if (sign === "V") (thick += "M" + (x + 2.4) + " 0L" + (x + 5.5) + " 19"), (thin += "M" + (x + 8.6) + " 0L" + (x + 5.8) + " 19");
        else (thick += "M" + (x + 2.2) + " 0L" + (x + 8.2) + " 19"), (thin += "M" + (x + 8.4) + " 0L" + (x + 2) + " 19");
      });
      var g = shape(clock, "g", { fill: "none", stroke: "#e9e9ee", transform: at(i) + " translate(" + (100 - long / 2) + " 13.8)" });
      shape(g, "path", { d: thick, stroke: "#20242f", "stroke-width": 3.3, transform: "translate(.5 .7)" });
      shape(g, "path", { d: thick, "stroke-width": 2.8 });
      shape(g, "path", { d: thin, "stroke-width": 1.1 });
      shape(g, "path", { d: "M0 0H" + long + "M0 19H" + long, "stroke-width": 1.1 });
    });
    ring(64, 4.6, "#12141c");
    ring(64, 3.6, steel);
    ring(63, 0.5, "rgba(255,255,255,.7)");
    shape(clock, "path", { d: "M100 .6l1.3 2.7 3 .300-2.2 2 .600 2.9-2.7-1.5-2.7 1.5 .600-2.9-2.2-2 3-.300z", fill: "#f4f4f7" });
    shape(clock, "path", { class: "hand hour", d: "M97.3 106V50q0-2.7 2.7-2.7t2.7 2.7V106q0 2.7-2.7 2.7t-2.7-2.7z", fill: white });
    shape(clock, "path", { class: "hand minute", d: "M98.2 112L98.8 21Q100 19 101.2 21L101.8 112Q100 114 98.2 112z", fill: "#f4f4f8" });
    shape(clock, "circle", { class: "hand", cx: 100, cy: 100, r: 5.2, fill: "#eeeef2" });
    shape(clock, "path", { class: "play", d: "M84 74v52l44-26z", fill: "#f4f4f9", stroke: "#f4f4f9", "stroke-width": 7, "stroke-linejoin": "round" });
  }

  // drawBunting hangs pennants on a golden rope, a glowing star below every
  // other one.
  function drawBunting(w, h, size) {
    bunting.textContent = "";
    var defs = shape(bunting, "defs", {});
    var cloth = [
      ["#dcb877", "#a67c36"], ["#f6f6fa", "#8e8e9c"], ["#8a5f12", "#a87a24", "#7a520c"], ["#b9924a", "#ecd9ae", "#b08438"], ["#d9d9e2", "#ffffff", "#b9b9c6"], ["#7d5510", "#d8b26a", "#8f6418"],
    ].map(function (colours, i) {
      return sheen(defs, "-flag" + i, false, colours);
    });
    var glow = shape(defs, "radialGradient", { id: ID + "-glow" });
    [0.42, 0.24, 0.08, 0].forEach(function (much, i) {
      shape(glow, "stop", { offset: i / 3, "stop-color": "#f0c680", "stop-opacity": much });
    });
    bunting.setAttribute("viewBox", "0 0 " + w / size + " " + h / size);
    var rope = "M0 0";
    for (var x = 0, n = 0; x < w / size; x += 27.5, n++) {
      rope += "q13.750 11 27.5 0";
      var hung = shape(bunting, "g", {});
      hung.style.animationDelay = -n * 0.7 + "s";
      var mid = x + 13.75;
      if (n % 2) {
        var y = n % 4 === 1 ? 54 : 44;
        shape(hung, "path", { d: "M" + mid + " 22V" + (y - 6), stroke: "#a8977c", "stroke-width": 0.9 });
        shape(hung, "circle", { cx: mid, cy: y, r: 17, fill: "url(#" + ID + "-glow)" });
        shape(hung, "path", { d: "M0-7.200L2-2.400L7-2L3.2 1.300L4.4 6.200L0 3.500L-4.4 6.200L-3.2 1.300L-7-2L-2-2.400z", fill: "#dfc491", transform: "translate(" + mid + " " + y + ")" });
      }
      shape(hung, "path", { d: "M" + (mid - 8.2) + " 5.200q8.2 2 16.4 0l-.600 13-7.6 6.8-7.6-6.800z", fill: cloth[(n * 5 + (n >> 2)) % 6] });
    }
    shape(bunting, "path", { d: rope, fill: "none", stroke: "#8a5f1c", "stroke-width": 2.2 });
    shape(bunting, "path", { d: rope, fill: "none", stroke: "#ecd094", "stroke-width": 1.5, "stroke-dasharray": "2.4 2.4" });
  }

  // drawCity draws the skyline and the stars behind it. It is measured from
  // the middle of the screen and up from its bottom; the tallest are 270 high.
  function drawCity(c, w, h, k) {
    var half = w / 2 / k;
    seed = 29;
    c.save();
    c.translate(w / 2, h);
    c.scale(k, k);

    // fall is a fill from top to foot, in colours an even way apart.
    var fall = function (top, foot, colours) {
      var g = c.createLinearGradient(0, top, 0, foot);
      colours.forEach(function (colour, i) {
        g.addColorStop(i / (colours.length - 1), colour);
      });
      return g;
    };
    var box = function (x, top, wide, foot, fill) {
      c.fillStyle = typeof fill === "string" ? fill : fall(top, foot, fill);
      c.fillRect(x, top, wide, foot - top);
    };
    var area = function (fill, points) {
      c.fillStyle = fill;
      c.beginPath();
      for (var i = 0; i < points.length; i += 2) c.lineTo(points[i], points[i + 1]);
      c.fill();
    };
    // flood is light thrown up a wall from its foot, with the lit ledge below.
    var flood = function (x, top, wide, foot, much) {
      box(x, top, wide, foot, ["rgba(255,172,84,0)", "rgba(255,172,84," + much * 0.35 + ")", "rgba(255,196,116," + much + ")"]);
      box(x - 0.8, foot - 0.9, wide + 1.6, foot, "rgba(255,222,156," + Math.min(1, much * 1.2) + ")");
    };
    // wall is a block between top and foot with piers and windows; lit is how
    // many of them have light on.
    var wall = function (x, top, wide, foot, lit, colours) {
      box(x, top, wide, foot, colours || ["#222a3d", "#182033", "#121929"]);
      var step = wide / Math.max(1, Math.round(wide / 5.4));
      for (var p = x; p < x + wide - 1; p += step) {
        box(p, top, 1.1, foot, "rgba(150,160,200,.1)");
        box(p + step - 1, top, 1, foot, "rgba(3,5,14,.3)");
      }
      for (var row = top + 5.5; row < foot - 5; row += 8.4) {
        var floor = lit * (0.3 + chance() * 1.3); // some floors have more light on
        for (var col = x + step * 0.5 - 1.1; col < x + wide - 1; col += step) {
          var on = chance() < floor;
          if (on) box(col - 0.8, row - 0.8, 3.6, row + 4.4, "rgba(255,190,100,.16)");
          c.globalAlpha = on ? 0.5 + chance() * 0.5 : 1;
          box(col, row, 2, row + 3.6, on ? ["#ffdf9c", "#ffc46a", "#eda957"][Math.floor(chance() * 3)] : "rgba(5,8,18,.45)");
          c.globalAlpha = 1;
        }
      }
      box(x + wide * 0.76, top, wide * 0.24, foot, "rgba(4,6,18,.26)");
      box(x, top, wide, top + 0.9, "rgba(176,190,226,.34)");
      box(x, top, 0.6, foot, "rgba(150,170,214,.2)");
    };
    // bloom is the glow of a lit part on all around it.
    var bloom = function (x, y, r, much) {
      var g = c.createRadialGradient(x, y, 0, x, y, r);
      g.addColorStop(0, "rgba(255,178,96," + much + ")");
      g.addColorStop(0.5, "rgba(255,168,90," + much * 0.3 + ")");
      g.addColorStop(1, "rgba(255,160,80,0)");
      c.fillStyle = g;
      c.fillRect(x - r, y - r, 2 * r, 2 * r);
    };
    // arch is a pointed window or doorway.
    var arch = function (x, top, wide, foot, fill) {
      c.fillStyle = typeof fill === "string" ? fill : fall(top, foot, fill);
      c.beginPath();
      c.moveTo(x, foot);
      c.lineTo(x, top + wide);
      c.quadraticCurveTo(x, top + wide * 0.35, x + wide / 2, top);
      c.quadraticCurveTo(x + wide, top + wide * 0.35, x + wide, top + wide);
      c.lineTo(x + wide, foot);
      c.fill();
    };
    // pin is a thin turret with a pointed roof, tall from its foot to its tip.
    var pin = function (x, foot, wide, tall) {
      box(x - wide / 2, foot - tall * 0.45, wide, foot, ["#2e3148", "#1a1f34"]);
      area("#262c44", [x - wide * 0.72, foot - tall * 0.45, x, foot - tall, x + wide * 0.72, foot - tall * 0.45]);
      area("rgba(150,166,205,.28)", [x - wide * 0.72, foot - tall * 0.45, x, foot - tall, x - wide * 0.2, foot - tall * 0.45]);
      box(x - 0.3, foot - tall - 4, 0.6, foot - tall, "#55607f");
    };

    // A town hall: a clock tower between two gabled wings.
    var hall = function (m) {
      var stone = ["#35333f", "#272836", "#171c2c"];
      bloom(m - 4, -182, 46, 0.3);
      box(m - 46, -112, 92, -90, ["#2a3048", "#1b2138"]); // the long roof
      box(m - 46, -112, 92, -111, "rgba(150,166,205,.3)");
      wall(m - 46, -92, 92, 0, 0.2, stone);
      [-34, 30].forEach(function (x) {
        area("#31364f", [m + x - 5, -92, m + x + 2, -110, m + x + 9, -92]);
        arch(m + x - 0.5, -103, 5, -93, ["#ffcb78", "#d9924a"]);
      });
      [-64, 64].forEach(function (x) {
        wall(m + x - 22, -98, 44, 0, 0.3, stone);
        // The gable and its tall window, lit from inside.
        area(fall(-150, -98, ["#3a3f58", "#262b42"]), [m + x - 23, -97, m + x, -150, m + x + 23, -97]);
        area("rgba(170,184,220,.3)", [m + x - 23, -97, m + x, -150, m + x - 20.5, -97]);
        area("#232840", [m + x - 15, -98, m + x, -134, m + x + 15, -98]);
        arch(m + x - 7, -128, 14, -99, ["#171b30", "#5a4532", "#c08646"]);
        [-3.6, 0, 3.6].forEach(function (bar) {
          box(m + x + bar - 0.5, -124 + Math.abs(bar), 1, -99, "#20253b");
        });
        box(m + x - 7, -112, 14, -111, "#20253b");
        box(m + x - 0.4, -158, 0.8, -149, "#5d6885");
        flood(m + x - 22, -46, 44, 0, 0.2);
        pin(m + x - 21.5, -92, 5, 44);
        pin(m + x + 21.5, -92, 5, 44);
      });
      // The tower, its right side in the dark.
      wall(m - 22, -156, 36, 0, 0, stone);
      box(m + 14, -156, 9, 0, ["#1f2338", "#10152a"]);
      [-18.5, -7.6, 3.3].forEach(function (x) {
        arch(m + x, -148, 8, -40, ["#1a1e33", "#1d2035", "#54402f", "#c98f4c"]);
        for (var slit = -136; slit < -48; slit += 11) if (chance() < 0.42) box(m + x + 2.9, slit, 2.3, slit + 5, "#ffdd98");
      });
      flood(m - 22, -96, 36, -38, 0.42);
      arch(m - 13, -32, 18, 0, ["#0d1122", "#6b4a2c"]);
      arch(m - 10, -27, 12, 0, ["#2a2130", "#e0a052"]);
      // The clock, and a little of the one on the other side.
      box(m - 24, -160, 48, -154, ["#3e3c54", "#20243a"]);
      box(m - 25, -161, 50, -160, "rgba(255,206,136,.5)");
      box(m - 23, -206, 38, -160, ["#3a3546", "#2b2a3e", "#242438"]);
      box(m + 15, -206, 9, -160, ["#232338", "#171a2e"]);
      c.fillStyle = "#ffcf85";
      c.beginPath();
      c.ellipse(m + 19.6, -182, 2.6, 11.5, 0, 0, 6.3);
      c.fill();
      c.save();
      c.shadowColor = "#ffb85c";
      c.shadowBlur = 22 * k;
      c.fillStyle = "#ffe6ad";
      c.beginPath();
      c.arc(m - 4, -182, 13, 0, 6.3);
      c.fill();
      c.restore();
      c.strokeStyle = "#4a3422";
      c.lineWidth = 1.6;
      c.stroke();
      c.lineWidth = 0.9;
      c.beginPath();
      for (var n = 0; n < 12; n++) {
        c.moveTo(m - 4 + Math.sin(n * 0.5236) * 10, -182 - Math.cos(n * 0.5236) * 10);
        c.lineTo(m - 4 + Math.sin(n * 0.5236) * 12, -182 - Math.cos(n * 0.5236) * 12);
      }
      c.moveTo(m - 4, -182);
      c.lineTo(m - 4, -189.5);
      c.moveTo(m - 4, -182);
      c.lineTo(m - 7.4, -191.5);
      c.stroke();
      box(m - 25, -210, 50, -205, ["#47435a", "#242438"]);
      // Its roof, a lit gable, the lantern and the spire.
      area(fall(-240, -209, ["#474d69", "#262b43"]), [m - 21, -209, m - 8, -240, m + 8, -240, m + 21, -209]);
      area("rgba(4,6,18,.35)", [m + 8, -240, m + 21, -209, m + 8, -209]);
      area("#333750", [m - 10, -209, m - 1, -231, m + 8, -209]);
      arch(m - 4, -223, 6, -210, ["#ffdc97", "#d8893f"]);
      [-22.5, 22.5].forEach(function (x) {
        pin(m + x, -204, 4.4, 30);
      });
      box(m - 7, -250, 14, -239, ["#33384f", "#e7ab5e"]);
      for (var post = -7; post < 7; post += 2.7) box(m + post, -250, 1, -239, "#1d2238");
      area(fall(-276, -250, ["#5b6481", "#2b3149"]), [m - 9, -250, m, -276, m + 9, -250]);
      area("rgba(4,6,18,.35)", [m, -276, m + 9, -250, m + 1, -250]);
      box(m - 0.4, -284, 0.8, -274, "#7c87a5");
    };

    // A needle of the thirties: arcs of steel with lit triangles, and a spire.
    var needle = function (m) {
      bloom(m, -222, 52, 0.26);
      wall(m - 25, -118, 50, 0, 0.5, ["#3b394c", "#4a4046", "#5a4740", "#3a3340"]);
      flood(m - 25, -116, 50, 0, 0.16);
      wall(m - 20, -172, 40, -118, 0.5, ["#3a3b50", "#4b4249"]);
      flood(m - 20, -150, 40, -118, 0.4);
      wall(m - 16, -196, 32, -172, 0.55, ["#55586e", "#6a5c58"]);
      flood(m - 16, -196, 32, -172, 0.66);
      [-20, 20].forEach(function (x) {
        area("#c9cbd6", [m + x - 3, -172, m + x * 1.14, -178, m + x + 3, -172]);
      });
      [4.4, 7, 9.6, 12, 14.2, 16].forEach(function (r, i) {
        var y = [-249, -241, -231.5, -220.5, -208.5, -196][i];
        var g = c.createLinearGradient(m - r, 0, m + r, 0);
        ["#596077", "#b9bdcb", "#747a90", "#2d334a"].forEach(function (colour, n) {
          g.addColorStop(n / 3, colour);
        });
        c.fillStyle = g;
        c.beginPath();
        c.ellipse(m, y, r, r * 1.35, 0, Math.PI, 0);
        c.lineTo(m + r, y + 9);
        c.lineTo(m - r, y + 9);
        c.fill();
        c.strokeStyle = "rgba(20,24,42,.75)";
        c.lineWidth = 0.9;
        c.stroke();
        // The triangles, along the arc.
        for (var n = -2; n <= 2; n++) {
          if (i === 0 && n) continue;
          var way = n * 0.52;
          c.save();
          c.translate(m + Math.sin(way) * r * 0.74, y - Math.cos(way) * r * 0.98);
          c.rotate(way * 0.9);
          var size = r * 0.17 + 0.5;
          c.shadowColor = "#ffc66e";
          c.shadowBlur = 5 * k;
          area("#fff0c4", [-size, size * 1.2, 0, -size * 1.5, size, size * 1.2]);
          c.restore();
        }
      });
      area(fall(-300, -250, ["#8f97ae", "#4d546c"]), [m - 2.6, -251, m - 0.5, -272, m, -300, m + 0.5, -272, m + 2.6, -251]);
    };

    // A block with a lit drum and a copper roof.
    var rotunda = function (m) {
      bloom(m, -136, 40, 0.34);
      wall(m - 35, -92, 70, 0, 0.3);
      wall(m - 27, -108, 54, 0, 0.34);
      wall(m - 20, -120, 40, 0, 0.26);
      box(m - 15, -139, 30, -120, ["#8a5a30", "#c98a44", "#ffd08a"]);
      for (var post = -15; post < 15; post += 4.3) box(m + post, -139, 1.5, -120, "#4a3226");
      box(m - 17, -141.5, 34, -138.5, ["#f0b467", "#8a5226"]);
      box(m - 21, -121, 42, -119.5, "#ffe0a0");
      c.fillStyle = fall(-155, -141, ["#e09a58", "#a8612f", "#7a4424"]);
      c.beginPath();
      c.ellipse(m, -141, 16, 11, 0, Math.PI, 0);
      c.fill();
      box(m - 2, -156, 4, -151, "#d99a56");
      area("#c98a4c", [m - 1.4, -155, m, -164, m + 1.4, -155]);
    };

    // A tall one in steps, light thrown up each of them.
    var steps = function (m, wide, high, lit) {
      bloom(m, -high - 22, 54, 0.34);
      wall(m - wide / 2, -high, wide, 0, lit);
      flood(m - wide / 2, -high + 2, wide, -high + 14, 0.1);
      var foot = -high;
      [[0.84, 24], [0.62, 42], [0.38, 50]].forEach(function (part) {
        var top = -high - part[1];
        var x = m - (wide * part[0]) / 2;
        wall(x, top, wide * part[0], foot, 0.05, ["#6b4b36", "#94633a", "#b97a40"]);
        flood(x, top, wide * part[0], foot, 0.72);
        box(x, top, wide * part[0], top + 1.2, "#f0b870");
        foot = top;
      });
    };

    // A slab with a mast, and one with a lit roof.
    var slab = function (m, wide, high) {
      wall(m - wide / 2, -high, wide, 0, 0.4);
      wall(m - wide * 0.3, -high - 12, wide * 0.6, -high, 0.1);
      box(m - 1.6, -high - 12, 3.2, 0, ["#ffe6b0", "#e6a454", "rgba(200,130,60,.2)"]);
      box(m - 0.5, -high - 44, 1, -high - 12, "#6b7591");
      bloom(m, -high - 44, 9, 0.8);
      box(m - 1, -high - 45, 2, -high - 43, "#ff8a6a");
    };
    var pyramid = function (m, wide, high) {
      bloom(m, -high - 24, 42, 0.26);
      wall(m - wide / 2, -high, wide, 0, 0.32);
      flood(m - wide / 2, -high, wide, -high + 17, 0.5);
      area(fall(-high - 40, -high, ["#3a5a60", "#4f7a78", "#b98a55"]), [m - wide / 2 - 1.5, -high, m - 4, -high - 40, m + 4, -high - 40, m + wide / 2 + 1.5, -high]);
      area("rgba(4,6,18,.3)", [m + 4, -high - 40, m + wide / 2 + 1.5, -high, m + wide * 0.16, -high]);
      box(m - 4, -high - 47, 8, -high - 39.5, ["#ffe2a4", "#e59a48"]);
      area("#5f6a84", [m - 5, -high - 47, m, -high - 58, m + 5, -high - 47]);
    };

    // A big wheel, for a city of its own.
    var wheel = function (m, r) {
      var y = -r - 26;
      c.strokeStyle = "rgba(214,194,152,.6)";
      c.lineWidth = 0.9;
      c.beginPath();
      for (var a = 0; a < 16; a++) {
        c.moveTo(m, y);
        c.lineTo(m + Math.cos(a * 0.3927) * r, y + Math.sin(a * 0.3927) * r);
      }
      c.moveTo(m - r * 0.5, 0);
      c.lineTo(m, y);
      c.lineTo(m + r * 0.5, 0);
      c.stroke();
      c.lineWidth = 1.8;
      c.beginPath();
      c.arc(m, y, r, 0, 6.3);
      c.stroke();
      for (var lamp = 0; lamp < 32; lamp++) {
        c.fillStyle = lamp % 2 ? "#ffd27d" : "#fff1cf";
        c.beginPath();
        c.arc(m + Math.cos(lamp * 0.19635) * r, y + Math.sin(lamp * 0.19635) * r, 1.5, 0, 6.3);
        c.fill();
      }
    };

    // row is a street of plain blocks across the screen.
    var row = function (low, high, wide, lit, colours) {
      for (var x = -half - 20; x < half + 10; ) {
        var b = wide * (0.7 + chance() * 0.7);
        var tall = low + chance() * (high - low);
        wall(x, -tall, b, 0, lit, colours);
        if (chance() < 0.4) wall(x + b * 0.2, -tall - 9, b * 0.6, -tall, lit, colours);
        x += b + chance() * 3;
      }
    };
    // haze lies over all that is drawn so far, thicker near the ground.
    var haze = function (colours) {
      c.globalCompositeOperation = "source-atop";
      box(-half, -300, 2 * half, 0, colours);
      c.globalCompositeOperation = "source-over";
    };

    row(64, 128, 30, 0.2, ["#3a4460", "#2c3650"]);
    haze(["rgba(28,62,100,.74)", "rgba(40,66,98,.66)", "rgba(92,80,84,.5)"]);
    row(44, 84, 34, 0.3);
    haze(["rgba(24,44,78,.4)", "rgba(28,42,70,.34)", "rgba(60,50,62,.3)"]);

    // Left and right of the four in the middle, for a wide screen.
    for (var side = 288, n = 0; side < half + 60; side += 84 + chance() * 16, n++) {
      [-1, 1].forEach(function (way) {
        var m = way * side;
        var high = chance();
        var pick = (way > 0 ? "WSPRTSPTSR" : "PSTRSPTWSP").charAt(n % 10);
        if (pick === "W") wheel(m, 50);
        else if (pick === "R") rotunda(m);
        else if (pick === "T") steps(m, 50 + high * 10, 84 + high * 46, 0.34);
        else if (pick === "P") pyramid(m, 40 + high * 10, 96 + high * 34);
        else slab(m, 38 + high * 14, 122 + high * 44);
      });
    }
    hall(-133);
    needle(12);
    rotunda(104);
    steps(192, 58, 138, 0.3);

    // In front: low roofs, and the last of the light on the street.
    for (var x = -half - 10; x < half; ) {
      var b = 26 + chance() * 30;
      var tall = 16 + chance() * 20;
      wall(x, -tall, b, 0, 0.28, ["#1b2036", "#12172a"]);
      area("#1d2339", [x - 1, -tall, x + b * 0.22, -tall - 9, x + b * 0.78, -tall - 9, x + b + 1, -tall]);
      if (chance() < 0.5) pin(x + b / 2, -tall - 6, 4, 20);
      x += b + 2;
    }
    // Strokes of a brush, light and dark.
    c.globalCompositeOperation = "source-atop";
    for (var s = 0; s < half * 2.4; s++) {
      var y = -chance() * 260;
      box((chance() * 2 - 1) * half, y, 0.5 + chance() * 1.6, y + 10 + chance() * 50, chance() < 0.5 ? "rgba(255,216,170,.035)" : "rgba(4,6,18,.07)");
    }
    haze(["rgba(20,26,50,0)", "rgba(20,26,50,0)", "rgba(20,26,50,.08)", "rgba(19,24,48,.9)"]);
    c.restore();

    // The stars, behind all of it.
    c.save();
    c.globalCompositeOperation = "destination-over";
    for (var i = 0; i < Math.min(9000, (w * h) / 190); i++) {
      var big = Math.pow(chance(), 6);
      var dot = 0.24 + chance() * 0.22 + big * 0.6;
      c.globalAlpha = 0.16 + Math.pow(chance(), 2.5) * 0.74 - big * 0.1;
      c.fillStyle = i % 7 ? "#eef2ff" : "#ffdcae";
      c.beginPath();
      c.arc(chance() * w, chance() * h * 0.9, dot, 0, 6.3);
      c.fill();
    }
    c.restore();
  }

  // ------------------------------------------------------------- fireworks --
  var paper = [];
  for (var p = 0; p < 46; p++) paper.push([chance(), chance(), 0.02 + chance() * 0.035, chance() * 6.3, p % 3 ? GOLD : SILVER]);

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
      c.fillRect(-1.6, -1.2, 3.2, 2.4 * Math.abs(Math.cos(time * 1.6 + bit[3])) + 0.4);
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
      [[6, 0.07], [4.2, 0.12], [2.7, 0.22], [1.5, 1]].forEach(function (line) {
        c.lineWidth = line[0];
        c.globalAlpha = line[1] * Math.min(1, left * 1.8);
        c.stroke();
      });
    });
    c.globalAlpha = 1;
  }

  // ------------------------------------------------------------------- run --
  function fit() {
    var w = root.clientWidth;
    var h = root.clientHeight;
    var u = Math.min(h, w * 1.75) / 100;
    var scale = Math.min(3, window.devicePixelRatio || 1);
    root.style.setProperty("--u", u + "px");
    [city, sky].forEach(function (canvas, moving) {
      // The moving one is drawn anew all the time: no finer than it needs.
      var fine = moving ? Math.min(2, scale) : scale;
      canvas.width = Math.round(w * fine);
      canvas.height = Math.round(h * fine);
      var c = canvas.getContext("2d");
      if (c) c.setTransform(fine, 0, 0, fine, 0, 0);
    });
    var c = city.getContext("2d");
    if (c) drawCity(c, w, h, u * 0.122);
    drawBunting(w, h, Math.max(0.6, Math.min(1.35, u / 7.7)));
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
