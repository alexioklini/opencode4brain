/* The greeting of an empty chat (chatview.js) and of the window's start page (app.js): »Guten Morgen,
   Anna« with a calm picture of the theme.
   The first name comes from the service (hello.go: the router's person, else the computer's account);
   without one the greeting has no name. The pictures are drawn in the theme's colours (--hello-1,
   --hello-2, --hello-glow in themes.css); hello.css moves them slowly (transform and opacity only,
   still with »Bewegung reduzieren«). Also loaded by node for the tests (module.exports). */
(function (root) {
  'use strict';

  // the time of day: 5–11 morning, 11–17 day, 17–24 evening; at night a plain »Hallo«
  // (»Gute Nacht« says goodbye in German, not hello)
  function daytime(hour) {
    var h = Number(hour);
    if (!(h >= 0 && h < 24)) h = 12;
    if (h >= 5 && h < 11) return 'Guten Morgen';
    if (h >= 11 && h < 17) return 'Guten Tag';
    if (h >= 17) return 'Guten Abend';
    return 'Hallo';
  }
  // the name as it may be shown: one or two words of letters, no markup, not too long
  function cleanName(name) {
    var n = String(name == null ? '' : name).replace(/\s+/g, ' ').trim();
    if (!n || n.length > 40 || /[<>&"'`\/\\{}\[\]()@:;=|]/.test(n) || /\d/.test(n)) return '';
    return n;
  }
  // place: 'home' for the window's start page (app.js), else the empty chat
  function greeting(hour, name, place) {
    var n = cleanName(name);
    return { title: daytime(hour) + (n ? ', ' + n : ''), sub: place === 'home' ? 'Was nehmen wir uns heute vor?' : 'Womit kann ich helfen?' };
  }

  // ---- the pictures (viewBox 0 0 96 96) ----------------------------------------------------------
  // a four-pointed star (the sparkle of the app's symbol): r its size, k how slim the waist
  function star(cx, cy, r, k) {
    var w = r * (k || 0.16);
    return 'M' + cx + ' ' + (cy - r) + 'Q' + (cx + w) + ' ' + (cy - w) + ' ' + (cx + r) + ' ' + cy +
      'Q' + (cx + w) + ' ' + (cy + w) + ' ' + cx + ' ' + (cy + r) +
      'Q' + (cx - w) + ' ' + (cy + w) + ' ' + (cx - r) + ' ' + cy +
      'Q' + (cx - w) + ' ' + (cy - w) + ' ' + cx + ' ' + (cy - r) + 'Z';
  }
  function d(delay) { return ' style="animation-delay:' + delay + 's"'; }
  // the soft light behind a picture
  var GLOW = '<radialGradient id="ha-glow"><stop offset="0" class="ha-s-glow"/><stop offset="1" class="ha-s-glow ha-s-end"/></radialGradient>';
  var FILL = '<linearGradient id="ha-fill" x1="0" y1="0" x2="1" y2="1"><stop offset="0" class="ha-s1"/><stop offset="1" class="ha-s2"/></linearGradient>';
  var VFILL = '<linearGradient id="ha-vfill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="ha-s1"/><stop offset="1" class="ha-s2"/></linearGradient>';
  function glow(cx, cy, r) { return '<circle class="ha-glow" cx="' + cx + '" cy="' + cy + '" r="' + r + '" fill="url(#ha-glow)"/>'; }

  var ART = {
    // Brain: the sparkle of the app's symbol – a big star breathing, a small one and a speck twinkling
    brain: function () {
      return '<defs>' + GLOW + FILL + '</defs>' + glow(46, 52, 46) +
        '<path class="ha-breathe" fill="url(#ha-fill)" d="' + star(42, 54, 30) + '"/>' +
        '<path class="ha-twinkle" fill="url(#ha-fill)" d="' + star(73, 23, 12) + '"/>' +
        '<path class="ha-twinkle ha-c2" d="' + star(19, 24, 5.5) + '"' + d(-3.2) + '/>';
    },
    // Warm: a sun rising slowly over the horizon, its rays glowing
    warm: function () {
      var rays = '';
      for (var a = -160; a <= -20; a += 28) {
        var t = a * Math.PI / 180, c = Math.cos(t), s = Math.sin(t);
        rays += '<line x1="' + (48 + 27 * c).toFixed(1) + '" y1="' + (60 + 27 * s).toFixed(1) + '" x2="' + (48 + 35 * c).toFixed(1) + '" y2="' + (60 + 35 * s).toFixed(1) + '"/>';
      }
      return '<defs>' + GLOW + VFILL + '<clipPath id="ha-sky"><rect x="0" y="0" width="96" height="64"/></clipPath></defs>' +
        glow(48, 58, 46) + '<g class="ha-rays ha-l1">' + rays + '</g>' +
        '<g clip-path="url(#ha-sky)"><circle class="ha-rise" cx="48" cy="60" r="19" fill="url(#ha-vfill)"/></g>' +
        '<line class="ha-l2" x1="16" y1="68" x2="80" y2="68"/><line class="ha-l2 ha-faint" x1="30" y1="77" x2="66" y2="77"/>';
    },
    // Klar: a quiet orbit – a dot circling a centre that breathes
    klar: function () {
      return '<defs>' + GLOW + '</defs>' + glow(48, 48, 44) +
        '<circle class="ha-l2 ha-ring" cx="48" cy="48" r="31" fill="none"/>' +
        '<circle class="ha-l2 ha-dash ha-spin-back" cx="48" cy="48" r="20" fill="none"/>' +
        '<circle class="ha-c1 ha-breathe" cx="48" cy="48" r="9"/>' +
        '<g class="ha-orbit"><circle class="ha-c1" cx="48" cy="17" r="4.2"/></g>';
    },
    // Fluent: three soft layers turned against each other, swaying slowly
    fluent: function () {
      // nested: the biggest at the back, each smaller one turned a little further
      var layer = function (size, rot, fill, delay) {
        var at = 48 - size / 2;
        return '<g transform="rotate(' + rot + ' 48 48)"><rect class="ha-layer' + (fill ? '' : ' ha-c2') + '" x="' + at + '" y="' + at + '" width="' + size + '" height="' + size + '" rx="' + (size * 0.3).toFixed(1) + '"' + (fill ? ' fill="url(#ha-fill)"' : '') + d(delay) + '/></g>';
      };
      return '<defs>' + GLOW + FILL + '</defs>' + glow(48, 48, 46) +
        '<g class="ha-sway">' + layer(58, 0, true, 0) + layer(42, 22, false, -3) + layer(26, 45, true, -6) + '</g>';
    },
    // Violett: a cut gem whose facets catch the light one after the other
    violett: function () {
      var f = [
        '26,36 38,22 40,36', '38,22 48,36 40,36', '38,22 58,22 48,36', '58,22 56,36 48,36', '58,22 70,36 56,36',
        '26,36 40,36 48,76', '40,36 56,36 48,76', '56,36 70,36 48,76'];
      var facets = f.map(function (pts, i) {
        return '<polygon class="ha-facet ' + (i % 2 ? 'ha-c2' : 'ha-c1') + '" points="' + pts + '"' + d(-i * 0.9) + '/>';
      }).join('');
      return '<defs>' + GLOW + '</defs>' + glow(48, 50, 46) + '<g class="ha-gem">' + facets + '</g>' +
        '<path class="ha-twinkle ha-c2" d="' + star(74, 20, 7) + '"' + d(-1.5) + '/>';
    },
    // Petrol: waves drifting through a round window
    petrol: function () {
      var wave = function (y, cls, dur) {
        var p = 'M-48 ' + y;
        for (var x = -48; x < 144; x += 24) p += 'q6 -5 12 0t12 0';
        return '<path class="ha-wave ' + cls + '" d="' + p + '" style="animation-duration:' + dur + 's"/>';
      };
      return '<defs>' + GLOW + '<clipPath id="ha-port"><circle cx="48" cy="48" r="33"/></clipPath></defs>' + glow(48, 48, 46) +
        '<circle class="ha-l2 ha-ring" cx="48" cy="48" r="34" fill="none"/>' +
        '<g clip-path="url(#ha-port)">' + wave(38, 'ha-l1', 9) + wave(50, 'ha-l1 ha-mid', 11) + wave(62, 'ha-l2', 13) + '</g>';
    },
    // Rund: round bubbles floating gently
    rund: function () {
      return '<defs>' + GLOW + FILL + '</defs>' + glow(48, 48, 46) +
        '<circle class="ha-float-a" cx="40" cy="46" r="22" fill="url(#ha-fill)"/>' +
        '<circle class="ha-float-b ha-c2 ha-soft" cx="63" cy="36" r="13"/>' +
        '<circle class="ha-float-c ha-c1 ha-faint" cx="60" cy="65" r="9"/>';
    },
    // Graphit: a grid of points, a light running diagonally across it
    graphit: function () {
      var dots = '';
      for (var i = 0; i < 5; i++) {
        for (var j = 0; j < 5; j++) {
          var x = 24 + j * 12, y = 24 + i * 12;
          dots += '<circle class="ha-c2 ha-faint" cx="' + x + '" cy="' + y + '" r="2.4"/>' +
            '<circle class="ha-dot ha-c1" cx="' + x + '" cy="' + y + '" r="2.8"' + d(((i + j) * 0.32 - 8).toFixed(2)) + '/>';
        }
      }
      return '<defs>' + GLOW + '</defs>' + glow(48, 48, 44) + dots;
    },
  };
  function art(theme) {
    var draw = ART[theme] || ART.brain;
    return '<svg viewBox="0 0 96 96" xmlns="http://www.w3.org/2000/svg" focusable="false" aria-hidden="true">' + draw() + '</svg>';
  }

  var api = { greeting: greeting, daytime: daytime, cleanName: cleanName, art: art, themes: Object.keys(ART) };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.brainHello = api;
})(typeof window !== 'undefined' ? window : this);
