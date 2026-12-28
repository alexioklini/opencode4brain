/* Brain-Agent chat: Markdown → HTML for the app's own chat view (chatview.js).

   Safe: every character of the model's text is escaped; links never navigate by themselves (the
   address sits in data-href, chatview.js hands it to the system). Fast: one pass over the lines,
   no regular expression that can run away. For streaming, safeBoundary(text) names the end of the
   last finished block (after a blank line outside a code block): what is before it is drawn once
   and kept, only the rest is drawn again with each new piece of text.

   Covers what models write: headings, paragraphs (a single line break stays a break), **bold**,
   *italic*, ~~struck~~, `code`, code blocks (```lang), lists (nested, ordered with their start),
   tasks (- [ ] / - [x]), quotes, tables (with alignment), rules, links, bare http(s) addresses.
   A code block of the language brain-ansicht becomes a place for a view (chatview.js). */
(function (root) {
  'use strict';

  function esc(s) {
    return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  // ---- inline ------------------------------------------------------------------------------
  // Code spans first (nothing inside them is markup), then links; both are held out (\ue002n\ue003) while
  // emphasis goes over the whole, so that »**[Name](…)**« and »**https://…**« are bold (Beta 319: the marks stayed).
  function inline(text) {
    var hold = [], put = function (html) { hold.push(html); return '\ue002' + (hold.length - 1) + '\ue003'; };
    return emphasis(pieces(text, put)).replace(/\ue002(\d+)\ue003/g, function (_, k) { return hold[+k]; });
  }
  function pieces(text, put) {
    var out = '', i = 0, n = text.length, spans = function (t) { return links(t, put); };
    while (i < n) {
      var tick = text.indexOf('`', i);
      if (tick < 0) { out += spans(text.slice(i)); break; }
      var run = 1;
      while (text.charAt(tick + run) === '`') run++;
      var fence = text.substr(tick, run), end = text.indexOf(fence, tick + run);
      while (end >= 0 && text.charAt(end + run) === '`') end = text.indexOf(fence, end + run + 1);
      if (end < 0) { out += spans(text.slice(i, tick + run)); i = tick + run; continue; }
      out += spans(text.slice(i, tick));
      var code = text.slice(tick + run, end);
      if (code.length > 1 && code.charAt(0) === ' ' && code.charAt(code.length - 1) === ' ') code = code.slice(1, -1);
      out += put('<code>' + esc(code) + '</code>');
      i = end + run;
    }
    return out;
  }

  // a link's target may be <in angle brackets> or hold spaces and brackets in pairs – a file the
  // model names as »…/Anhänge/kunden-test (2).csv« (Beta 252: the link broke at the bracket)
  var LINK = /\[((?:[^\[\]\n]|\[[^\[\]\n]{0,200}\]){0,500})\]\(\s*(?:<([^>\n]{1,2000})>|((?:[^()\s"]|\([^()\n]*\))(?:[^()\n"]|\([^()\n]*\)){0,1999}?))(?:\s+"[^"]*")?\s*\)|<((?:https?|mailto):[^>\s]{1,2000})>|\b(https?:\/\/[^\s<>()"'`]{1,2000}[^\s<>()"'`*.,;:!?])/g;
  function links(text, put) {
    var out = '', last = 0, m;
    LINK.lastIndex = 0;
    while ((m = LINK.exec(text))) {
      // »![…](…)«: a link too, marked; the chat view puts a picture of the chat in its place (vorschau.js)
      var pic = m[1] !== undefined && m.index > last && text.charAt(m.index - 1) === '!';
      out += esc(text.slice(last, pic ? m.index - 1 : m.index));
      if (pic) out += put(link((m[2] || m[3]).trim(), emphasis(esc(m[1])) || 'Bild', true));
      else if (m[1] !== undefined) out += put(link((m[2] || m[3]).trim(), emphasis(esc(m[1]))));
      else { var href = m[4] || m[5]; out += put(link(href, esc(href))); }
      last = LINK.lastIndex;
    }
    return out + esc(text.slice(last));
  }
  function link(href, label, pic) {
    return '<a href="#" class="cv-link' + (pic ? ' cv-pic' : '') + '" data-href="' + esc(href) + '" title="' + esc(href) + '">' + label + '</a>';
  }
  // on escaped text: ** __ * _ ~~ (an underscore only at word edges: snake_case stays)
  function emphasis(s) {
    if (s.indexOf('*') < 0 && s.indexOf('_') < 0 && s.indexOf('~') < 0) return s;
    return s
      .replace(/\*\*(?=\S)([^*]*?\S)\*\*/g, '<strong>$1</strong>')
      .replace(/(^|[^\w])__(?=\S)([^_]*?\S)__(?=[^\w]|$)/g, '$1<strong>$2</strong>')
      .replace(/(^|[^*\w])\*(?=[^\s*])([^*\n]*?[^\s*])\*(?=[^*\w]|$)/g, '$1<em>$2</em>')
      .replace(/(^|[^\w])_(?=[^\s_])([^_\n]*?[^\s_])_(?=[^\w]|$)/g, '$1<em>$2</em>')
      .replace(/~~(?=\S)([^~]*?\S)~~/g, '<del>$1</del>');
  }

  // ---- blocks --------------------------------------------------------------------------------
  var FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)[^`]*$/;
  var HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
  var RULE = /^ {0,3}([-*_])(\s*\1){2,}\s*$/;
  var ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
  var QUOTE = /^ {0,3}>\s?(.*)$/;
  var TABLE_SEP = /^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$/;

  // Citations: »[Quelle: quartalsbericht.pdf, S. 2]« after a statement becomes a small
  // number (the browser counts them per answer, chatview.css), its words in data-…; a click shows them
  // (chatview.js). The same form as in src/belege.js. Taken out before anything else: a quote may hold
  // »|« or »*«. In code blocks they stay as written. live: one still being written is not shown yet.
  var CITE = /[`*_]{0,3}\[(?:Quelle:[ \t]*|(?=[^\[\]\n"„“»]{1,160}\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?)\b[^\[\]\n"„“»]{0,80}(?:[—–-]\s*["„“»]|\](?!\())))((?:[^\[\]\n]|\[\[[A-Z_]+_\d+\]\]|\[[^\[\]\n]{0,40}\]){1,1500})\](?:\(((?:[^()\n]|\([^()\n]*\))*)\))?[`*_]{0,3}/gi;
  var CITE_FILE = /^(.*?\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?|json|xml|rtf|tiff?|png|jpe?g))(?=$|[\s,;:)])[\s,;:]*(.*)$/i;
  // a name without the marks around it; one that belongs inside stays (as belUnquote, belege.js)
  function unquote(name) {
    var t = String(name).replace(/^`+|`+$/g, ''), q = /^["„»]+([^"„“»«]*)["“«]*$/.exec(t) || /^([^"„“»«]*)["“«]+$/.exec(t);
    return q ? q[1] : t;
  }
  function citation(body) {
    var head = String(body || '').trim(), quote = '', address = '';
    var q = /^(.*?)\s*(?:[—–-]+|:)\s*[*_]{0,2}["„“”»«‚‘](.+)["“”»«‘’][*_]{0,2}[.\s]*$/.exec(head);
    if (q) { head = q[1].trim(); quote = q[2].trim(); }
    head = head.replace(/<?(https?:\/\/[^\s<>"„“”»«]+)>?/i, function (_, u) { address = u.replace(/[),.;:]+$/, ''); return ' '; })
      .replace(/\]\(\s*\)|[\[\]]/g, ' ').replace(/\(\s*\)/g, ' ').replace(/\s+/g, ' ').replace(/^[\s,;:–—-]+|[\s,;:–—-]+$/g, '');
    var f = address ? null : CITE_FILE.exec(head);
    return { name: unquote(f ? f[1] : head), ort: f ? f[2].replace(/^[\s–—-]+/, '') : '', adresse: address, zitat: quote };
  }
  // several sources in one citation: one number each (belCitationSplit in src/belege.js)
  function citeSplit(all, link) {
    if (link || /["„“”»«]/.test(all)) return [all];
    var own = function (t) { return /https?:\/\//i.test(t) || CITE_FILE.test(t.trim()); }, out = [];
    all.replace(/(https?:\/\/[^\s<>;]+?)[,;]?\s+(?:(?:und|sowie)\s+)?(?=[^\n]*https?:\/\/)/gi, '$1; ').split(/;\s+/).forEach(function (part) {
      if (out.length && !(own(part) && own(out[out.length - 1]))) out[out.length - 1] += '; ' + part;
      else out.push(out.length ? part.replace(/^\s*(?:ebenso|sowie|und|auch|siehe auch|vgl\.)\s+(?:Quelle:\s*)?|^\s*Quelle:\s*/i, '') : part);
    });
    return out;
  }
  // what the app itself told the model is no source for a reader (win-test, Beta 319); as in src/belege.js
  var OWN_WORDS = /^(?:System(?:hinweis|text|nachricht|prompt|anweisung)|Hinweis (?:von|des) Brain[ -]Agent|Brain[ -]Agent$)/i;
  function citations(text, live) {
    var list = [], last = null, out = [], fence = '', keep = [];
    text.split('\n').forEach(function (line) {
      var m = FENCE.exec(line);
      if (fence) { if (line.trim().indexOf(fence) === 0) fence = ''; keep.push(true); out.push(line); return; }
      if (m) { fence = m[1]; keep.push(true); out.push(line); return; }
      keep.push(false);
      if (line.indexOf('[') >= 0) line = line.replace(CITE, function (whole, all, link) {
        // marks around the citation alone go with it; those of the sentence stay (»**Satz [Quelle: …]**«)
        var lead = /^[`*_]*/.exec(whole)[0], trail = /[`*_]*$/.exec(whole)[0], own = lead === trail;
        return (own ? '' : lead) + citeSplit(all, link).map(function (body) {
        var c = citation(body);
        if (OWN_WORDS.test(c.name)) return '\ue003';
        if (!c.adresse && /^https?:/i.test(link || '')) c.adresse = link.trim();
        var same = /^(?:ebd\.?|ebenda|a\.\s?a\.\s?o\.?)(?=$|[\s,;:])[\s,;:]*/i;
        if (same.test(c.name) && last) c = { name: last.name, ort: c.name.replace(same, '') || c.ort || (c.zitat ? '' : last.ort), adresse: c.adresse || last.adresse, zitat: c.zitat };
        last = c;
        list.push(c);
        return '\ue000' + (list.length - 1) + '\ue001';
      }).join('') + (own ? '' : trail); }).replace(/[ \t]*\ue003/g, '');
      out.push(line);
    });
    if (live && !fence && out.length) out[out.length - 1] = out[out.length - 1].replace(/\s*[`*_]{0,3}\[(?:Q(?:u(?:e(?:l(?:l(?:e(?::[^\n]*)?)?)?)?)?)?|[^\[\]\n]{1,160}\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?)\b[^\[\]\n]{0,80}[—–]\s*["„“»][^\]\n]*)$/i, '');
    // alone on its line: at the end of the statement above (not in a table's row)
    for (var i = 1; list.length && i < out.length; i++) {
      if (keep[i] || !/^\s*(?:>\s*|[-*+]\s+)?(?:\ue000\d+\ue001[\s.]*)+$/.test(out[i])) continue;
      var to = out[i - 1].trim() ? i - 1 : i - 2;
      if (to < 0 || keep[to] || !out[to].trim() || /^\s*\|/.test(out[to]) || HEADING.test(out[to])) continue;
      out[to] += ' ' + out[i].replace(/^\s*(?:>\s*|[-*+]\s+)?/, '').trim();
      out[i] = '';
    }
    return { text: out.join('\n'), list: list };
  }
  function citeHtml(c) {
    var where = [c.name, c.ort].filter(Boolean).join(', ') || c.adresse;
    return '<span role="button" tabindex="0" class="cv-cite" data-name="' + esc(c.name) + '" data-ort="' + esc(c.ort) + '" data-adresse="' + esc(c.adresse) + '" data-zitat="' + esc(c.zitat) +
      '" aria-label="' + esc('Quelle: ' + where) + '" aria-haspopup="dialog"></span>';
  }

  function render(text, live) {
    var c = citations(String(text || '').replace(/[\ue000-\ue003]/g, '').replace(/\r\n?/g, '\n'), live);
    var html = blocks(c.text.split('\n'));
    return c.list.length ? html.replace(/[ \t]*\ue000(\d+)\ue001/g, function (_, n) { return citeHtml(c.list[+n]); }) : html;
  }

  // Under »Quellen« the working files of Tiefenrecherche, Gremium and Prüfer are no source for a reader (3 of 10
  // runs, Beta 306): a line that names nothing else is left out, the heading too when nothing remains. Only the
  // picture changes, not the text of the answer; everywhere else such a file is shown.
  var SOURCES = /^[*_\s]*(?:quellen?|quellen(?:angaben|verzeichnis))[*_\s]*:?[*_\s]*$/i;
  var OWN_FILE = /[^\s()\[\]<>`"»«]*\.opencode[\\/]work[\\/](?:tiefe|belege)[\\/][^\s()\[\]<>`"»«]*|\b(?:gremium|ergebnis|teil-\d+)\.json\b/gi;
  function ownOnly(text) {
    var rest = text.replace(/%20/g, ' ').replace(/\]\(<?[^)\n]*\.opencode[\\/]work[\\/](?:tiefe|belege)[\\/][^)\n]*\)/gi, ']').replace(OWN_FILE, '');
    return rest !== text && !/https?:|www\.|\]\(|\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?|json|png|jpe?g|tiff?)\b/i.test(rest);
  }

  function blocks(lines) {
    var out = '', i = 0, n = lines.length, m, sources = -1; // where the heading »Quellen« of the next block starts in `out`
    while (i < n) {
      var line = lines[i];
      if (!line.trim()) { i++; continue; }
      if ((m = FENCE.exec(line))) {
        var marker = m[1], lang = m[2].toLowerCase(), body = [];
        i++;
        while (i < n && !(lines[i].trim().indexOf(marker) === 0 && lines[i].trim().replace(new RegExp('^' + marker.charAt(0) + '+'), '').trim() === '' && lines[i].trim().length >= marker.length)) { body.push(lines[i]); i++; }
        var closed = i < n;
        i++;
        out += codeBlock(lang, body.join('\n'), closed);
        continue;
      }
      if ((m = HEADING.exec(line))) {
        var level = m[1].length;
        sources = SOURCES.test(m[2]) ? out.length : -1;
        out += '<h' + level + '>' + inline(m[2]) + '</h' + level + '>';
        i++;
        continue;
      }
      if (RULE.test(line)) { out += '<hr>'; i++; continue; }
      if (QUOTE.test(line)) {
        var quoted = [];
        while (i < n && lines[i].trim() && (m = QUOTE.exec(lines[i]))) { quoted.push(m[1]); i++; }
        out += '<blockquote>' + blocks(quoted) + '</blockquote>';
        continue;
      }
      if (ITEM.test(line)) {
        var list = listBlock(lines, i, sources >= 0);
        out = !list.html && sources >= 0 ? out.slice(0, sources) : out + list.html;
        sources = -1;
        i = list.end;
        continue;
      }
      if (line.indexOf('|') >= 0 && i + 1 < n && TABLE_SEP.test(lines[i + 1]) && lines[i + 1].indexOf('-') >= 0) {
        var t = tableBlock(lines, i); out += t.html; i = t.end; continue;
      }
      var para = [];
      while (i < n && lines[i].trim() && !FENCE.test(lines[i]) && !HEADING.test(lines[i]) && !RULE.test(lines[i]) &&
             !QUOTE.test(lines[i]) && !(para.length && ITEM.test(lines[i]) && !/^\s{4,}/.test(lines[i]))) {
        para.push(lines[i].replace(/^\s+/, ''));
        i++;
      }
      sources = para.length === 1 && SOURCES.test(para[0]) ? out.length : -1;
      out += '<p>' + para.map(function (p) { return inline(p.replace(/(\s{2,}|\\)$/, '')); }).join('<br>') + '</p>';
    }
    return out;
  }

  function codeBlock(lang, code, closed) {
    if (lang === 'brain-ansicht') {
      // a view of the chat in its place (chatview.js draws it once the block is complete)
      return '<div class="cv-bv" data-closed="' + (closed ? '1' : '') + '" data-text="' + esc(code) + '"></div>';
    }
    return '<div class="cv-code"><div class="cv-code-head"><span>' + esc(lang || '') + '</span>' +
      '<button type="button" class="cv-copy" title="Kopieren">Kopieren</button></div>' +
      '<pre><code' + (lang ? ' class="language-' + esc(lang) + '"' : '') + '>' + esc(code) + '</code></pre></div>';
  }

  function indentOf(s) { var m = /^\s*/.exec(s)[0]; return m.replace(/\t/g, '    ').length; }

  // listBlock: items of one level; a deeper item or an indented line belongs to the item above.
  function listBlock(lines, start, sources) {
    var first = ITEM.exec(lines[start]), base = indentOf(lines[start]);
    var ordered = /\d/.test(first[2]), num = ordered ? parseInt(first[2], 10) : 1;
    var items = [], cur = null, i = start, n = lines.length, blank = false;
    while (i < n) {
      var line = lines[i], m = ITEM.exec(line);
      if (!line.trim()) { blank = true; i++; continue; }
      var ind = indentOf(line);
      if (m && ind <= base + 1 && (/\d/.test(m[2]) === ordered)) {
        cur = { lines: [m[3]] };
        items.push(cur);
        blank = false;
        i++;
        continue;
      }
      if (cur && ind > base) { cur.lines.push(line.slice(Math.min(ind, base + (ordered ? 3 : 2)))); blank = false; i++; continue; }
      if (cur && !blank && !m && !FENCE.test(line) && !HEADING.test(line)) { cur.lines.push(line.trim()); i++; continue; }
      break;
    }
    // a blank line at the end belongs to what follows
    if (sources) items = items.filter(function (it) { return !ownOnly(it.lines.join('\n')); });
    if (!items.length) return { html: '', end: i };
    var html = items.map(function (it) {
      var task = /^\[([ xX])\]\s+(.*)$/.exec(it.lines[0]), head = '';
      if (task) { it.lines[0] = task[2]; head = '<input type="checkbox" disabled' + (task[1] !== ' ' ? ' checked' : '') + '> '; }
      var inner = it.lines.length === 1 ? inline(it.lines[0]) : blocks(it.lines).replace(/^<p>([\s\S]*?)<\/p>/, '$1');
      return '<li' + (task ? ' class="cv-task"' : '') + '>' + head + inner + '</li>';
    }).join('');
    var tag = ordered ? 'ol' : 'ul';
    return { html: '<' + tag + (ordered && num !== 1 ? ' start="' + num + '"' : '') + '>' + html + '</' + tag + '>', end: i };
  }

  function cells(line) {
    var s = line.trim();
    if (s.charAt(0) === '|') s = s.slice(1);
    if (s.charAt(s.length - 1) === '|' && s.charAt(s.length - 2) !== '\\') s = s.slice(0, -1);
    var out = [], cur = '', code = false;
    for (var i = 0; i < s.length; i++) {
      var c = s.charAt(i);
      if (c === '`') code = !code;
      if (c === '\\' && s.charAt(i + 1) === '|') { cur += '|'; i++; continue; }
      if (c === '|' && !code) { out.push(cur.trim()); cur = ''; continue; }
      cur += c;
    }
    out.push(cur.trim());
    return out;
  }
  function tableBlock(lines, start) {
    var head = cells(lines[start]), align = cells(lines[start + 1]).map(function (a) {
      var l = a.charAt(0) === ':', r = a.charAt(a.length - 1) === ':';
      return l && r ? 'center' : r ? 'right' : l ? 'left' : '';
    });
    var i = start + 2, rows = [];
    while (i < lines.length && lines[i].trim() && lines[i].indexOf('|') >= 0) { rows.push(cells(lines[i])); i++; }
    var td = function (tag, text, k) {
      return '<' + tag + (align[k] ? ' style="text-align:' + align[k] + '"' : '') + '>' + inline(text || '') + '</' + tag + '>';
    };
    var html = '<div class="cv-table"><table><thead><tr>' + head.map(function (h, k) { return td('th', h, k); }).join('') + '</tr></thead><tbody>' +
      rows.map(function (r) { return '<tr>' + head.map(function (_, k) { return td('td', r[k], k); }).join('') + '</tr>'; }).join('') +
      '</tbody></table></div>';
    return { html: html, end: i };
  }

  // safeBoundary: the end of the last finished block – after a blank line that is outside a code
  // block and not followed by more of a list or a table. 0 when nothing is finished yet.
  function safeBoundary(text) {
    var at = 0, pos = 0, fence = '', lines = text.split('\n');
    for (var k = 0; k < lines.length - 1; k++) {
      var line = lines[k];
      pos += line.length + 1;
      var m = FENCE.exec(line);
      if (fence) {
        if (line.trim().indexOf(fence) === 0 && line.trim().replace(new RegExp('^' + fence.charAt(0) + '+'), '').trim() === '') fence = '';
        if (!fence) at = pos;   // a closed code block is finished
        continue;
      }
      if (m) { fence = m[1]; continue; }
      if (!line.trim()) {
        var next = lines[k + 1];
        // a list or a table may go on after a blank line: wait for something else
        if (next !== undefined && (ITEM.test(next) || /^\s{2,}\S/.test(next))) continue;
        at = pos;
      }
    }
    return at;
  }

  var api = { render: render, citation: citation, inline: inline, safeBoundary: safeBoundary, escape: esc };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.brainMarkdown = api;
})(typeof window !== 'undefined' ? window : this);
