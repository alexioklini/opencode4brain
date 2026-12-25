// board.js: draws a view (Ansicht, docs/plan-ansichten.md, step 4.2) from the JSON the LLM wrote –
// fixed building blocks, own SVG charts, filters, inputs and the small expression language that
// setup/board.go checks and evaluates. Both evaluate alike: setup/testdata/boards/expressions.json
// holds for Go and here (board.test.mjs). Text from the page or the data always goes in as text
// (createElement, textContent), never as HTML.
//
//   drawBoard(el, board, data, state)
//     el     the element to draw into (its content is replaced)
//     board  the page (object or JSON text)
//     data   rows of the run: {datensatz: [zeilen]} or {datensatz: {rows: [...]}}; without it the
//            rows in the page count
//     state  an object the caller keeps, so that filters, inputs, tabs and sorting stay when the
//            view is opened again; drawBoard fills in what it needs. Optional callbacks:
//              state.onChange(state)          after a filter or an input changed
//              state.onSubmit(button, values) a closing button (button = {label, action})
//              state.onOpen(doc, page)        a source was clicked
//              state.onAsk(text, row)         a row of a table with "ask" was clicked
//            state.previous: the data of the previous run, for kpi with compare.
//   Returns {state, refresh, redraw}.
//
// In Node (tests) the same file gives BrainBoard = {drawBoard, evalExpr, formatValue, …}.
(function (root) {
  'use strict';

  // ------------------------------------------------------------ expressions (as board.go)

  var FUNCS = { count: [1, 2], sum: [1, 2], avg: [1, 2], min: [1, 2], max: [1, 2], share: [2, 2],
    round: [1, 2], rate: [3, 3], pow: [2, 2], 'if': [3, 3] };
  var AGGS = { count: 1, sum: 1, avg: 1, min: 1, max: 1, share: 1 };

  function isDigitAscii(ch) { return ch >= '0' && ch <= '9'; }
  function isNameStart(ch) { return ch === '_' || /^\p{L}$/u.test(ch); }
  function isUniDigit(ch) { return /^\p{Nd}$/u.test(ch); }
  function isSpace(ch) { return /^\s$/u.test(ch); }

  function lex(s) {
    var r = Array.from(s), toks = [], i = 0;
    while (i < r.length) {
      var ch = r[i], j;
      if (isSpace(ch)) { i++; continue; }
      if (isDigitAscii(ch)) {
        j = i;
        while (j < r.length && isDigitAscii(r[j])) j++;
        if (j + 1 < r.length && r[j] === '.' && isDigitAscii(r[j + 1])) {
          j++;
          while (j < r.length && isDigitAscii(r[j])) j++;
        }
        var text = r.slice(i, j).join('');
        toks.push({ kind: 'num', text: text, num: parseFloat(text) });
        i = j;
        continue;
      }
      if (ch === "'") {
        var b = '';
        for (j = i + 1; j < r.length && r[j] !== "'"; j++) {
          if (r[j] === '\\' && j + 1 < r.length) j++;
          b += r[j];
        }
        if (j >= r.length) throw new Error("Text ohne schließendes '");
        toks.push({ kind: 'str', text: b });
        i = j + 1;
        continue;
      }
      if (ch === '$' || isNameStart(ch)) {
        j = i;
        if (ch === '$') j++;
        var start = j;
        while (j < r.length && (isNameStart(r[j]) || isUniDigit(r[j]))) j++;
        if (j === start) throw new Error('Name nach $ fehlt');
        if (ch !== '$' && j + 1 < r.length && r[j] === '.' && (isNameStart(r[j + 1]) || isUniDigit(r[j + 1]))) {
          j++;
          while (j < r.length && (isNameStart(r[j]) || isUniDigit(r[j]))) j++;
        }
        toks.push({ kind: ch === '$' ? 'var' : 'name', text: r.slice(start, j).join('') });
        i = j;
        continue;
      }
      var two = i + 1 < r.length ? ch + r[i + 1] : '';
      if (two === '<=' || two === '>=' || two === '!=' || two === '==') {
        toks.push({ kind: 'op', text: two });
        i += 2;
      } else if ('+-*/(),=<>'.indexOf(ch) >= 0) {
        toks.push({ kind: 'op', text: ch });
        i++;
      } else {
        throw new Error('Zeichen ' + ch + ' ist nicht erlaubt');
      }
    }
    toks.push({ kind: 'end' });
    return toks;
  }

  function Parser(toks) { this.toks = toks; this.i = 0; }
  Parser.prototype.peek = function () { return this.toks[this.i]; };
  Parser.prototype.isOp = function (s) { var t = this.peek(); return t.kind === 'op' && t.text === s; };
  Parser.prototype.isWord = function (s) { var t = this.peek(); return t.kind === 'name' && t.text === s; };
  Parser.prototype.expect = function (s) {
    if (!this.isOp(s)) throw new Error(s + ' erwartet');
    this.i++;
  };
  Parser.prototype.or = function () {
    var l = this.and();
    while (this.isWord('or')) { this.i++; l = { op: 'or', args: [l, this.and()] }; }
    return l;
  };
  Parser.prototype.and = function () {
    var l = this.cmp();
    while (this.isWord('and')) { this.i++; l = { op: 'and', args: [l, this.cmp()] }; }
    return l;
  };
  Parser.prototype.cmp = function () {
    var l = this.add(), t = this.peek();
    if (t.kind === 'op' && ['=', '==', '!=', '<', '>', '<=', '>='].indexOf(t.text) >= 0) {
      this.i++;
      var r = this.add();
      return { op: t.text === '==' ? '=' : t.text, args: [l, r] };
    }
    return l;
  };
  Parser.prototype.add = function () {
    var l = this.mul();
    while (this.isOp('+') || this.isOp('-')) {
      var op = this.peek().text;
      this.i++;
      l = { op: op, args: [l, this.mul()] };
    }
    return l;
  };
  Parser.prototype.mul = function () {
    var l = this.unary();
    while (this.isOp('*') || this.isOp('/')) {
      var op = this.peek().text;
      this.i++;
      l = { op: op, args: [l, this.unary()] };
    }
    return l;
  };
  Parser.prototype.unary = function () {
    if (this.isOp('-')) { this.i++; return { op: 'neg', args: [this.unary()] }; }
    return this.primary();
  };
  Parser.prototype.primary = function () {
    var t = this.peek();
    if (t.kind === 'num') { this.i++; return { op: 'num', num: t.num }; }
    if (t.kind === 'str') { this.i++; return { op: 'str', text: t.text }; }
    if (t.kind === 'var') { this.i++; return { op: 'var', text: t.text }; }
    if (t.kind === 'name') {
      if (t.text === 'and' || t.text === 'or') throw new Error('unerwartet ' + t.text);
      this.i++;
      if (!this.isOp('(')) return { op: 'name', text: t.text };
      this.i++;
      var call = { op: 'call', text: t.text, args: [] };
      if (!this.isOp(')')) {
        for (;;) {
          call.args.push(this.or());
          if (!this.isOp(',')) break;
          this.i++;
        }
      }
      this.expect(')');
      return call;
    }
    if (t.kind === 'op' && t.text === '(') {
      this.i++;
      var e = this.or();
      this.expect(')');
      return e;
    }
    throw new Error('unerwartet');
  };

  var parsed = {};
  // parseExpr parses and checks the functions and their number of arguments; it throws on a mistake.
  function parseExpr(s) {
    if (Object.prototype.hasOwnProperty.call(parsed, s)) return parsed[s];
    if (String(s).trim() === '') throw new Error('leer');
    var p = new Parser(lex(String(s)));
    var e = p.or();
    if (p.peek().kind !== 'end') throw new Error('unerwartet');
    checkCalls(e);
    parsed[s] = e;
    return e;
  }

  function checkCalls(e) {
    if (e.op === 'call') {
      var n = FUNCS[e.text];
      if (!n || !Object.prototype.hasOwnProperty.call(FUNCS, e.text)) throw new Error('unbekannt ' + e.text);
      if (e.args.length < n[0] || e.args.length > n[1]) throw new Error('Argumente ' + e.text);
    }
    (e.args || []).forEach(checkCalls);
  }

  function val(v) { return v === undefined ? null : v; }

  var NUM_RE = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;
  var SPECIAL_RE = /^[+-]?(inf|infinity|nan)$/i;
  // num: [number, ok] – a text that is a number counts as one (as strconv.ParseFloat in Go).
  function num(v) {
    v = val(v);
    if (typeof v === 'number') return [v, isFinite(v)];
    if (typeof v === 'string') {
      var t = v.trim();
      if (NUM_RE.test(t)) return [parseFloat(t), true];
      if (SPECIAL_RE.test(t)) {
        var low = t.toLowerCase();
        return [low.indexOf('nan') >= 0 ? NaN : (t[0] === '-' ? -Infinity : Infinity), true];
      }
    }
    return [0, false];
  }

  function truthy(v) {
    v = val(v);
    if (typeof v === 'boolean') return v;
    if (typeof v === 'number') return v !== 0;
    if (typeof v === 'string') return v !== '';
    return false;
  }

  // plainNumber: like strconv.FormatFloat(x, 'f', -1, 64) – shortest digits, never an exponent.
  function plainNumber(x) {
    if (!isFinite(x)) return x > 0 ? '+Inf' : x < 0 ? '-Inf' : 'NaN';
    var s = String(x);
    var m = /^(-?)(\d)(?:\.(\d+))?e([+-]\d+)$/.exec(s);
    if (!m) return s;
    var digits = m[2] + (m[3] || ''), exp = parseInt(m[4], 10);
    if (exp >= 0) {
      return m[1] + (digits.length - 1 <= exp ? digits + '0'.repeat(exp - digits.length + 1) : digits.slice(0, exp + 1) + '.' + digits.slice(exp + 1));
    }
    return m[1] + '0.' + '0'.repeat(-exp - 1) + digits;
  }

  function text(v) {
    v = val(v);
    if (v === null) return '';
    if (typeof v === 'string') return v;
    if (typeof v === 'boolean') return v ? 'true' : 'false';
    if (typeof v === 'number') return plainNumber(v);
    return String(v);
  }

  function cmpStr(a, b) { return a < b ? -1 : a > b ? 1 : 0; }

  function compare(op, l, r) {
    l = val(l); r = val(r);
    var c;
    if (l === null || r === null) {
      if (op === '=') return l === null && r === null;
      if (op === '!=') return (l === null) !== (r === null);
      return false;
    }
    var a = num(l), b = num(r), lb = typeof l === 'boolean', rb = typeof r === 'boolean';
    if (lb || rb) {
      if (op !== '=' && op !== '!=') return false;
      var eq = truthy(l) === truthy(r) && lb === rb;
      return eq === (op === '=');
    } else if (a[1] && b[1]) {
      c = a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0;
    } else {
      c = cmpStr(text(l), text(r));
    }
    switch (op) {
      case '=': return c === 0;
      case '!=': return c !== 0;
      case '<': return c < 0;
      case '>': return c > 0;
      case '<=': return c <= 0;
    }
    return c >= 0;
  }

  // goRound: math.Round in Go – half away from zero.
  function goRound(v) {
    if (!isFinite(v)) return v;
    var t = Math.trunc(v);
    if (Math.abs(v - t) >= 0.5) t += Math.sign(v);
    return t;
  }

  // roundHalfAway: round(2.5) = 3, round(-2.5) = -3, round(1.005, 2) = 1.01 – never Math.round.
  function roundHalfAway(x, places) {
    var p = Math.pow(10, places);
    var v = x * p;
    v = goRound(v * 1e9) / 1e9;
    return goRound(v) / p;
  }

  // ev evaluates a parsed expression; null is "no value" (shown as –).
  function ev(e, env, row, rowDS) {
    switch (e.op) {
      case 'num': return e.num;
      case 'str': return e.text;
      case 'var': return val((env.inputs || {})[e.text]);
      case 'name': {
        if (e.text === 'true') return true;
        if (e.text === 'false') return false;
        var dot = e.text.indexOf('.');
        if (row) {
          var name = e.text;
          if (dot >= 0 && e.text.slice(0, dot) === rowDS) name = e.text.slice(dot + 1);
          return val(row[name]);
        }
        if (dot >= 0) {
          var rows = (env.rows || {})[e.text.slice(0, dot)];
          if (rows && rows.length > 0) return val(rows[0][e.text.slice(dot + 1)]);
        }
        return null;
      }
      case 'neg': {
        var n = num(ev(e.args[0], env, row, rowDS));
        return n[1] ? -n[0] : null;
      }
      case 'and': return truthy(ev(e.args[0], env, row, rowDS)) && truthy(ev(e.args[1], env, row, rowDS));
      case 'or': return truthy(ev(e.args[0], env, row, rowDS)) || truthy(ev(e.args[1], env, row, rowDS));
      case '+': case '-': case '*': case '/': {
        var l = val(ev(e.args[0], env, row, rowDS)), r = val(ev(e.args[1], env, row, rowDS));
        if (e.op === '+' && l !== null && r !== null) {
          var lt = typeof l === 'string', rt = typeof r === 'string';
          if ((lt || rt) && !(num(l)[1] && num(r)[1])) return text(l) + text(r);
        }
        var a = num(l), b = num(r);
        if (!a[1] || !b[1]) return null;
        if (e.op === '+') return a[0] + b[0];
        if (e.op === '-') return a[0] - b[0];
        if (e.op === '*') return a[0] * b[0];
        if (b[0] === 0) return null;
        return a[0] / b[0];
      }
      case '=': case '!=': case '<': case '>': case '<=': case '>=':
        return compare(e.op, ev(e.args[0], env, row, rowDS), ev(e.args[1], env, row, rowDS));
      case 'call': return evCall(e, env, row, rowDS);
    }
    return null;
  }

  function evCall(e, env, row, rowDS) {
    function arg(i) { return ev(e.args[i], env, row, rowDS); }
    switch (e.text) {
      case 'if': return truthy(arg(0)) ? arg(1) : arg(2);
      case 'round': {
        var x = num(arg(0));
        if (!x[1]) return null;
        var places = 0;
        if (e.args.length === 2) places = num(arg(1))[0];
        return roundHalfAway(x[0], Math.trunc(places));
      }
      case 'pow': {
        var a = num(arg(0)), b = num(arg(1));
        if (!a[1] || !b[1]) return null;
        var p = Math.pow(a[0], b[0]);
        return isFinite(p) ? p : null;
      }
      case 'rate': {
        var zins = num(arg(0)), months = num(arg(1)), amount = num(arg(2));
        if (!zins[1] || !months[1] || !amount[1] || months[0] <= 0) return null;
        var rr = zins[0] / 100 / 12;
        if (rr === 0) return amount[0] / months[0];
        return amount[0] * rr / (1 - Math.pow(1 + rr, -months[0]));
      }
    }
    if (!AGGS[e.text] || e.args.length === 0 || e.args[0].op !== 'name') return null;
    var ref = e.args[0].text, dot = ref.indexOf('.');
    var ds = dot >= 0 ? ref.slice(0, dot) : ref, col = dot >= 0 ? ref.slice(dot + 1) : '';
    var vals = [], all = 0, matched = 0, rows = (env.rows || {})[ds] || [];
    for (var i = 0; i < rows.length; i++) {
      var r = rows[i];
      all++;
      if (e.args.length === 2 && !truthy(ev(e.args[1], env, r, ds))) continue;
      matched++;
      if (col !== '') {
        var v = val(r[col]);
        if (v !== null && v !== '') vals.push(v);
      }
    }
    switch (e.text) {
      case 'count': return col !== '' ? vals.length : matched;
      case 'share': return all === 0 ? null : 100 * matched / all;
      case 'sum': case 'avg': {
        var sum = 0, n = 0;
        vals.forEach(function (x) { var f = num(x); if (f[1]) { sum += f[0]; n++; } });
        if (e.text === 'sum') return sum;
        return n === 0 ? null : sum / n;
      }
      case 'min': case 'max': {
        var op = e.text === 'min' ? '<' : '>', best = null;
        vals.forEach(function (x) { if (best === null || compare(op, x, best)) best = x; });
        return best;
      }
    }
    return null;
  }

  // evalExpr: an expression (text or number) with env = {rows: {datensatz: [zeilen]}, inputs: {id: wert}}.
  function evalExpr(src, env) {
    if (typeof src === 'number') return src;
    if (typeof src === 'boolean') return src;
    return ev(parseExpr(src), env || {}, null, '');
  }

  // ------------------------------------------------------------ German formats

  function groupInt(s) { return s.replace(/\B(?=(\d{3})+(?!\d))/g, '.'); }

  // formatNumber: 1234567.891 -> 1.234.567,89 (at most maxFrac places, at least minFrac).
  function formatNumber(x, maxFrac, minFrac) {
    if (typeof x !== 'number' || !isFinite(x)) return '–';
    if (maxFrac === undefined) maxFrac = 2;
    minFrac = minFrac || 0;
    var r = roundHalfAway(x, maxFrac);
    var parts = Math.abs(r).toFixed(maxFrac).split('.');
    var frac = (parts[1] || '').replace(/0+$/, '');
    while (frac.length < minFrac) frac += '0';
    var out = groupInt(parts[0]) + (frac ? ',' + frac : '');
    return (r < 0 && /[1-9]/.test(out) ? '-' : '') + out;
  }

  function places(n) { return n !== 0 && Math.abs(n) < 1 ? 4 : 2; }

  var TONE_TEXT = { ok: 'in Ordnung', warn: 'Achtung', bad: 'kritisch' };

  // formatValue: a value in the German form of its type – text, number, money, percent, date,
  // month, datetime, bool, tone. null and '' are –.
  function formatValue(v, type) {
    v = val(v);
    if (v === null || v === '') return '–';
    switch (type) {
      case 'money': case 'percent': case 'number': {
        var n = num(v);
        if (!n[1]) return text(v);
        if (type === 'money') return formatNumber(n[0], 2, Number.isInteger(roundHalfAway(n[0], 2)) ? 0 : 2) + ' €';
        if (type === 'percent') return formatNumber(n[0], places(n[0])) + ' %';
        return formatNumber(n[0], places(n[0]));
      }
      case 'date': {
        var d = /^(\d{4})-(\d{2})-(\d{2})/.exec(String(v));
        return d ? d[3] + '.' + d[2] + '.' + d[1] : text(v);
      }
      case 'month': {
        var m = /^(\d{4})-(\d{2})/.exec(String(v));
        return m ? m[2] + '.' + m[1] : text(v);
      }
      case 'datetime': {
        var t = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})/.exec(String(v));
        return t ? t[3] + '.' + t[2] + '.' + t[1] + ', ' + t[4] + ':' + t[5] : text(v);
      }
      case 'bool': return truthy(v) ? 'ja' : 'nein';
      case 'tone': return TONE_TEXT[v] || text(v);
      case 'text': return typeof v === 'number' ? text(v).replace('.', ',') : text(v);
    }
    if (typeof v === 'number') return formatNumber(v, places(v));
    if (typeof v === 'boolean') return v ? 'ja' : 'nein';
    return text(v);
  }

  // formatShort: axis labels – 1,2 Mio. €, 120 Tsd. €.
  function formatShort(n, type) {
    var a = Math.abs(n), s;
    if (a >= 1e6) s = formatNumber(n / 1e6, 1) + ' Mio.';
    else if (a >= 1e4) s = formatNumber(n / 1e3, 0) + ' Tsd.';
    else s = formatNumber(n, a < 10 ? 2 : 0);
    if (type === 'money') s += ' €';
    if (type === 'percent') s += ' %';
    return s;
  }

  // ------------------------------------------------------------ drawing helpers

  var SVGNS = 'http://www.w3.org/2000/svg';
  var SHADES = ['var(--bb-c1)', 'var(--bb-c3)', 'var(--bb-c2)', 'var(--bb-c4)', 'var(--bb-c5)'];
  var DASHES = ['', '6 4', '2 3', '10 4 2 4', '1 5'];
  var FAIL = 'Kann nicht angezeigt werden';

  function h(ctx, tag, cls, txt) {
    var n = ctx.doc.createElement(tag);
    if (cls) n.className = cls;
    if (txt !== undefined && txt !== null) n.textContent = String(txt);
    return n;
  }

  function add(parent) {
    for (var i = 1; i < arguments.length; i++) {
      var c = arguments[i];
      if (c === null || c === undefined || c === false) continue;
      if (Array.isArray(c)) c.forEach(function (x) { if (x) parent.appendChild(x); });
      else parent.appendChild(c);
    }
    return parent;
  }

  function sv(ctx, tag, attrs, style) {
    var n = ctx.doc.createElementNS(SVGNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { n.setAttribute(k, String(attrs[k])); });
    if (style) n.setAttribute('style', style);
    return n;
  }

  function on(node, evt, fn) { node.addEventListener(evt, fn); return node; }

  function fail(ctx) {
    return h(ctx, 'div', 'bb-fail', FAIL);
  }

  function nice(v) {
    if (v <= 0) return 1;
    var p = Math.pow(10, Math.floor(Math.log10(v)));
    var steps = [1, 2, 2.5, 5, 10];
    for (var i = 0; i < steps.length; i++) if (steps[i] * p >= v) return steps[i] * p;
    return 10 * p;
  }

  function label(name) {
    var s = String(name).replace(/_/g, ' ');
    return s.charAt(0).toUpperCase() + s.slice(1);
  }

  function shorten(s, n) {
    var r = Array.from(s);
    return r.length <= n ? s : r.slice(0, n - 1).join('') + '…';
  }

  function keyOf(v) { v = val(v); return v === null ? '' : String(v); }

  var ORDERED = { number: 1, money: 1, percent: 1, date: 1, month: 1, datetime: 1 };

  function cmpValues(a, b) {
    a = val(a); b = val(b);
    if (a === null || a === '') return b === null || b === '' ? 0 : 1;
    if (b === null || b === '') return -1;
    var x = num(a), y = num(b);
    if (x[1] && y[1]) return x[0] - y[0];
    return String(a).localeCompare(String(b), 'de', { numeric: true });
  }

  // Months, weekdays and quarters written as text (»Jänner«, »Mär 2026«, »Mo«, »Q1 2027«): their place
  // in the calendar, else null. The kind keeps »So« (Sunday) from being compared with a month.
  var MONTHS = [/^(j[aä]n(ner|uar)?|january)$/, /^(feb(ruar|er|ruary)?)$/, /^(m[aä]r(z|ch)?|mrz|maerz)$/, /^(apr(il)?)$/, /^(mai|may)$/, /^(jun[ie]?)$/,
    /^(jul[iy]?)$/, /^(aug(ust)?)$/, /^(sept?(ember)?)$/, /^(o[ck]t(ober)?)$/, /^(nov(ember)?)$/, /^(de[zc](ember)?)$/];
  var DAYS = [/^(mo(ntag|n|nday)?)$/, /^(di(enstag)?|tue(sday)?)$/, /^(mi(ttwoch)?|wed(nesday)?)$/, /^(do(nnerstag)?|thu(rsday)?)$/, /^(fr(eitag|i|iday)?)$/,
    /^(sa(mstag|t|turday)?|sonnabend)$/, /^(so(nntag)?|sun(day)?)$/];
  function calendar(v) {
    var m = /^([a-zäöü]+)\.?(?:[\s\-\/]*'?(\d{4}|\d{2}))?$/.exec(String(v).trim().toLowerCase()), i;
    if (m) {
      var year = m[2] ? (m[2].length === 2 ? 2000 + Number(m[2]) : Number(m[2])) : 0;
      for (i = 0; i < 12; i++) if (MONTHS[i].test(m[1])) return { kind: 'month' + (year ? 'y' : ''), at: year * 12 + i };
      if (!year) for (i = 0; i < 7; i++) if (DAYS[i].test(m[1])) return { kind: 'day', at: i };
      return null;
    }
    m = /^(?:q([1-4])|([1-4])\.?\s*(?:q|quartal))(?:[\s\-\/]*(\d{4}))?$/.exec(String(v).trim().toLowerCase());
    return m ? { kind: 'quarter' + (m[3] ? 'y' : ''), at: Number(m[3] || 0) * 4 + Number(m[1] || m[2]) } : null;
  }
  // The comparison for these values: by the calendar only when every one of them (empty ones aside)
  // is of the same kind, else as always.
  function comparer(values) {
    var kind = '', all = values.every(function (v) {
      v = val(v);
      if (v === null || v === '') return true;
      var c = typeof v === 'string' ? calendar(v) : null;
      if (!c || (kind && c.kind !== kind)) return false;
      kind = c.kind;
      return true;
    });
    if (!all || !kind) return cmpValues;
    return function (a, b) {
      var x = calendar(val(a)), y = calendar(val(b));
      return x && y ? x.at - y.at : cmpValues(a, b);
    };
  }

  // ------------------------------------------------------------ tooltip

  function tip(ctx, node, txt) {
    on(node, 'mousemove', function (e) {
      var d = ctx.doc, t = d.getElementById('bb-tip');
      if (!t) {
        t = d.createElement('div');
        t.id = 'bb-tip';
        t.className = 'bb-tip';
        d.body.appendChild(t);
      }
      t.textContent = txt;
      t.style.display = 'block';
      t.style.left = (e.clientX + 12) + 'px';
      t.style.top = (e.clientY - 34) + 'px';
    });
    on(node, 'mouseleave', function () {
      var t = ctx.doc.getElementById('bb-tip');
      if (t) t.style.display = 'none';
    });
  }

  // ------------------------------------------------------------ the page: data, filters, inputs

  function rowsFrom(v) {
    if (Array.isArray(v)) return v;
    if (v && typeof v === 'object' && Array.isArray(v.rows)) return v.rows;
    return null;
  }

  function datasets(board, data) {
    var out = {};
    var decl = board.data && typeof board.data === 'object' ? board.data : {};
    Object.keys(decl).forEach(function (name) {
      var d = decl[name] || {};
      var rows = data && Object.prototype.hasOwnProperty.call(data, name) ? rowsFrom(data[name]) : null;
      if (!rows) rows = rowsFrom(d) || [];
      out[name] = { columns: d.columns && typeof d.columns === 'object' ? d.columns : {}, rows: rows.filter(function (r) { return r && typeof r === 'object'; }) };
    });
    return out;
  }

  // resolve: dataset.column, a column of the block's dataset, or a column only one dataset has.
  function resolve(ctx, s, ds) {
    if (typeof s !== 'string' || s === '') return null;
    var dot = s.indexOf('.');
    if (dot >= 0) {
      var d = s.slice(0, dot), c = s.slice(dot + 1), set = ctx.sets[d];
      if (set && set.columns[c]) return { ds: d, col: c, type: set.columns[c] };
      return null;
    }
    if (ds) {
      var t = ctx.sets[ds] && ctx.sets[ds].columns[s];
      return t ? { ds: ds, col: s, type: t } : null;
    }
    var found = Object.keys(ctx.sets).filter(function (n) { return ctx.sets[n].columns[s]; });
    return found.length === 1 ? { ds: found[0], col: s, type: ctx.sets[found[0]].columns[s] } : null;
  }

  function blockType(b, implied) {
    return b && typeof b === 'object' && typeof b.type === 'string' && b.type ? b.type : implied || '';
  }

  var CHILD_FIELDS = { children: '', tabs: 'tab', steps: 'step', buttons: 'button' };

  // walk: every block with its path, also those in tabs and steps not shown now.
  function walk(list, path, implied, fn) {
    if (!Array.isArray(list)) return;
    list.forEach(function (b, i) {
      if (!b || typeof b !== 'object') return;
      var t = blockType(b, implied), p = path + '.' + i;
      fn(b, t, p);
      Object.keys(CHILD_FIELDS).forEach(function (f) {
        if (Array.isArray(b[f])) walk(b[f], p + '.' + f, CHILD_FIELDS[f], fn);
      });
    });
  }

  function initialInput(b) {
    var v = val(b.value);
    switch (b.kind) {
      case 'check': return truthy(v);
      case 'number': case 'money': case 'percent': case 'slider': {
        var n = num(v);
        if (n[1]) return n[0];
        return b.kind === 'slider' && num(b.min)[1] ? num(b.min)[0] : null;
      }
      case 'choice':
        return v !== null && Array.isArray(b.options) && b.options.map(String).indexOf(String(v)) >= 0 ? String(v) : null;
    }
    return v === null ? null : String(v);
  }

  function filterRows(ctx, ds, rows) {
    var st = ctx.state.filters;
    Object.keys(ctx.filters).forEach(function (id) {
      var f = ctx.filters[id], ref = resolve(ctx, f.on, null);
      if (!ref || ref.ds !== ds) return;
      var v = st[id];
      if (f.kind === 'choice' && Array.isArray(v) && v.length) {
        rows = rows.filter(function (r) { return v.indexOf(keyOf(r[ref.col])) >= 0; });
      } else if (f.kind === 'daterange' && v && (v.from || v.to)) {
        var len = ref.type === 'month' ? 7 : 10;
        rows = rows.filter(function (r) {
          var x = typeof r[ref.col] === 'string' ? r[ref.col].slice(0, len) : '';
          if (v.from && (!x || x < v.from.slice(0, len))) return false;
          if (v.to && (!x || x > v.to.slice(0, len))) return false;
          return true;
        });
      } else if (f.kind === 'search' && typeof v === 'string' && v.trim()) {
        var q = v.trim().toLowerCase();
        rows = rows.filter(function (r) {
          return keyOf(r[ref.col]).toLowerCase().indexOf(q) >= 0 || formatValue(r[ref.col], ref.type).toLowerCase().indexOf(q) >= 0;
        });
      }
    });
    return rows;
  }

  function rowsOf(ctx, ds) {
    if (!ctx.cache['r:' + ds]) ctx.cache['r:' + ds] = ctx.sets[ds] ? filterRows(ctx, ds, ctx.sets[ds].rows) : [];
    return ctx.cache['r:' + ds];
  }

  function inputsOf(ctx) {
    var inputs = {}, st = ctx.state;
    Object.keys(st.values).forEach(function (k) { inputs[k] = st.values[k]; });
    Object.keys(ctx.filters).forEach(function (id) {
      var f = ctx.filters[id], v = st.filters[id];
      if (f.kind === 'choice') inputs[id] = Array.isArray(v) && v.length === 1 ? v[0] : null;
      else if (f.kind === 'search') inputs[id] = typeof v === 'string' && v.trim() ? v.trim() : null;
      else inputs[id] = null;
    });
    return inputs;
  }

  function envOf(ctx) {
    if (!ctx.cache.env) {
      var rows = {};
      Object.keys(ctx.sets).forEach(function (n) { rows[n] = rowsOf(ctx, n); });
      ctx.cache.env = { rows: rows, inputs: inputsOf(ctx) };
    }
    return ctx.cache.env;
  }

  function previousEnv(ctx) {
    var prev = ctx.state.previous;
    if (!prev || typeof prev !== 'object') return null;
    if (!ctx.cache.prev) {
      var rows = {};
      Object.keys(ctx.sets).forEach(function (n) {
        var r = rowsFrom(prev[n]);
        if (r) rows[n] = filterRows(ctx, n, r);
      });
      ctx.cache.prev = { rows: rows, inputs: inputsOf(ctx) };
    }
    return ctx.cache.prev;
  }

  // typeOf: the type of what an expression gives, from the column it reads (sum of money is money).
  function typeOf(ctx, src) {
    if (typeof src !== 'string') return null;
    var e;
    try { e = parseExpr(src); } catch (err) { return null; }
    return nodeType(ctx, e);
  }

  function nodeType(ctx, e) {
    if (e.op === 'call') {
      if (e.text === 'count') return 'number';
      if (e.text === 'share') return 'percent';
      if (e.text === 'round') return nodeType(ctx, e.args[0]);
      if (e.text === 'rate') return 'money';
      if (AGGS[e.text] && e.args[0] && e.args[0].op === 'name') {
        var r = resolve(ctx, e.args[0].text, null);
        return r ? r.type : null;
      }
      return null;
    }
    if (e.op === 'name') { var c = resolve(ctx, e.text, null); return c ? c.type : null; }
    if (e.op === 'var') { var inp = ctx.inputs[e.text]; return inp && (inp.kind === 'money' || inp.kind === 'percent' || inp.kind === 'date') ? inp.kind : null; }
    if (e.op === '+' || e.op === '-') return nodeType(ctx, e.args[0]) || nodeType(ctx, e.args[1]);
    if (e.op === '*' || e.op === '/') {
      var a = nodeType(ctx, e.args[0]), b = nodeType(ctx, e.args[1]);
      return a === 'money' || b === 'money' ? 'money' : null;
    }
    return null;
  }

  // datasetsIn: the datasets an expression reads.
  function datasetsIn(e, out) {
    out = out || [];
    if ((e.op === 'name' && e.text.indexOf('.') > 0) || (e.op === 'call' && AGGS[e.text] && e.args[0] && e.args[0].op === 'name')) {
      var ref = e.op === 'name' ? e.text : e.args[0].text, d = ref.split('.')[0];
      if (out.indexOf(d) < 0) out.push(d);
    }
    (e.args || []).forEach(function (a) { datasetsIn(a, out); });
    return out;
  }

  // fill: {{id}} with the value of an input or filter, formatted as its kind.
  function inputText(ctx, id) {
    var v = envOf(ctx).inputs[id];
    if (v === null || v === undefined || v === '') return null;
    var b = ctx.inputs[id];
    var kind = b ? b.kind : '';
    if (kind === 'date') return formatValue(v, 'date');
    if (kind === 'check') return v ? 'ja' : 'nein';
    if (typeof v === 'number') return formatNumber(v, places(v), kind === 'money' && !Number.isInteger(v) ? 2 : 0);
    return String(v);
  }

  function fillTemplate(ctx, s) {
    return String(s).replace(/\{\{\s*([^{}]*?)\s*\}\}/g, function (m, id) {
      var t = inputText(ctx, id.replace(/^\$/, ''));
      return t === null ? '…' : t;
    });
  }

  function changed(ctx) {
    ctx.refresh();
    if (typeof ctx.state.onChange === 'function') ctx.state.onChange(ctx.state);
  }

  // live: a block drawn again when filters or inputs change.
  function live(ctx, node, draw) {
    function update() {
      try {
        node.replaceChildren();
        draw(node);
      } catch (err) {
        node.replaceChildren(fail(ctx));
      }
    }
    ctx.updaters.push(update);
    node._bbUpdate = update;
    update();
    return node;
  }

  // ------------------------------------------------------------ blocks

  function drawBlock(ctx, b, path, implied) {
    try {
      var t = blockType(b, implied), fn = BLOCKS[t];
      if (!fn || !Object.prototype.hasOwnProperty.call(BLOCKS, t)) return fail(ctx);
      return fn(ctx, b, path) || fail(ctx);
    } catch (err) {
      return fail(ctx);
    }
  }

  function drawChildren(ctx, list, path, implied, cls) {
    var box = h(ctx, 'div', cls || 'bb-stack');
    if (!Array.isArray(list)) throw new Error('keine Liste');
    list.forEach(function (c, i) { add(box, drawBlock(ctx, c, path + '.' + i, implied)); });
    return box;
  }

  var BLOCKS = {};

  BLOCKS.row = function (ctx, b, path) {
    return drawChildren(ctx, b.children, path + '.children', '', 'bb-row');
  };

  BLOCKS.grid = function (ctx, b, path) {
    var box = drawChildren(ctx, b.children, path + '.children', '', 'bb-grid');
    var cols = Math.max(1, Math.min(6, Math.trunc(num(b.cols)[0]) || 2));
    box.style.gridTemplateColumns = 'repeat(auto-fit, minmax(max(160px, calc((100% - ' + (cols - 1) * 12 + 'px) / ' + cols + ')), 1fr))';
    return box;
  };

  BLOCKS.section = function (ctx, b, path) {
    var sec = h(ctx, 'section', 'bb-sec');
    add(sec, h(ctx, 'h3', 'bb-h', b.title), drawChildren(ctx, b.children, path + '.children'));
    return sec;
  };

  BLOCKS.tabs = function (ctx, b, path) {
    var tabs = Array.isArray(b.tabs) ? b.tabs : [];
    if (!tabs.length) throw new Error('keine Reiter');
    var cur = Math.min(ctx.state.tabs[path] || 0, tabs.length - 1);
    var bar = h(ctx, 'div', 'bb-tabs');
    tabs.forEach(function (t, i) {
      var btn = h(ctx, 'button', i === cur ? 'on' : '', t && t.label);
      btn.type = 'button';
      on(btn, 'click', function () { ctx.state.tabs[path] = i; ctx.redraw(); });
      bar.appendChild(btn);
    });
    var box = h(ctx, 'div', 'bb-stack');
    add(box, bar, drawBlock(ctx, tabs[cur], path + '.tabs.' + cur, 'tab'));
    return box;
  };

  BLOCKS.tab = function (ctx, b, path) {
    return drawChildren(ctx, b.children, path + '.children');
  };

  // a part of a whole (count(…) / count(…) * 100) gets a scale from 0 to 100; an interest rate or a growth
  // is a percentage too, but no part of anything
  var SHARE = /^\s*(round\()?\s*(count|sum)\([^/\-]*\)\s*\/\s*(count|sum)\([^/\-]*\)\s*\*\s*100\b/;

  BLOCKS.kpi = function (ctx, b) {
    var tone = b.tone === 'ok' || b.tone === 'warn' || b.tone === 'bad' ? b.tone : '';
    var card = h(ctx, 'div', 'bb-card bb-kpi' + (tone ? ' bb-tone-' + tone : ''));
    var type = b.format || typeOf(ctx, b.value);
    add(card, h(ctx, 'div', 'bb-l', b.label));
    return live(ctx, card, function (node) {
      var v = evalExpr(b.value, envOf(ctx));
      var figure = h(ctx, 'div', 'bb-v', formatValue(v, type));
      add(node, h(ctx, 'div', 'bb-l', b.label), figure);
      figure.setAttribute('style', '--n:' + Math.max(6, figure.textContent.length)); // the longer, the smaller (board.css)
      var part = num(v);
      if (type === 'percent' && SHARE.test(String(b.value)) && part[1] && part[0] >= 0 && part[0] <= 100) {
        var ticks = h(ctx, 'div', 'bb-ticks');
        ticks.setAttribute('aria-hidden', 'true'); // the figure above says it
        for (var i = 0; i <= 30; i++) ticks.appendChild(h(ctx, 'i', part[0] > 0 && i / 30 * 100 <= part[0] ? 'on' : ''));
        node.appendChild(ticks);
      }
      var pe = b.compare === true ? previousEnv(ctx) : null;
      if (pe && typeof b.value === 'string' && datasetsIn(parseExpr(b.value)).every(function (n) { return pe.rows[n]; })) {
        var p = num(evalExpr(b.value, pe)), c = num(v);
        if (p[1] && c[1]) {
          var d = c[0] - p[0];
          var arrow = d > 0 ? '▲ ' : d < 0 ? '▼ ' : '= ';
          add(node, h(ctx, 'div', 'bb-d', arrow + (d === 0 ? 'wie zuletzt' : formatValue(Math.abs(d), type || 'number') + ' zum letzten Stand')));
        }
      }
    });
  };

  BLOCKS.light = function (ctx, b) {
    var tone = b.tone === 'ok' || b.tone === 'warn' || b.tone === 'bad' ? b.tone : 'warn';
    var card = h(ctx, 'div', 'bb-card bb-light bb-tone-' + tone);
    var type = typeOf(ctx, b.value);
    return live(ctx, card, function (node) {
      var v = evalExpr(b.value, envOf(ctx));
      var txt = h(ctx, 'div', 'bb-light-t');
      add(txt, h(ctx, 'div', 'bb-l', b.label), h(ctx, 'div', 'bb-lv', formatValue(v, type)));
      add(node, h(ctx, 'span', 'bb-dot'), txt);
    });
  };

  function toneCell(ctx, v) {
    var t = val(v);
    if (t !== 'ok' && t !== 'warn' && t !== 'bad') return h(ctx, 'span', '', formatValue(v, 'text'));
    return h(ctx, 'span', 'bb-pill bb-pill-' + t, TONE_TEXT[t]);
  }

  // OPENS: columns whose value is the id of a mail or appointment of brain-mail (mail-kalender);
  // the cell is a button that opens it in the user's mail program (state.onOpen with a link
  // »brain-mail:mail/<id>« or »brain-mail:termin/<id>«).
  var OPENS = { mail: 'mail', termin: 'termin' };

  function openCell(ctx, v, type) {
    var td = h(ctx, 'td', 'bb-x'), id = val(v);
    if (id === null || id === '' || typeof ctx.state.onOpen !== 'function') return td;
    var b = h(ctx, 'button', 'bb-btn bb-btn-sm bb-open', type === 'mail' ? 'Mail öffnen' : 'Termin öffnen');
    b.type = 'button';
    on(b, 'click', function (ev) {
      ev.stopPropagation(); // not also the question of the row
      ctx.state.onOpen('brain-mail:' + OPENS[type] + '/' + String(id), null);
    });
    return add(td, b);
  }

  function cell(ctx, v, type) {
    if (OPENS[type]) return openCell(ctx, v, type);
    var td = h(ctx, 'td', ORDERED[type] && type !== 'date' && type !== 'month' && type !== 'datetime' ? 'bb-n' : '');
    if (type === 'tone') td.appendChild(toneCell(ctx, v));
    else td.textContent = formatValue(v, type || 'text');
    return td;
  }

  // wideText: a text column with sentences in it – it keeps room to be read beside a longer one
  // (»Frage« beside »Befund« shrank to four letters a line, mac-test Beta 282).
  function wideText(rows, col, type) {
    if (isNumType(type) || (type && type !== 'text')) return false;
    return rows.some(function (r) { return String(r[col] == null ? '' : r[col]).length >= 30; });
  }
  function isNumType(t) { return t === 'number' || t === 'money' || t === 'percent'; }

  BLOCKS.table = function (ctx, b, path) {
    var set = ctx.sets[b.data];
    if (!set) throw new Error('Datensatz fehlt');
    var cols = (Array.isArray(b.columns) && b.columns.length ? b.columns : Object.keys(set.columns)).map(function (c) {
      var r = resolve(ctx, c, b.data);
      if (!r) throw new Error('Spalte fehlt');
      return r;
    });
    var totals = (Array.isArray(b.total) ? b.total : []).map(function (c) { var r = resolve(ctx, c, b.data); return r ? r.col : ''; });
    if (!ctx.state.sort[path] && typeof b.sort === 'string' && b.sort) {
      var desc = b.sort.charAt(0) === '-', sc = resolve(ctx, b.sort.replace(/^-/, ''), b.data);
      if (sc) ctx.state.sort[path] = { col: sc.col, dir: desc ? -1 : 1 };
    }
    var card = h(ctx, 'div', 'bb-card bb-table');
    return live(ctx, card, function (node) {
      var rows = rowsOf(ctx, b.data).slice();
      var s = ctx.state.sort[path];
      if (s) {
        var by = comparer(rows.map(function (r) { return r[s.col]; }));
        rows.sort(function (x, y) { return by(x[s.col], y[s.col]) * s.dir; });
      }
      var limit = ctx.state.limit[path] || 200;
      var table = h(ctx, 'table', 'bb-t');
      var tr = h(ctx, 'tr');
      var seen = rows.slice(0, limit);
      cols.forEach(function (c) {
        if (OPENS[c.type]) { tr.appendChild(h(ctx, 'th', 'bb-x', '')); return; }
        var th = h(ctx, 'th', isNumType(c.type) ? 'bb-n' : wideText(seen, c.col, c.type) ? 'bb-w' : '', label(c.col) + (s && s.col === c.col ? (s.dir > 0 ? ' ▲' : ' ▼') : ''));
        on(th, 'click', function () {
          var cur = ctx.state.sort[path];
          ctx.state.sort[path] = { col: c.col, dir: cur && cur.col === c.col ? -cur.dir : 1 };
          ctx.refresh();
        });
        tr.appendChild(th);
      });
      add(table, add(h(ctx, 'thead'), tr));
      var body = h(ctx, 'tbody');
      rows.slice(0, limit).forEach(function (r) {
        var row = h(ctx, 'tr', typeof b.ask === 'string' && b.ask ? 'bb-ask' : '');
        cols.forEach(function (c) { row.appendChild(cell(ctx, r[c.col], c.type)); });
        if (typeof b.ask === 'string' && b.ask) {
          on(row, 'click', function () {
            var q = fillTemplate(ctx, b.ask).replace(/\{([^{}]+)\}/g, function (m, name) {
              var rc = resolve(ctx, name.trim(), b.data);
              return rc ? formatValue(r[rc.col], rc.type) : m;
            });
            if (typeof ctx.state.onAsk === 'function') ctx.state.onAsk(q, r);
          });
        }
        body.appendChild(row);
      });
      table.appendChild(body);
      if (totals.length && rows.length) {
        var ft = h(ctx, 'tr');
        cols.forEach(function (c, i) {
          if (totals.indexOf(c.col) >= 0) {
            var sum = 0;
            rows.forEach(function (r) { var n = num(r[c.col]); if (n[1]) sum += n[0]; });
            ft.appendChild(cell(ctx, sum, c.type));
          } else {
            ft.appendChild(h(ctx, 'td', '', i === 0 ? 'Summe' : ''));
          }
        });
        add(table, add(h(ctx, 'tfoot'), ft));
      }
      var wrap = h(ctx, 'div', 'bb-scroll');
      add(node, add(wrap, table));
      if (!rows.length) node.appendChild(h(ctx, 'div', 'bb-empty', 'Keine Einträge'));
      if (rows.length > limit) {
        var more = h(ctx, 'button', 'bb-btn bb-btn-sm', 'Alle ' + formatNumber(rows.length, 0) + ' Zeilen anzeigen');
        more.type = 'button';
        on(more, 'click', function () { ctx.state.limit[path] = rows.length; ctx.refresh(); });
        node.appendChild(add(h(ctx, 'div', 'bb-foot'), more));
      }
    });
  };

  BLOCKS.list = function (ctx, b) {
    var set = ctx.sets[b.data];
    var tc = resolve(ctx, b.text, b.data), dc = b.detail ? resolve(ctx, b.detail, b.data) : null;
    if (!set || !tc) throw new Error('Spalte fehlt');
    var card = h(ctx, 'div', 'bb-card bb-list');
    return live(ctx, card, function (node) {
      var rows = rowsOf(ctx, b.data);
      var ul = h(ctx, 'ul', 'bb-ul');
      rows.slice(0, 500).forEach(function (r) {
        var li = h(ctx, 'li');
        add(li, h(ctx, 'div', 'bb-li-t', formatValue(r[tc.col], tc.type)));
        if (dc) add(li, h(ctx, 'div', 'bb-li-d', formatValue(r[dc.col], dc.type)));
        ul.appendChild(li);
      });
      node.appendChild(ul);
      if (!rows.length) node.appendChild(h(ctx, 'div', 'bb-empty', 'Keine Einträge'));
    });
  };

  BLOCKS.text = function (ctx, b) {
    if (typeof b.text !== 'string') throw new Error('kein Text');
    return markdown(ctx, b.text);
  };

  // markdown: paragraphs, line breaks, lists, # headings, **fett**, *kursiv*, `code` – as text.
  function markdown(ctx, src) {
    var box = h(ctx, 'div', 'bb-text');
    var lines = src.replace(/\r\n?/g, '\n').split('\n'), para = null, list = null;
    function inline(parent, s) {
      var re = /(\*\*[^*]+\*\*|__[^_]+__|\*[^*\s][^*]*\*|`[^`]+`)/g, last = 0, m;
      while ((m = re.exec(s))) {
        if (m.index > last) parent.appendChild(ctx.doc.createTextNode(s.slice(last, m.index)));
        var t = m[0];
        if (t.charAt(0) === '`') parent.appendChild(h(ctx, 'code', '', t.slice(1, -1)));
        else if (t.slice(0, 2) === '**' || t.slice(0, 2) === '__') parent.appendChild(h(ctx, 'strong', '', t.slice(2, -2)));
        else parent.appendChild(h(ctx, 'em', '', t.slice(1, -1)));
        last = m.index + t.length;
      }
      if (last < s.length) parent.appendChild(ctx.doc.createTextNode(s.slice(last)));
    }
    lines.forEach(function (line) {
      var li = /^\s*(?:[-*•]|(\d+)[.)])\s+(.*)$/.exec(line), hd = /^\s*#{1,6}\s+(.*)$/.exec(line);
      if (!line.trim()) { para = null; list = null; return; }
      if (hd) {
        para = null; list = null;
        var head = h(ctx, 'div', 'bb-md-h');
        inline(head, hd[1]);
        box.appendChild(head);
        return;
      }
      if (li) {
        para = null;
        var tag = li[1] ? 'ol' : 'ul';
        if (!list || list.tagName.toLowerCase() !== tag) { list = h(ctx, tag); box.appendChild(list); }
        var item = h(ctx, 'li');
        inline(item, li[2]);
        list.appendChild(item);
        return;
      }
      list = null;
      if (para) para.appendChild(h(ctx, 'br'));
      else { para = h(ctx, 'p'); box.appendChild(para); }
      inline(para, line);
    });
    return box;
  }

  // ------------------------------------------------------------ filters

  function filterControl(ctx, f) {
    var ref = resolve(ctx, f.on, null);
    if (!ref) throw new Error('Spalte fehlt');
    var st = ctx.state.filters, id = f.id, kind = f.kind || 'choice';
    var lab = h(ctx, 'div', 'bb-f');
    add(lab, h(ctx, 'span', 'bb-f-l', f.label));
    if (kind === 'choice') {
      var seen = {}, opts = [];
      ctx.sets[ref.ds].rows.forEach(function (r) {
        var k = keyOf(r[ref.col]);
        if (k !== '' && !seen[k]) { seen[k] = 1; opts.push(r[ref.col]); }
      });
      opts.sort(comparer(opts));
      if (!Array.isArray(st[id])) st[id] = [];
      var total = opts.reduce(function (n, o) { return n + formatValue(o, ref.type).length; }, 0);
      if (opts.length && opts.length <= 6 && total <= 60) {
        var chips = h(ctx, 'div', 'bb-chips');
        opts.forEach(function (o) {
          var k = keyOf(o), chip = h(ctx, 'button', 'bb-chip' + (st[id].indexOf(k) >= 0 ? ' on' : ''), formatValue(o, ref.type));
          chip.type = 'button';
          on(chip, 'click', function () {
            var cur = st[id].slice(), at = cur.indexOf(k);
            if (at >= 0) cur.splice(at, 1); else cur.push(k);
            st[id] = cur;
            chip.className = 'bb-chip' + (at >= 0 ? '' : ' on');
            changed(ctx);
          });
          chips.appendChild(chip);
        });
        lab.appendChild(chips);
      } else {
        var sel = h(ctx, 'select', 'bb-in');
        add(sel, h(ctx, 'option', '', 'Alle'));
        sel.lastChild.value = '';
        opts.forEach(function (o) {
          var op = h(ctx, 'option', '', formatValue(o, ref.type));
          op.value = keyOf(o);
          if (st[id][0] === op.value) op.selected = true;
          sel.appendChild(op);
        });
        sel.value = st[id][0] || '';
        on(sel, 'change', function () { st[id] = sel.value ? [sel.value] : []; changed(ctx); });
        lab.appendChild(sel);
      }
    } else if (kind === 'daterange') {
      if (!st[id] || typeof st[id] !== 'object') st[id] = { from: '', to: '' };
      var type = ref.type === 'month' ? 'month' : 'date';
      var pair = h(ctx, 'div', 'bb-range');
      ['from', 'to'].forEach(function (k, i) {
        var inp = h(ctx, 'input', 'bb-in');
        inp.type = type;
        inp.value = st[id][k] || '';
        inp.setAttribute('aria-label', i ? 'Bis' : 'Von');
        on(inp, 'change', function () { st[id][k] = inp.value; changed(ctx); });
        add(pair, inp);
        if (!i) add(pair, h(ctx, 'span', 'bb-muted', '–'));
      });
      lab.appendChild(pair);
    } else if (kind === 'search') {
      var s = h(ctx, 'input', 'bb-in');
      s.type = 'search';
      s.placeholder = 'Suchen';
      s.value = typeof st[id] === 'string' ? st[id] : '';
      on(s, 'input', function () { st[id] = s.value; changed(ctx); });
      lab.appendChild(s);
    } else {
      throw new Error('Filterart');
    }
    return lab;
  }

  BLOCKS.filter = function (ctx, b) {
    // the same filter in filters and layout is drawn once, in the layout
    return filterControl(ctx, ctx.filters[b.id] || b);
  };

  // ------------------------------------------------------------ inputs

  function numberInput(ctx, b, id, unit) {
    var wrap = h(ctx, 'div', 'bb-unit');
    var inp = h(ctx, 'input', 'bb-in');
    inp.type = 'number';
    if (num(b.min)[1]) inp.min = String(b.min);
    if (num(b.max)[1]) inp.max = String(b.max);
    inp.step = num(b.step)[1] ? String(b.step) : 'any';
    var v = ctx.state.values[id];
    inp.value = v === null || v === undefined ? '' : String(v);
    on(inp, 'input', function () {
      var n = num(String(inp.value).replace(',', '.'));
      ctx.state.values[id] = inp.value === '' || !n[1] ? null : n[0];
      changed(ctx);
    });
    add(wrap, inp, unit ? h(ctx, 'span', 'bb-unit-t', unit) : null);
    return wrap;
  }

  BLOCKS.input = function (ctx, b) {
    var id = b.id, st = ctx.state.values;
    if (typeof id !== 'string' || !id) throw new Error('id fehlt');
    if (!Object.prototype.hasOwnProperty.call(st, id)) st[id] = initialInput(b);
    var box = h(ctx, 'label', 'bb-f');
    var head = h(ctx, 'span', 'bb-f-l', b.label);
    var ctl;
    switch (b.kind) {
      case 'text':
        ctl = h(ctx, 'input', 'bb-in');
        ctl.type = 'text';
        ctl.value = st[id] === null ? '' : String(st[id]);
        on(ctl, 'input', function () { st[id] = ctl.value === '' ? null : ctl.value; changed(ctx); });
        break;
      case 'number': ctl = numberInput(ctx, b, id, ''); break;
      case 'money': ctl = numberInput(ctx, b, id, '€'); break;
      case 'percent': ctl = numberInput(ctx, b, id, '%'); break;
      case 'date':
        ctl = h(ctx, 'input', 'bb-in');
        ctl.type = 'date';
        ctl.value = st[id] || '';
        on(ctl, 'change', function () { st[id] = ctl.value || null; changed(ctx); });
        break;
      case 'choice': {
        if (!Array.isArray(b.options) || !b.options.length) throw new Error('keine Auswahl');
        ctl = h(ctx, 'select', 'bb-in');
        var none = h(ctx, 'option', '', '–');
        none.value = '';
        ctl.appendChild(none);
        b.options.forEach(function (o) {
          var op = h(ctx, 'option', '', String(o));
          op.value = String(o);
          if (st[id] === String(o)) op.selected = true;
          ctl.appendChild(op);
        });
        ctl.value = st[id] === null ? '' : String(st[id]);
        on(ctl, 'change', function () { st[id] = ctl.value === '' ? null : ctl.value; changed(ctx); });
        break;
      }
      case 'check': {
        box.className = 'bb-check';
        var cb = h(ctx, 'input');
        cb.type = 'checkbox';
        cb.checked = !!st[id];
        on(cb, 'change', function () { st[id] = !!cb.checked; changed(ctx); });
        add(box, cb, h(ctx, 'span', '', b.label));
        if (typeof b.hint === 'string' && b.hint) add(box, h(ctx, 'span', 'bb-hint', b.hint));
        return box;
      }
      case 'slider': {
        var min = num(b.min), max = num(b.max);
        if (!min[1] || !max[1]) throw new Error('Grenzen fehlen');
        var shown = h(ctx, 'b', 'bb-slider-v', formatValue(st[id], 'number'));
        head = h(ctx, 'span', 'bb-f-l bb-f-split');
        add(head, h(ctx, 'span', '', b.label), shown);
        ctl = h(ctx, 'input', 'bb-range-in');
        ctl.type = 'range';
        ctl.min = String(min[0]);
        ctl.max = String(max[0]);
        ctl.step = num(b.step)[1] ? String(b.step) : '1';
        ctl.value = st[id] === null ? String(min[0]) : String(st[id]);
        on(ctl, 'input', function () {
          st[id] = num(ctl.value)[0];
          shown.textContent = formatValue(st[id], 'number');
          changed(ctx);
        });
        break;
      }
      default:
        throw new Error('Eingabeart');
    }
    add(box, head, ctl);
    if (typeof b.hint === 'string' && b.hint) add(box, h(ctx, 'span', 'bb-hint', b.hint));
    return box;
  };

  BLOCKS.edittable = function (ctx, b) {
    var set = ctx.sets[b.data];
    if (!set || typeof b.id !== 'string') throw new Error('Datensatz fehlt');
    var st = ctx.state.values, id = b.id;
    var flag = b.flag ? resolve(ctx, b.flag, b.data) : null, note = b.note ? resolve(ctx, b.note, b.data) : null;
    var edit = (Array.isArray(b.edit) ? b.edit : []).map(function (c) { var r = resolve(ctx, c, b.data); return r ? r.col : ''; });
    if (!Array.isArray(st[id])) st[id] = set.rows.map(function (r) { var o = {}; Object.keys(r).forEach(function (k) { o[k] = r[k]; }); return o; });
    var rows = st[id];
    var cols = Object.keys(set.columns).filter(function (c) { return (!flag || c !== flag.col) && (!note || c !== note.col); });
    var card = h(ctx, 'div', 'bb-card bb-table');
    var table = h(ctx, 'table', 'bb-t bb-edit');
    var tr = h(ctx, 'tr');
    cols.forEach(function (c) { tr.appendChild(h(ctx, 'th', isNumType(set.columns[c]) ? 'bb-n' : '', label(c))); });
    if (note) tr.appendChild(h(ctx, 'th', '', label(note.col)));
    add(table, add(h(ctx, 'thead'), tr));
    var body = h(ctx, 'tbody');
    rows.forEach(function (r, i) {
      var row = h(ctx, 'tr', flag && truthy(r[flag.col]) ? 'bb-flagged' : '');
      cols.forEach(function (c) {
        var type = set.columns[c];
        if (edit.indexOf(c) < 0) { row.appendChild(cell(ctx, r[c], type)); return; }
        var td = h(ctx, 'td', (isNumType(type) ? 'bb-n ' : '') + 'bb-edit-c' + (flag && truthy(r[flag.col]) ? ' bb-bad' : ''));
        var inp = h(ctx, 'input', 'bb-cell');
        inp.type = isNumType(type) ? 'number' : type === 'date' ? 'date' : 'text';
        if (inp.type === 'number') inp.step = 'any';
        inp.value = val(r[c]) === null ? '' : String(r[c]);
        if (note && val(r[note.col])) inp.title = String(r[note.col]);
        on(inp, 'input', function () {
          var v = inp.value;
          if (isNumType(type)) { var n = num(v); v = v === '' || !n[1] ? null : n[0]; } else if (v === '') v = null;
          rows[i][c] = v;
          td.className = (isNumType(type) ? 'bb-n ' : '') + 'bb-edit-c';
          changed(ctx);
        });
        td.appendChild(inp);
        row.appendChild(td);
      });
      if (note) row.appendChild(h(ctx, 'td', 'bb-note', val(r[note.col]) === null ? '' : String(r[note.col])));
      body.appendChild(row);
    });
    table.appendChild(body);
    add(card, add(h(ctx, 'div', 'bb-scroll'), table));
    return card;
  };

  BLOCKS.steps = function (ctx, b, path) {
    var steps = Array.isArray(b.steps) ? b.steps : [];
    if (!steps.length) throw new Error('keine Schritte');
    var cur = Math.min(ctx.state.steps[path] || 0, steps.length - 1);
    var card = h(ctx, 'div', 'bb-card bb-steps');
    var bar = h(ctx, 'div', 'bb-steps-bar');
    steps.forEach(function (s, i) {
      var it = h(ctx, 'div', i === cur ? 'on' : i < cur ? 'done' : '');
      add(it, h(ctx, 'span', 'bb-steps-n', i + 1), h(ctx, 'span', 'bb-steps-t', s && s.title));
      bar.appendChild(it);
    });
    var foot = h(ctx, 'div', 'bb-buttons');
    function go(d) { ctx.state.steps[path] = cur + d; ctx.redraw(); }
    if (cur > 0) { var back = h(ctx, 'button', 'bb-btn', 'Zurück'); back.type = 'button'; on(back, 'click', function () { go(-1); }); foot.appendChild(back); }
    if (cur < steps.length - 1) { var next = h(ctx, 'button', 'bb-btn bb-btn-primary', 'Weiter'); next.type = 'button'; on(next, 'click', function () { go(1); }); foot.appendChild(next); }
    add(card, bar, drawBlock(ctx, steps[cur], path + '.steps.' + cur, 'step'), foot.childNodes.length ? foot : null);
    return card;
  };

  BLOCKS.step = function (ctx, b, path) {
    return drawChildren(ctx, b.children, path + '.children');
  };

  BLOCKS.checklist = function (ctx, b) {
    if (!Array.isArray(b.items) || typeof b.id !== 'string') throw new Error('keine Liste');
    var items = b.items.map(String), st = ctx.state.values;
    if (!Array.isArray(st[b.id])) st[b.id] = items.slice();
    var card = h(ctx, 'div', 'bb-card bb-checklist');
    items.forEach(function (it) {
      var row = h(ctx, 'label', 'bb-check');
      var cb = h(ctx, 'input');
      cb.type = 'checkbox';
      cb.checked = st[b.id].indexOf(it) >= 0;
      on(cb, 'change', function () {
        var keep = items.filter(function (x) { return x === it ? cb.checked : st[b.id].indexOf(x) >= 0; });
        st[b.id] = keep;
        changed(ctx);
      });
      add(row, cb, h(ctx, 'span', '', it));
      card.appendChild(row);
    });
    return card;
  };

  BLOCKS.buttons = function (ctx, b, path) {
    var list = Array.isArray(b.buttons) ? b.buttons : [];
    if (!list.length) throw new Error('keine Knöpfe');
    var box = h(ctx, 'div', 'bb-buttons');
    list.forEach(function (x, i) { add(box, drawBlock(ctx, x, path + '.buttons.' + i, 'button')); });
    return box;
  };

  BLOCKS.button = function (ctx, b) {
    var btn = h(ctx, 'button', 'bb-btn' + (b.action === 'send' ? ' bb-btn-primary' : ''), b.label);
    btn.type = 'button';
    on(btn, 'click', function () {
      if (typeof ctx.state.onSubmit === 'function') {
        ctx.state.onSubmit({ label: b.label, action: b.action }, valuesOf(ctx));
      }
    });
    return btn;
  };

  // valuesOf: what the closing buttons send – inputs, checklists, edit tables and filters.
  function valuesOf(ctx) {
    var out = {};
    Object.keys(ctx.state.values).forEach(function (k) { out[k] = ctx.state.values[k]; });
    var inputs = envOf(ctx).inputs;
    Object.keys(ctx.filters).forEach(function (id) { if (!(id in out)) out[id] = inputs[id]; });
    return out;
  }

  var DOC_ICON = ['M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z', 'M14 2v6h6'];

  BLOCKS.source = function (ctx, b) {
    if (typeof b.doc !== 'string') throw new Error('Dokument fehlt');
    var card = h(ctx, 'button', 'bb-card bb-source');
    card.type = 'button';
    var ic = sv(ctx, 'svg', { viewBox: '0 0 24 24', width: 20, height: 20, fill: 'none', stroke: 'currentColor',
      'stroke-width': 1.5, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'class': 'bb-source-ic' });
    DOC_ICON.forEach(function (d) { ic.appendChild(sv(ctx, 'path', { d: d })); });
    var body = h(ctx, 'span', 'bb-source-b');
    var head = h(ctx, 'span', 'bb-source-h');
    add(head, h(ctx, 'span', 'bb-source-d', b.doc), num(b.page)[1] ? h(ctx, 'span', 'bb-cite', 'S. ' + num(b.page)[0]) : null);
    add(body, head, typeof b.quote === 'string' && b.quote ? h(ctx, 'span', 'bb-source-q', '„' + b.quote + '“') : null);
    add(card, ic, body);
    on(card, 'click', function () {
      if (typeof ctx.state.onOpen === 'function') ctx.state.onOpen(b.doc, num(b.page)[1] ? num(b.page)[0] : null);
    });
    return card;
  };

  // marks: the differing middle of two texts, word by word (common start and end stay plain).
  function marks(a, b) {
    var x = a.split(/(\s+)/), y = b.split(/(\s+)/), s = 0;
    while (s < x.length && s < y.length && x[s] === y[s]) s++;
    var e = 0;
    while (e < x.length - s && e < y.length - s && x[x.length - 1 - e] === y[y.length - 1 - e]) e++;
    return [[x.slice(0, s).join(''), x.slice(s, x.length - e).join(''), x.slice(x.length - e).join('')],
      [y.slice(0, s).join(''), y.slice(s, y.length - e).join(''), y.slice(y.length - e).join('')]];
  }

  BLOCKS.diff = function (ctx, b, path) {
    if (!Array.isArray(b.items)) throw new Error('keine Liste');
    var items = b.items.filter(function (x) { return x && typeof x === 'object'; });
    var card = h(ctx, 'div', 'bb-card bb-diff');
    var head = h(ctx, 'div', 'bb-diff-head');
    var only = h(ctx, 'label', 'bb-check bb-small');
    var cb = h(ctx, 'input');
    cb.type = 'checkbox';
    cb.checked = !!ctx.state.diffOnly[path];
    add(only, cb, h(ctx, 'span', '', 'nur Abweichungen'));
    var changedCount = items.filter(function (x) { return x.changed === true; }).length;
    add(head, h(ctx, 'span', 'bb-pill ' + (changedCount ? 'bb-pill-warn' : 'bb-pill-ok'),
      changedCount ? changedCount + (changedCount === 1 ? ' Abweichung' : ' Abweichungen') : 'keine Abweichung'), h(ctx, 'span', 'bb-sp'), only);
    var wrap = h(ctx, 'div', 'bb-scroll');
    function draw() {
      var table = h(ctx, 'table', 'bb-t');
      var tr = h(ctx, 'tr');
      add(tr, h(ctx, 'th', '', 'Punkt'), h(ctx, 'th', '', b.left), h(ctx, 'th', '', b.right), h(ctx, 'th', 'bb-n', 'Seite'));
      add(table, add(h(ctx, 'thead'), tr));
      var body = h(ctx, 'tbody');
      items.forEach(function (it) {
        if (ctx.state.diffOnly[path] && it.changed !== true) return;
        var row = h(ctx, 'tr', it.changed === true ? 'bb-changed' : '');
        var l = it.left === undefined || it.left === null ? '' : String(it.left), r = it.right === undefined || it.right === null ? '' : String(it.right);
        var lt = h(ctx, 'td'), rt = h(ctx, 'td');
        if (it.changed === true) {
          var m = marks(l, r);
          add(lt, ctx.doc.createTextNode(m[0][0]), m[0][1] ? h(ctx, 'span', 'bb-old', m[0][1]) : null, ctx.doc.createTextNode(m[0][2]));
          add(rt, ctx.doc.createTextNode(m[1][0]), m[1][1] ? h(ctx, 'span', 'bb-new', m[1][1]) : null, ctx.doc.createTextNode(m[1][2]));
        } else {
          lt.textContent = l;
          rt.textContent = r;
        }
        add(row, add(h(ctx, 'td'), h(ctx, 'strong', '', it.topic)), lt, rt, h(ctx, 'td', 'bb-n bb-muted', num(it.page)[1] ? 'S. ' + num(it.page)[0] : ''));
        body.appendChild(row);
      });
      table.appendChild(body);
      wrap.replaceChildren(table);
    }
    on(cb, 'change', function () { ctx.state.diffOnly[path] = !!cb.checked; draw(); });
    draw();
    add(card, head, wrap);
    return card;
  };

  BLOCKS.quiz = function (ctx, b, path) {
    if (!Array.isArray(b.options) || !b.options.length) throw new Error('keine Antworten');
    var card = h(ctx, 'div', 'bb-card bb-quiz');
    function draw() {
      card.replaceChildren();
      var chosen = ctx.state.quiz[path], right = Math.trunc(num(b.answer)[0]), done = typeof chosen === 'number';
      add(card, h(ctx, 'div', 'bb-quiz-q', b.question));
      b.options.forEach(function (o, i) {
        var cls = 'bb-opt' + (done && i === right ? ' right' : '') + (done && i === chosen && i !== right ? ' wrong' : '');
        var opt = h(ctx, 'button', cls);
        opt.type = 'button';
        if (done) opt.disabled = true;
        add(opt, h(ctx, 'span', 'bb-opt-n', String.fromCharCode(65 + i)), h(ctx, 'span', '', String(o)));
        on(opt, 'click', function () {
          if (typeof ctx.state.quiz[path] === 'number') return;
          ctx.state.quiz[path] = i;
          draw();
          if (typeof ctx.state.onChange === 'function') ctx.state.onChange(ctx.state);
        });
        card.appendChild(opt);
      });
      if (done) {
        var fb = h(ctx, 'div', 'bb-quiz-f');
        add(fb, h(ctx, 'strong', chosen === right ? 'bb-ok' : 'bb-bad-t', chosen === right ? 'Richtig.' : 'Nicht ganz.'),
          typeof b.explain === 'string' && b.explain ? ctx.doc.createTextNode(' ' + b.explain) : null);
        card.appendChild(fb);
      }
    }
    draw();
    return card;
  };

  BLOCKS.letter = function (ctx, b) {
    if (typeof b.body !== 'string') throw new Error('kein Text');
    var card = h(ctx, 'div', 'bb-letter-wrap');
    if (b.title) card.appendChild(h(ctx, 'div', 'bb-letter-t', b.title));
    var paper = h(ctx, 'div', 'bb-letter');
    card.appendChild(paper);
    live(ctx, paper, function (node) {
      b.body.replace(/\r\n?/g, '\n').split(/\n\s*\n/).forEach(function (para) {
        var p = h(ctx, 'p');
        para.split('\n').forEach(function (line, li) {
          if (li) p.appendChild(h(ctx, 'br'));
          var re = /\{\{\s*([^{}]*?)\s*\}\}/g, last = 0, m;
          while ((m = re.exec(line))) {
            if (m.index > last) p.appendChild(ctx.doc.createTextNode(line.slice(last, m.index)));
            var t = inputText(ctx, m[1].replace(/^\$/, ''));
            p.appendChild(h(ctx, 'span', 'bb-hl' + (t === null ? ' bb-hl-empty' : ''), t === null ? '…' : t));
            last = m.index + m[0].length;
          }
          if (last < line.length) p.appendChild(ctx.doc.createTextNode(line.slice(last)));
        });
        node.appendChild(p);
      });
    });
    return card;
  };

  // ------------------------------------------------------------ charts

  function aggregate(rows, agg, col) {
    if (agg === 'count') {
      if (!col) return rows.length;
      return rows.filter(function (r) { var v = val(r[col]); return v !== null && v !== ''; }).length;
    }
    var nums = [];
    rows.forEach(function (r) { var n = num(r[col]); if (val(r[col]) !== null && n[1]) nums.push(n[0]); });
    if (agg === 'sum') return nums.reduce(function (a, x) { return a + x; }, 0);
    if (!nums.length) return null;
    if (agg === 'avg') return nums.reduce(function (a, x) { return a + x; }, 0) / nums.length;
    if (agg === 'min') return Math.min.apply(null, nums);
    if (agg === 'max') return Math.max.apply(null, nums);
    return null;
  }

  // chartData: the rows grouped by x (and series), at most five series (the rest is »Weitere«).
  // No y: the rows are counted. With one row per x every bar would be 1; when the title then names
  // exactly one column of numbers (»Umsatz je Monat«, column umsatz), the chart shows that column
  // (Canto, 2026-12-25). Judged on all rows, so that a filter never changes what is shown.
  function titledNumbers(ctx, b, x, s) {
    var rows = ctx.sets[x.ds].rows, seen = {}, all = ctx.sets[x.ds].columns;
    var fold = function (t) { return String(t || '').toLowerCase().replace(/ä/g, 'ae').replace(/ö/g, 'oe').replace(/ü/g, 'ue').replace(/ß/g, 'ss').replace(/[^a-z0-9]/g, ''); };
    var title = fold(b.title);
    if (rows.length < 2) return null;
    for (var i = 0; i < rows.length; i++) {
      var k = JSON.stringify([keyOf(rows[i][x.col]), s ? keyOf(rows[i][s.col]) : '']);
      if (seen[k]) return null;
      seen[k] = 1;
    }
    var cols = Object.keys(all).filter(function (c) {
      return (all[c] === 'number' || all[c] === 'money' || all[c] === 'percent') && c !== x.col && !(s && c === s.col) && fold(c).length > 2 && title.indexOf(fold(c)) >= 0;
    });
    return cols.length === 1 ? resolve(ctx, x.ds + '.' + cols[0], x.ds) : null;
  }

  function chartData(ctx, b) {
    var x = resolve(ctx, b.x, null);
    if (!x) throw new Error('x fehlt');
    var y = b.y ? resolve(ctx, b.y, x.ds) : null;
    if (b.y && !y) throw new Error('y fehlt');
    var s = b.series && b.kind !== 'donut' ? resolve(ctx, b.series, x.ds) : null;
    if (b.series && b.kind !== 'donut' && !s) throw new Error('series fehlt');
    if (!y && !b.agg && !b.y) y = titledNumbers(ctx, b, x, s);
    var agg = b.agg || (y ? 'sum' : 'count');
    if (agg !== 'count' && !y) throw new Error('y fehlt');
    var col = y ? y.col : '';
    var rows = rowsOf(ctx, x.ds);
    var MORE = '\u0000weitere';

    function groups(field) {
      var map = {}, order = [];
      rows.forEach(function (r) {
        var k = keyOf(r[field]);
        if (!map[k]) { map[k] = { key: k, raw: r[field], rows: [] }; order.push(map[k]); }
        map[k].rows.push(r);
      });
      return order;
    }
    function value(rs) { var v = aggregate(rs, agg, col); return v === null ? 0 : v; }
    function limit(list, max) {
      if (list.length <= max) return list;
      list = list.slice().sort(function (a, c) { return value(c.rows) - value(a.rows); });
      var keep = list.slice(0, max - 1), rest = { key: MORE, raw: null, label: 'Weitere', rows: [] };
      list.slice(max - 1).forEach(function (g) { rest.rows = rest.rows.concat(g.rows); });
      return keep.concat([rest]);
    }

    var cats = groups(x.col);
    var by = comparer(cats.map(function (g) { return g.raw; })), dated = by !== cmpValues;
    if (b.kind === 'donut' && !ORDERED[x.type] && !dated) cats.sort(function (a, c) { return value(c.rows) - value(a.rows); });
    else cats.sort(function (a, c) { return by(a.raw, c.raw); });
    var maxCats = b.kind === 'donut' ? 5 : (b.kind === 'line' || b.kind === 'area') && (ORDERED[x.type] || dated) ? 400 : 14;
    cats = limit(cats, maxCats);
    cats.forEach(function (g) { if (!g.label) g.label = g.key === '' ? '–' : formatValue(g.raw, x.type); });

    var series = [{ key: '', label: y ? label(y.col) : 'Anzahl', rows: rows }];
    if (s) {
      series = groups(s.col).sort(function (a, c) { return value(c.rows) - value(a.rows); });
      series = limit(series, 5);
      series.forEach(function (g) { if (!g.label) g.label = g.key === '' ? '–' : formatValue(g.raw, s.type); });
    }
    var values = cats.map(function (g) {
      return series.map(function (sr) {
        if (!s) return value(g.rows);
        var keys = {};
        sr.rows.forEach(function (r) { keys[keyOf(r[s.col])] = 1; });
        return value(g.rows.filter(function (r) { return keys[keyOf(r[s.col])]; }));
      });
    });
    return { cats: cats, series: series, values: values, type: agg === 'count' ? 'number' : y.type };
  }

  var W = 640, H = 240, PL = 70, PB = 30, PT = 12, PR = 12;

  function axes(ctx, svg, lo, hi, step, type) {
    var n = Math.round((hi - lo) / step);
    for (var i = 0; i <= n; i++) {
      var v = lo + step * i, y = PT + (H - PT - PB) * (1 - i / n);
      svg.appendChild(sv(ctx, 'line', { x1: PL, x2: W - PR, y1: y, y2: y }, 'stroke:var(--bb-line);stroke-dasharray:3 5'));
      var t = sv(ctx, 'text', { x: PL - 8, y: y + 4, 'text-anchor': 'end', 'class': 'bb-ax' });
      t.textContent = formatShort(v, type);
      svg.appendChild(t);
    }
  }

  function xLabels(ctx, svg, cats, px) {
    var step = Math.max(1, Math.ceil(cats.length / 10));
    // dates and years are left out rather than cut: »01.20…« says nothing
    var longest = cats.reduce(function (n, c) { return Math.max(n, String(c.label).length); }, 0);
    if (cats.length > 2 && cats.every(function (c) { return /^[\d.\/: -]+$/.test(String(c.label)); })) step = Math.max(step, Math.ceil(cats.length * (longest * 6.4 + 10) / (W - PL - PR)));
    var maxLen = Math.max(4, Math.floor((W - PL - PR) / Math.min(cats.length, 10) / 7));
    if (step > 1) maxLen = Math.max(maxLen, Math.floor((W - PL - PR) / cats.length * step / 7));
    cats.forEach(function (c, i) {
      if (i % step) return;
      var t = sv(ctx, 'text', { x: px(i), y: H - 10, 'text-anchor': 'middle', 'class': 'bb-ax' });
      t.textContent = shorten(c.label, maxLen);
      svg.appendChild(t);
    });
  }

  function scale(values, stacked) {
    var hi = 0, lo = 0;
    values.forEach(function (vs) {
      if (stacked) {
        var p = 0;
        vs.forEach(function (v) { if (v > 0) p += v; });
        hi = Math.max(hi, p);
      } else {
        vs.forEach(function (v) { hi = Math.max(hi, v); lo = Math.min(lo, v); });
      }
    });
    if (hi <= 0 && lo >= 0) hi = 1;
    // a round step (1, 2, 2,5 or 5 times a power of ten) with three to five lines
    var step = nice((hi - lo) / 4);
    lo = Math.floor(lo / step + 1e-9) * step;
    hi = Math.ceil(hi / step - 1e-9) * step;
    if (lo > 0) lo = 0;
    return [lo, hi, step];
  }

  function newSvg(ctx) {
    return sv(ctx, 'svg', { viewBox: '0 0 ' + W + ' ' + H, width: '100%', 'class': 'bb-svg', role: 'img' });
  }

  function barChart(ctx, d, stacked) {
    var svg = newSvg(ctx), r = scale(d.values, stacked), lo = r[0], hi = r[1];
    axes(ctx, svg, lo, hi, r[2], d.type);
    function py(v) { return PT + (H - PT - PB) * (hi - v) / (hi - lo); }
    var band = (W - PL - PR) / d.cats.length;
    var n = stacked ? 1 : d.series.length;
    var gw = Math.min(band * 0.7, 56 * n), bw = gw / n;
    d.cats.forEach(function (c, i) {
      var acc = 0, x0 = PL + i * band + (band - gw) / 2;
      d.series.forEach(function (s, j) {
        var v = d.values[i][j];
        var top, bottom;
        if (stacked) { var p = Math.max(0, v); top = py(acc + p); bottom = py(acc); acc += p; } else { top = py(Math.max(0, v)); bottom = py(Math.min(0, v)); }
        var rect = sv(ctx, 'rect', { x: (x0 + (stacked ? 0 : j * bw)).toFixed(1), y: top.toFixed(1), width: Math.max(1, bw - (stacked || n === 1 ? 0 : 2)).toFixed(1),
          height: Math.max(0, bottom - top).toFixed(1), rx: stacked ? 0 : Math.min(6, bw / 3).toFixed(1), 'class': 'bb-bar' },
          'fill:' + SHADES[j % 5] + (stacked ? ';stroke:var(--bb-card);stroke-width:1' : ''));
        tip(ctx, rect, c.label + (d.series.length > 1 ? ' · ' + s.label : '') + ': ' + formatValue(v, d.type));
        svg.appendChild(rect);
      });
    });
    if (lo < 0) svg.appendChild(sv(ctx, 'line', { x1: PL, x2: W - PR, y1: py(0), y2: py(0) }, 'stroke:var(--bb-muted)'));
    xLabels(ctx, svg, d.cats, function (i) { return PL + i * band + band / 2; });
    return svg;
  }

  // monotone: a curve through every value that never swings beyond them – no peak that is not in the data
  // (Fritsch–Carlson with harmonic slopes).
  function monotone(p) {
    var n = p.length, dx = [], m = [], t = [], i;
    function at(x, y) { return x.toFixed(1) + ',' + y.toFixed(1); }
    if (n < 3) return p.map(function (q, k) { return (k ? 'L' : 'M') + at(q[0], q[1]); }).join('');
    for (i = 0; i < n - 1; i++) { dx[i] = p[i + 1][0] - p[i][0]; m[i] = (p[i + 1][1] - p[i][1]) / dx[i]; }
    t[0] = m[0];
    t[n - 1] = m[n - 2];
    for (i = 1; i < n - 1; i++) t[i] = m[i - 1] * m[i] <= 0 ? 0 : 2 * m[i - 1] * m[i] / (m[i - 1] + m[i]);
    var s = 'M' + at(p[0][0], p[0][1]);
    for (i = 0; i < n - 1; i++) {
      s += 'C' + at(p[i][0] + dx[i] / 3, p[i][1] + t[i] * dx[i] / 3) + ' ' + at(p[i + 1][0] - dx[i] / 3, p[i + 1][1] - t[i + 1] * dx[i] / 3) +
        ' ' + at(p[i + 1][0], p[i + 1][1]);
    }
    return s;
  }
  var gradients = 0; // an id of its own for each: several views stand in one document

  function lineChart(ctx, d, area) {
    var svg = newSvg(ctx), r = scale(d.values, false), lo = r[0], hi = r[1];
    axes(ctx, svg, lo, hi, r[2], d.type);
    var n = d.cats.length;
    function px(i) { return PL + 24 + (W - PL - PR - 40) * (n === 1 ? 0.5 : i / (n - 1)); }
    function py(v) { return PT + (H - PT - PB) * (hi - v) / (hi - lo); }
    d.series.forEach(function (s, j) {
      var path = monotone(d.cats.map(function (c, i) { return [px(i), py(d.values[i][j])]; }));
      var color = SHADES[j % 5];
      if (area) {
        var id = 'bb-grad-' + (++gradients), top = d.series.length > 1 ? 0.18 : 0.32;
        svg.appendChild(add(sv(ctx, 'linearGradient', { id: id, x1: 0, x2: 0, y1: 0, y2: 1 }),
          sv(ctx, 'stop', { offset: '0%' }, 'stop-color:' + color + ';stop-opacity:' + top),
          sv(ctx, 'stop', { offset: '100%' }, 'stop-color:' + color + ';stop-opacity:0.03')));
        svg.appendChild(sv(ctx, 'path', { d: path + 'L' + px(n - 1).toFixed(1) + ',' + py(Math.max(lo, 0)).toFixed(1) + 'L' + px(0).toFixed(1) + ',' + py(Math.max(lo, 0)).toFixed(1) + 'Z', 'class': 'bb-area' },
          'fill:url(#' + id + ');--bb-c:' + color));
      }
      svg.appendChild(sv(ctx, 'path', { d: path, 'class': 'bb-line' }, 'fill:none;stroke:' + color + ';stroke-width:2.5;stroke-linejoin:round;stroke-linecap:round' +
        (DASHES[j % 5] ? ';stroke-dasharray:' + DASHES[j % 5] : '')));
      if (n <= 40) {
        d.cats.forEach(function (c, i) {
          var dot = sv(ctx, 'circle', { cx: px(i).toFixed(1), cy: py(d.values[i][j]).toFixed(1), r: i === n - 1 ? 5.5 : 3.5 }, 'fill:var(--bb-card);stroke:' + color + ';stroke-width:2');
          tip(ctx, dot, c.label + (d.series.length > 1 ? ' · ' + s.label : '') + ': ' + formatValue(d.values[i][j], d.type));
          svg.appendChild(dot);
        });
      }
    });
    xLabels(ctx, svg, d.cats, px);
    return svg;
  }

  function donut(ctx, d) {
    var parts = d.cats.map(function (c, i) { return { label: c.label, value: Math.max(0, d.values[i][0]) }; });
    var tot = parts.reduce(function (a, p) { return a + p.value; }, 0);
    var R = 64, C = 2 * Math.PI * R, off = 0;
    var svg = sv(ctx, 'svg', { viewBox: '0 0 170 170', width: 170, height: 170, 'class': 'bb-donut', role: 'img' });
    svg.appendChild(sv(ctx, 'circle', { cx: 85, cy: 85, r: R, fill: 'none', 'stroke-width': 18 }, 'stroke:var(--bb-soft)'));
    parts.forEach(function (p, i) {
      if (!tot || !p.value) return;
      var len = C * p.value / tot;
      var c = sv(ctx, 'circle', { cx: 85, cy: 85, r: R, fill: 'none', 'stroke-width': 18,
        'stroke-dasharray': Math.max(0, len - (parts.length > 1 ? 2 : 0)).toFixed(2) + ' ' + C.toFixed(2), 'stroke-dashoffset': (-off).toFixed(2), transform: 'rotate(-90 85 85)' },
        'stroke:' + SHADES[i % 5]);
      tip(ctx, c, p.label + ': ' + formatValue(p.value, d.type) + ' (' + formatNumber(p.value / tot * 100, 0) + ' %)');
      svg.appendChild(c);
      off += len;
    });
    var t = sv(ctx, 'text', { x: 85, y: 84, 'text-anchor': 'middle', 'class': 'bb-donut-v' });
    t.textContent = formatShort(tot, d.type);
    // the sum stays inside the hole (110 wide): »1.214 Mio. €« lay on the ring (both VMs, Beta 307)
    var size = Math.min(19, 98 / (t.textContent.length * 0.56));
    if (size < 19) t.setAttribute('style', 'font-size:' + size.toFixed(1) + 'px');
    var t2 = sv(ctx, 'text', { x: 85, y: 102, 'text-anchor': 'middle', 'class': 'bb-ax' });
    t2.textContent = 'gesamt';
    add(svg, t, t2);
    var box = h(ctx, 'div', 'bb-donut-box');
    var leg = h(ctx, 'div', 'bb-legend bb-legend-v');
    parts.forEach(function (p, i) {
      var it = h(ctx, 'span', 'bb-leg');
      var sw = h(ctx, 'i', 'bb-sw');
      sw.style.background = SHADES[i % 5];
      add(it, sw, h(ctx, 'span', '', p.label), h(ctx, 'span', 'bb-leg-v', formatValue(p.value, d.type) + (tot ? ' · ' + formatNumber(p.value / tot * 100, 0) + ' %' : '')));
      leg.appendChild(it);
    });
    add(box, svg, leg);
    return box;
  }

  function legend(ctx, d, lines) {
    var leg = h(ctx, 'div', 'bb-legend');
    d.series.forEach(function (s, j) {
      var it = h(ctx, 'span', 'bb-leg');
      if (lines) {
        var sw = sv(ctx, 'svg', { width: 22, height: 10, viewBox: '0 0 22 10', 'class': 'bb-sw-l' });
        sw.appendChild(sv(ctx, 'line', { x1: 1, x2: 21, y1: 5, y2: 5 }, 'stroke:' + SHADES[j % 5] + ';stroke-width:2' + (DASHES[j % 5] ? ';stroke-dasharray:' + DASHES[j % 5] : '')));
        it.appendChild(sw);
      } else {
        var sq = h(ctx, 'i', 'bb-sw');
        sq.style.background = SHADES[j % 5];
        it.appendChild(sq);
      }
      add(it, h(ctx, 'span', '', s.label));
      leg.appendChild(it);
    });
    return leg;
  }

  BLOCKS.chart = function (ctx, b) {
    var kinds = { bar: 1, stacked: 1, line: 1, area: 1, donut: 1 };
    if (!kinds[b.kind]) throw new Error('Diagrammart');
    chartData(ctx, b); // a mistake in the page shows now, not only when the data come
    var card = h(ctx, 'div', 'bb-card bb-chart');
    var title = h(ctx, 'h3', 'bb-h', b.title);
    var body = h(ctx, 'div', 'bb-chart-b');
    add(card, title, body);
    var lastW = 0;
    live(ctx, body, function (node) {
      W = Math.max(280, Math.round(node.clientWidth || 640));
      lastW = W;
      var d = chartData(ctx, b);
      if (!d.cats.length) { node.appendChild(h(ctx, 'div', 'bb-empty', 'Keine Daten')); return; }
      if (b.kind === 'donut') { node.appendChild(donut(ctx, d)); return; }
      node.appendChild(b.kind === 'line' || b.kind === 'area' ? lineChart(ctx, d, b.kind === 'area') : barChart(ctx, d, b.kind === 'stacked'));
      if (d.series.length > 1) node.appendChild(legend(ctx, d, b.kind === 'line' || b.kind === 'area'));
    });
    // drawn at the width it gets, so that the text stays small; again when the width changes
    var RO = root.ResizeObserver;
    if (typeof RO === 'function') {
      new RO(function () {
        var w = body.clientWidth || 0;
        if (w && Math.abs(Math.max(280, w) - lastW) > 4) body._bbUpdate();
      }).observe(body);
    }
    return card;
  };

  // ------------------------------------------------------------ the page

  function drawBoard(el, board, data, state) {
    state = state && typeof state === 'object' ? state : {};
    ['values', 'filters', 'tabs', 'steps', 'sort', 'quiz', 'limit', 'diffOnly'].forEach(function (k) {
      if (!state[k] || typeof state[k] !== 'object') state[k] = {};
    });
    var doc = el.ownerDocument;
    var ctx = { doc: doc, state: state, updaters: [], cache: {}, filters: {}, inputs: {}, sets: {} };
    ctx.refresh = function () {
      ctx.cache = {};
      ctx.updaters.forEach(function (u) { u(); });
    };
    ctx.redraw = function () {
      ctx.updaters = [];
      ctx.cache = {};
      // the charts grow once, when the view appears – not at every filter
      var page = h(ctx, 'div', state.drawn ? 'bb' : 'bb bb-first');
      try {
        if (typeof board === 'string') board = JSON.parse(board);
        if (!board || typeof board !== 'object' || !Array.isArray(board.layout)) throw new Error('keine Seite');
        ctx.sets = datasets(board, data);
        var inLayout = {};
        ctx.filters = {};
        ctx.inputs = {};
        walk(board.filters, 'filters', 'filter', function (b, t) {
          if (t === 'filter' && typeof b.id === 'string' && !ctx.filters[b.id]) ctx.filters[b.id] = b;
        });
        walk(board.layout, 'layout', '', function (b, t) {
          if (t === 'filter' && typeof b.id === 'string') { inLayout[b.id] = true; if (!ctx.filters[b.id]) ctx.filters[b.id] = b; }
          if (t === 'input' && typeof b.id === 'string' && !ctx.inputs[b.id]) {
            ctx.inputs[b.id] = b;
            if (!Object.prototype.hasOwnProperty.call(state.values, b.id)) state.values[b.id] = initialInput(b);
          }
        });
        if (typeof board.title === 'string' && board.title && !state.hideTitle) {
          page.appendChild(live(ctx, h(ctx, 'h2', 'bb-title'), function (node) { node.textContent = fillTemplate(ctx, board.title); }));
        }
        var top = (Array.isArray(board.filters) ? board.filters : []).filter(function (f) {
          return f && typeof f === 'object' && !inLayout[f.id];
        });
        if (top.length) {
          var bar = h(ctx, 'div', 'bb-card bb-filters');
          top.forEach(function (f, i) { add(bar, drawBlock(ctx, f, 'filters.' + i, 'filter')); });
          page.appendChild(bar);
        }
        board.layout.forEach(function (b, i) { add(page, drawBlock(ctx, b, 'layout.' + i, '')); });
      } catch (err) {
        page.replaceChildren(fail(ctx));
      }
      el.replaceChildren(page);
      state.drawn = true;
    };
    ctx.redraw();
    return { state: state, refresh: ctx.refresh, redraw: ctx.redraw };
  }

  var api = {
    drawBoard: drawBoard, evalExpr: evalExpr, parseExpr: parseExpr, formatValue: formatValue,
    formatNumber: formatNumber, formatShort: formatShort, roundHalfAway: roundHalfAway, FAIL: FAIL
  };
  root.BrainBoard = api;
  root.drawBoard = drawBoard;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof globalThis !== 'undefined' ? globalThis : this);
