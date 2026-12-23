/* The bar above the chat fits its width (drawChatBar in app.js): where not everything fits, buttons
   show only their symbol (and their number), one after the other in a fixed order – the least
   needed first. Their whole words (»Sicherheit · 1 Rückfrage«, »Skills 8«) go into tooltip and
   aria-label. No word is cut off with »…«.

   Context pill and cost ring never go, and the chat's amount only as the very last resort: when
   even the symbols do not fit (win-test, beta 241: a window at half the screen with 150 % scaling
   is about 630 CSS px wide – the area on the right was pushed out of the bar), the area stays
   pinned on the right of the first line and the buttons go on in a second line. Only when the
   area would take more than half of the bar there, the amount goes.

   Measured, not guessed: the labels change after drawing (counts, the PII mode), so the bar is
   fitted again whenever its content or its width changes – at the next frame, once. */

// Least needed first. A selector each.
var BAR_FOLD = ['#chat-feedback', '#chat-bchat', '#chat-connectors', '#chat-skills', '#chat-wissen', '#chat-belege', '#chat-sicherheit', '.chat-pii', '#chat-dir', '#chat-projekt'];
// the area on the right (kontext.js) may take at most this share of a bar in two lines with its amount
var BAR_METER_SHARE = 0.5;
var barFit = { frame: 0, watching: null };

function barLabel(b) {
  var span = b.querySelector(':scope > span:not(.i):not(.w-n)');
  var n = b.querySelector(':scope > .w-n');
  var text = span ? span.textContent.trim() : '';
  if (n && n.textContent.trim()) text += (text ? ': ' : '') + n.textContent.trim();
  return text;
}

// One button symbol-only, or back; its own tooltip and name are kept and given back.
function barFold(b, on) {
  if (on === b.classList.contains('icon-only')) return;
  if (on) {
    var words = barLabel(b);
    b.dataset.ownTitle = b.hasAttribute('title') ? b.getAttribute('title') : '\u0000';
    b.dataset.ownLabel = b.hasAttribute('aria-label') ? b.getAttribute('aria-label') : '\u0000';
    // the whole words: the button's own name says what it is for, the words what it shows now
    var own = b.getAttribute('aria-label') || b.getAttribute('title') || '';
    var first = function (t) { return t.split(/[\s:·]+/)[0]; };
    var more = words !== first(words);   // a number or a state beside the name (»Skills: 8«, »PII · automatisch«)
    var full = !more ? own || words : first(own) === first(words) ? words : own ? own + ': ' + words : words;
    b.setAttribute('title', full);
    b.setAttribute('aria-label', full);
    b.classList.add('icon-only');
  } else {
    b.classList.remove('icon-only');
    [['title', 'ownTitle'], ['aria-label', 'ownLabel']].forEach(function (x) {
      var v = b.dataset[x[1]];
      if (v === '\u0000') b.removeAttribute(x[0]); else if (v !== undefined) b.setAttribute(x[0], v);
      delete b.dataset[x[1]];
    });
  }
}

function barOver(bar) { return bar.scrollWidth > bar.clientWidth + 1; }

function barFitNow() {
  barFit.frame = 0;
  var bar = $('chat-bar');
  if (!bar || !bar.firstChild || !bar.clientWidth) return;
  var list = BAR_FOLD.map(function (sel) { return bar.querySelector(sel); }).filter(Boolean);
  var meterBox = $('chat-meter'), cost = $('meter-cost');
  // a label that changed while folded counts with its new words: all open first, then fold in order
  bar.classList.remove('bar-tight');
  if (cost) cost.classList.remove('bar-hidden');
  list.forEach(function (b) { barFold(b, false); });
  for (var i = 0; i < list.length && barOver(bar); i++) barFold(list[i], true);
  if (!barOver(bar) || !meterBox) return;
  // even the symbols do not fit: the area pinned on the right, the buttons in a second line
  bar.classList.add('bar-tight');
  bar.style.setProperty('--meter-w', Math.ceil(meterBox.getBoundingClientRect().width) + 'px');
  if (cost && meterBox.getBoundingClientRect().width > bar.clientWidth * BAR_METER_SHARE) {
    cost.classList.add('bar-hidden');
    bar.style.setProperty('--meter-w', Math.ceil(meterBox.getBoundingClientRect().width) + 'px');
  }
}

function barFitSoon() {
  if (barFit.frame) return;
  barFit.frame = (window.requestAnimationFrame || setTimeout)(barFitNow);
}

// Watches the bar once: its width (window, sidebar) and what is drawn in it.
function barWatch() {
  var bar = $('chat-bar');
  if (!bar || barFit.watching === bar) { barFitSoon(); return; }
  barFit.watching = bar;
  if (window.ResizeObserver) new ResizeObserver(barFitSoon).observe(bar);
  else window.addEventListener('resize', barFitSoon);
  // only what is drawn – the folding itself changes attributes, which are not watched
  if (window.MutationObserver) new MutationObserver(barFitSoon).observe(bar, { childList: true, subtree: true, characterData: true });
  barFitSoon();
}
