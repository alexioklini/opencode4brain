/* Brain-Agent – »Übersetzungen« (uebersetzungen.go, plugin opencode-uebersetzungen). Loaded before
   app.js, whose helpers ($, esc, api, sheet, go, …) it uses when its functions are called.

   Tabs: translate a text (two panes, live while typing), improve a text (changes shown, other
   wordings on request), audio to text (a file or a recording, then translated if wanted), a
   document (in its own format), and the glossary. The work is done by the local models; the page
   shows the result and keeps what was done below (»Verlauf«). The entry on the left shows only
   where the plugin is installed. */
'use strict';

var UE_TABS = [['text', 'Text übersetzen'], ['verbessern', 'Text verbessern'], ['audio', 'Audio'], ['dokument', 'Dokumente'], ['glossar', 'Glossar']];
var UE_STYLES = [['', 'Original beibehalten'], ['formell', 'Formell'], ['locker', 'Locker'], ['einfach', 'Einfach und verständlich'],
  ['technisch', 'Technisch präzise'], ['werbend', 'Überzeugend']];
var UE_WRITE = [['', 'Verbessern'], ['korrigieren', 'Nur korrigieren'], ['einfach', 'Einfach'], ['formell', 'Geschäftlich'],
  ['akademisch', 'Akademisch'], ['locker', 'Locker'], ['freundlich', 'Freundlich'], ['diplomatisch', 'Diplomatisch'], ['selbstbewusst', 'Selbstbewusst']];
var UE_ADDRESS = [['', 'Anrede automatisch'], ['sie', 'Sie'], ['du', 'du']];
var UE_LIVE_MAX = 5000; // characters translated while typing; longer texts with the button
var UE_LIVE_WAIT = 900;  // ms after the last key

// ---- data ------------------------------------------------------------------------------------

function ueState() {
  if (!state.ued) {
    state.ued = { tab: 'text', text: '', from: '', to: '', style: '', formality: '', file: '', translate: true, job: '', open: {},
      live: store('ue.live') !== '0', changes: true, glossary: null };
  }
  return state.ued;
}
function loadUe(fresh) {
  return api('GET', 'uebersetzungen' + (fresh ? '?refresh=1' : '')).then(function (res) {
    state.ue = res;
    var d = ueState();
    if (!d.to) d.to = (res.settings || {}).target || 'de';
  }).catch(function () { state.ue = state.ue || null; })
    .then(function () {
      drawSide();
      if (!isView('uebersetzungen')) return;
      ueRedraw();
      // also while a sheet is open (no redraw then): the model choice follows the settings at once
      var m = $('ue-model'), s = (state.ue || {}).settings || {};
      var want = ueState().where === 'cloud' ? s.cloud_model : s.model;
      if (m && want && m.value !== want) m.value = want;
    });
}
// ueEvent: a job moved on. The page is drawn anew without losing what is typed.
function ueEvent() {
  var before = ueJob(ueState().job);
  loadUe().then(function () {
    var now = ueJob(ueState().job);
    if (before && now && before.state === 'running' && now.state === 'failed') toast(now.error || 'Das hat nicht geklappt.');
    else if (before && now && before.state === 'running' && now.state === 'done' && (now.kind === 'dokument' || now.kind === 'audio')) toast('Fertig.');
  });
}
function ueJob(id) {
  return id ? ((state.ue || {}).jobs || []).filter(function (j) { return j.id === id; })[0] : null;
}
// ueRunList: the jobs that run now – from the window, a chat's skill or another program alike.
function ueRunList() { return ((state.ue || {}).jobs || []).filter(function (j) { return j.state === 'running' && !j.live; }); }
function ueRunning() { return ueRunList().length; }
// ueArea: what a job is, in words.
function ueArea(j) {
  if (j.kind === 'dokument') return /\.(png|jpe?g|heic|tiff?|bmp)$/i.test(j.file || j.title || '') ? 'Bild' : 'Dokument';
  return { text: 'Text', verbessern: 'Verbessern', audio: 'Audio' }[j.kind] || '';
}
function ueShort(j) {
  var t = j.file ? baseName(j.file) : String(j.title || j.input || '').replace(/\s+/g, ' ').trim();
  return t.length > 48 ? t.slice(0, 47) + '…' : t;
}
function ueSince(iso) {
  var s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
  return s < 60 ? s + ' s' : Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0') + ' min';
}
// ueRunStrip: »Läuft« – each running job with its area, languages, how far it is and »Abbrechen«; a click opens it.
function ueRunStrip() {
  var list = ueRunList();
  if (!list.length) return '';
  return '<div class="card list-card ue-run"><div class="ue-run-head">Läuft</div>' + list.map(function (j) {
    var langs = j.kind === 'verbessern' ? '' : (ueLang(j.from) || 'Erkannt') + (j.to ? ' → ' + ueLang(j.to) : '');
    var step = /\d+ von \d+/.test(j.phase || '') ? (j.phase.match(/\d+ von \d+/) || [''])[0] : j.progress ? Math.round(j.progress * 100) + ' %' : (j.phase || '');
    var bar = j.progress ? '<span class="ue-run-bar"><span style="width:' + Math.round(j.progress * 100) + '%"></span></span>' : '';
    return '<div class="ue-run-row" data-ue-show="' + j.id + '" role="button" tabindex="0"><span class="spinner small"></span>' +
      '<span class="ue-run-main"><b>' + esc(ueShort(j)) + '</b><span class="muted">' +
      esc([ueArea(j), langs, j.where === 'cloud' ? 'Cloud' : 'Lokal'].filter(Boolean).join(' · ')) + '</span></span>' +
      bar + '<span class="muted ue-run-step">' + esc(step) + '</span><span class="muted ue-run-time" data-ue-since="' + esc(j.created) + '">' + ueSince(j.created) + '</span>' +
      '<button class="btn btn-sm btn-ghost" data-ue-cancel="' + j.id + '">Abbrechen</button></div>';
  }).join('') + '</div>';
}
// The time beside a running job counts on without drawing the page anew.
if (typeof document !== 'undefined') {
  document.addEventListener('pointerdown', function () { uePress.down = true; }, true);
  ['pointerup', 'pointercancel'].forEach(function (type) {
    document.addEventListener(type, ueRelease, true);
  });
  setInterval(function () {
    document.querySelectorAll('[data-ue-since]').forEach(function (el) { el.textContent = ueSince(el.dataset.ueSince); });
  }, 1000);
}
function ueLang(code) {
  var l = ((state.ue || {}).languages || []).filter(function (x) { return x.code === code; })[0];
  return l ? l.name : '';
}

// ---- the left list -------------------------------------------------------------------------

function ueSide() {
  if (!state.ue || !state.ue.installed) return '';
  var list = ueRunList();
  // »2 Übersetzungen laufen: Darlehensvertrag.docx, …« on hovering the spinner
  var hint = list.length === 1 ? 'Eine Übersetzung läuft: ' : list.length + ' Übersetzungen laufen: ';
  hint += list.slice(0, 3).map(ueShort).join(', ') + (list.length > 3 ? ', …' : '');
  return '<div class="item menu-item' + (isView('uebersetzungen') ? ' on' : '') + '" data-go="uebersetzungen" role="button" tabindex="0">' + tile('translate', 'slate') +
    '<span class="item-main"><span class="item-title">Übersetzungen</span></span>' +
    (list.length ? '<span class="spinner small" title="' + esc(hint) + '"></span>' : '') + '</div>';
}

// ---- changes between two texts (Text verbessern) -------------------------------------------

// ueDiff: the words of b against a, as HTML: removed ones struck through, new ones marked.
function ueDiff(a, b) {
  var x = String(a).split(/(\s+)/), y = String(b).split(/(\s+)/), n = x.length, m = y.length;
  if (n * m > 400000) return esc(b); // too long to compare word by word
  var dp = [], i, j;
  for (i = 0; i <= n; i++) { dp.push(new Array(m + 1).fill(0)); }
  for (i = n - 1; i >= 0; i--) for (j = m - 1; j >= 0; j--) dp[i][j] = x[i] === y[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  var out = '';
  i = 0; j = 0;
  while (i < n || j < m) {
    if (i < n && j < m && x[i] === y[j]) { out += esc(x[i]); i++; j++; }
    else if (i < n && (j >= m || dp[i + 1][j] >= dp[i][j + 1])) { if (!/^\s+$/.test(x[i])) out += '<del>' + esc(x[i]) + '</del>'; i++; }
    else { out += /^\s+$/.test(y[j]) ? esc(y[j]) : '<ins>' + esc(y[j]) + '</ins>'; j++; }
  }
  return out.replace(/<\/ins>(\s*)<ins>/g, '$1').replace(/<\/del><del>/g, ' ');
}

// ---- the page ------------------------------------------------------------------------------

function ueSelect(id, list, value) {
  return '<select id="' + id + '">' + list.map(function (s) {
    return '<option value="' + s[0] + '"' + (s[0] === value ? ' selected' : '') + '>' + s[1] + '</option>';
  }).join('') + '</select>';
}
function ueLangSelect(id, value, auto) {
  return ueSelect(id, (auto ? [['', 'Sprache erkennen']] : []).concat(((state.ue || {}).languages || []).map(function (l) { return [l.code, esc(l.name)]; })), value);
}
function ueOptions(d, j) {
  var html = '<div class="ue-opts">';
  if (d.tab !== 'verbessern') {
    var seen = j && j.detected && !d.from && j.kind === d.tab ? '<span class="ue-seen">Erkannt: ' + esc(ueLang(j.from)) + '</span>' : '';
    html += ueLangSelect('ue-from', d.from, true) + seen;
    if (d.tab === 'text') html += '<button class="btn btn-sm btn-ghost" id="ue-swap" title="Sprachen tauschen">⇄</button>';
    else html += '<span class="muted">→</span>';
    html += ueLangSelect('ue-to', d.to, false);
    html += ueSelect('ue-formality', UE_ADDRESS, d.formality);
    if (d.tab !== 'dokument') html += ueSelect('ue-style', UE_STYLES, d.style);
  } else {
    html += ueSelect('ue-style', UE_WRITE, d.style) + ueSelect('ue-formality', UE_ADDRESS, d.formality);
  }
  html += ueModelSelect(d);
  if ((d.tab === 'text' || d.tab === 'verbessern') && d.where !== 'cloud') {
    html += '<label class="switch ue-live"><input type="checkbox" id="ue-live"' + (d.live ? ' checked' : '') + '>Beim Tippen</label>';
  }
  return html + '</div>';
}
// ueWhere: Lokal or Cloud, chosen for each job; Cloud only with the PII protection (the page gets no cloud model without it).
function ueWhere(d) {
  if (!((state.ue || {}).cloud_models || []).length) return '';
  return '<div class="seg ue-where"><button class="' + (d.where !== 'cloud' ? 'on' : '') + '" data-ue-where="lokal" title="Bleibt auf dem Gerät und im Firmennetz">Lokal</button>' +
    '<button class="' + (d.where === 'cloud' ? 'on' : '') + '" data-ue-where="cloud" title="Mit Prüfung auf persönliche Daten wie im Chat">Cloud</button></div>';
}
// ueModelSelect: the models the plugin names (uebersetzungen/skills/uebersetzen/modelle.json) – the local ones
// for »Lokal«, the cloud one for »Cloud«; nothing else the router has.
function ueModelOptions(list, value) {
  return list.map(function (m) {
    return '<option value="' + esc(m.id) + '"' + (m.id === value ? ' selected' : '') + '>' + esc(m.name) + '</option>';
  }).join('');
}
function ueModelSelect(d) {
  var s = (state.ue || {}).settings || {}, cloud = d.where === 'cloud';
  var list = cloud ? (state.ue.cloud_models || []) : (state.ue.models || []);
  if (list.length < 2) return '';
  return '<select id="ue-model" title="Modell">' + ueModelOptions(list, cloud ? s.cloud_model : s.model) + '</select>';
}
// ueCloud: what »Cloud« means, before it is used for this job.
function ueCloud(done) {
  var models = (state.ue || {}).cloud_models || [], s = (state.ue || {}).settings || {};
  var m = models.filter(function (x) { return x.id === s.cloud_model; })[0] || models[0];
  sheet('<h2>Mit einem Cloud-Modell übersetzen?</h2>' +
    '<p>Dieser Auftrag geht an <b>' + esc(m ? m.name : 'ein Cloud-Modell') + '</b>. Vorher wird er wie im Chat auf persönliche Daten geprüft: ' +
    'neue Funde bestätigst du im Prüfdialog, sie gehen nur als Platzhalter hinaus. In der Übersetzung stehen wieder die echten Werte.</p>' +
    '<p class="muted">Streng vertrauliche Dokumente bleiben hier. Aufnahmen werden immer auf dem Gerät in Text umgewandelt.</p>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="uec-no">Lokal bleiben</button><button class="btn btn-primary" id="uec-yes">Cloud verwenden</button></div></div>');
  $('uec-no').onclick = function () { closeSheet(); done(false); };
  $('uec-yes').onclick = function () { closeSheet(); done(true); };
}
function ueStatus(j, empty) {
  if (!j) return '<div class="ue-out muted">' + empty + '</div>';
  if (j.state === 'running' && j.recording) {
    // While recording: the text so far, and what may still change in grey.
    return '<div class="ue-out ue-live-text">' + (j.input || j.pending ? esc(j.input || '') + ' <span class="muted">' + esc(j.pending || '') + '</span>'
      : '<span class="muted">' + (state.ueRec ? 'Hört zu …' : 'Wird in Text umgewandelt …') + '</span>') + '</div>';
  }
  if (j.state === 'running' && !j.result) {
    var pct = j.progress ? ' ' + Math.round(j.progress * 100) + ' %' : '';
    var stop = j.kind === 'audio' || j.kind === 'dokument' ? ' <button class="btn btn-sm btn-ghost" data-ue-cancel="' + j.id + '">Abbrechen</button>' : '';
    return '<div class="ue-out muted"><span class="spinner small"></span> ' + esc(j.phase || 'Wird bearbeitet') + pct + ' …' + stop + '</div>';
  }
  if (j.state === 'cancelled') return '<div class="ue-out muted">Abgebrochen.</div>';
  if (j.state === 'failed') return '<div class="ue-out"><div class="callout err">' + icon('alert') + '<span>' + esc(j.error) + '</span></div></div>';
  return '';
}
function ueTextTab(d, j) {
  var mine = j && j.kind === d.tab ? j : null, write = d.tab === 'verbessern';
  var right = ueStatus(mine, write ? 'Der überarbeitete Text erscheint hier.' : 'Die Übersetzung erscheint hier.');
  if (!right) {
    right = write && d.changes
      ? '<div class="ue-out ue-diff" id="ue-diff">' + ueDiff(mine.input, mine.result) + '</div>'
      : '<textarea id="ue-result" class="ue-text" spellcheck="false">' + esc(mine.result) + '</textarea>';
  }
  var tools = mine && mine.state === 'done'
    ? '<div class="ue-actions">' + (write ? '<label class="switch"><input type="checkbox" id="ue-changes"' + (d.changes ? ' checked' : '') + '>Änderungen zeigen</label>' : '') +
      (!write || !d.changes ? '<button class="btn btn-sm" id="ue-alt" title="Ein Wort oder einen Satz markieren">Andere Formulierung</button>' : '') +
      ueActions(mine, true) + '</div>'
    : '';
  return '<div class="ue-grid"><div><textarea id="ue-text" class="ue-text" placeholder="' + (write ? 'Text eingeben, der besser werden soll …' : 'Text eingeben oder einfügen …') + '">' + esc(d.text) + '</textarea>' +
    '<div class="ue-bar"><span class="muted" id="ue-count">' + d.text.length + ' Zeichen</span>' +
    // while typing a running live state does not block the button: a click starts the job anew
    '<button class="btn btn-primary" id="ue-go"' + (mine && mine.state === 'running' && !mine.live ? ' disabled' : '') + '>' + (write ? 'Verbessern' : 'Übersetzen') + '</button></div></div>' +
    '<div>' + right + tools + '</div></div>';
}
function ueFileTab(d, j) {
  var audio = d.tab === 'audio', mine = j && j.kind === d.tab ? j : null;
  var html = '<div class="card ue-file"><div class="ue-pick">' + icon(audio ? 'mic' : 'file') +
    '<span class="list-main"><b>' + (d.file ? esc(baseName(d.file)) : audio ? 'Aufnahme, Audio- oder Videodatei' : 'Word, PowerPoint, Excel, PDF, Text oder Bild') + '</b>' +
    '<span class="muted">' + (d.file ? esc(shortPath(d.file)) : audio ? 'bis 25 MB' : 'Die Übersetzung bekommt das Format des Originals.') + '</span></span>' +
    '<button class="btn" id="ue-pick">' + icon('folder') + 'Datei wählen …</button>' +
    (audio ? '<button class="btn' + (state.ueRec ? ' btn-danger' : '') + '" id="ue-rec">' + icon('mic') + (state.ueRec ? 'Aufnahme beenden' : 'Aufnehmen') + '</button>' : '') + '</div>';
  if (!audio) html += '<div class="muted ue-hint">Auch Fotos und eingescannte Briefe: der Text wird auf dem Gerät erkannt.</div>';
  if (audio) html += '<label class="switch ue-then"><input type="checkbox" id="ue-translate"' + (d.translate ? ' checked' : '') + '>Anschließend übersetzen</label>';
  html += '<div class="ue-bar"><span></span><button class="btn btn-primary" id="ue-go"' + (!d.file || (mine && mine.state === 'running') ? ' disabled' : '') + '>' +
    (audio ? (d.translate ? 'Umwandeln und übersetzen' : 'In Text umwandeln') : 'Dokument übersetzen') + '</button></div></div>';
  var res = ueStatus(mine, '');
  if (res) return html + res;
  if (!mine) return html;
  if (audio) {
    html += '<div class="ue-grid"><div><div class="ue-label">Text</div><textarea class="ue-text" readonly>' + esc(mine.input) + '</textarea></div>' +
      (mine.result ? '<div><div class="ue-label">Übersetzung</div><textarea class="ue-text" readonly>' + esc(mine.result) + '</textarea></div>' : '') + '</div>';
  } else {
    html += '<div class="callout ok">' + icon('check') + '<span>Fertig: ' + esc(baseName(mine.output)) + '</span></div>';
    if (mine.note) html += '<div class="callout warn">' + icon('alert') + '<span>' + esc(mine.note) + '</span></div>';
  }
  return html + '<div class="ue-actions">' + ueActions(mine) + '</div>';
}
function ueActions(j, inline) {
  var b = '';
  if (j.kind === 'dokument') {
    b += '<button class="btn btn-sm" data-ue-open="' + j.id + '">' + icon('file') + 'Öffnen</button>' +
      '<button class="btn btn-sm" data-ue-folder="' + j.id + '">' + icon('folder') + 'Im Ordner zeigen</button>';
  } else {
    b += '<button class="btn btn-sm" data-ue-copy="' + j.id + '">Kopieren</button>';
    if (j.kind === 'audio' && (j.segments || []).length) b += '<button class="btn btn-sm" data-ue-srt="' + j.id + '">Untertitel kopieren</button>';
  }
  return b + '<button class="btn btn-sm" data-ue-chat="' + j.id + '">' + icon('chat') + 'Im Chat weiterarbeiten</button>';
}
function ueHistory(d) {
  var list = ((state.ue || {}).jobs || []).filter(function (j) { return j.kind === d.tab && j.state !== 'running'; });
  if (!list.length) return '';
  return '<div class="card list-card ue-hist"><h2>Verlauf</h2>' + list.slice(0, 30).map(function (j) {
    var open = d.open[j.id];
    var langs = j.kind === 'verbessern' ? '' : (ueLang(j.from) || 'Erkannt') + (j.to ? ' → ' + ueLang(j.to) : '');
    var row = '<button class="list-row" data-ue-row="' + j.id + '">' + icon(j.kind === 'dokument' ? 'file' : j.kind === 'audio' ? 'mic' : 'translate') +
      '<span class="list-main"><b>' + esc(j.title) + '</b><span class="muted">' + esc([ago(j.created), langs].filter(Boolean).join(' · ')) + '</span></span>' +
      (j.state === 'failed' ? '<span class="pill pill-err">Fehler</span>' : '') + '</button>';
    if (!open) return row;
    var body = j.state === 'failed' ? '<div class="callout err">' + esc(j.error) + '</div>'
      : j.kind === 'dokument' ? '<div class="muted">' + esc(shortPath(j.output)) + '</div>'
      : '<div class="ue-grid"><div class="ue-snip">' + esc(j.input) + '</div>' + (j.result ? '<div class="ue-snip">' + esc(j.result) + '</div>' : '') + '</div>';
    return row + '<div class="ue-detail">' + body + '<div class="ue-actions">' + (j.state === 'done' ? ueActions(j) : '') +
      '<button class="btn btn-sm btn-ghost btn-danger" data-ue-del="' + j.id + '">Löschen</button></div></div>';
  }).join('') + '</div>';
}
function ueGlossaryTab(d) {
  if (!d.glossary) d.glossary = (((state.ue || {}).settings || {}).glossary || []).map(function (t) { return { source: t.source, target: t.target, lang: t.lang || '' }; });
  var langs = [['', 'Alle Sprachen']].concat(((state.ue || {}).languages || []).map(function (l) { return [l.code, esc(l.name)]; }));
  var rows = d.glossary.map(function (t, i) {
    return '<div class="ue-term"><input type="text" data-ue-term="' + i + '" data-f="source" value="' + esc(t.source) + '" placeholder="Begriff">' +
      '<span class="muted">→</span><input type="text" data-ue-term="' + i + '" data-f="target" value="' + esc(t.target) + '" placeholder="Übersetzung">' +
      '<select data-ue-term="' + i + '" data-f="lang">' + langs.map(function (l) { return '<option value="' + l[0] + '"' + (l[0] === t.lang ? ' selected' : '') + '>' + l[1] + '</option>'; }).join('') + '</select>' +
      '<button class="btn btn-sm btn-ghost" data-ue-unterm="' + i + '" title="Entfernen">' + icon('x') + '</button></div>';
  }).join('');
  return '<div class="card"><h2>Feste Übersetzungen</h2>' + (rows || '<div class="empty">Noch keine Begriffe.</div>') +
    '<div class="ue-actions"><button class="btn btn-sm" id="ue-addterm">' + icon('plus') + 'Begriff</button>' +
    '<button class="btn btn-sm btn-primary" id="ue-saveterms">Speichern</button></div></div>';
}
function uePage() {
  var head = pageHead('Übersetzungen', '', '<button class="btn" id="ue-settings">' + icon('gear') + 'Einstellungen</button>');
  if (!state.ue) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var d = ueState(), j = ueJob(d.job);
  var tabs = '<div class="ue-head"><div class="seg">' + UE_TABS.map(function (t) {
    var busy = ueRunList().some(function (j) { return j.kind === t[0]; });
    return '<button class="' + (t[0] === d.tab ? 'on' : '') + '" data-ue-tab="' + t[0] + '">' + t[1] + (busy ? '<span class="ue-dot" title="Läuft"></span>' : '') + '</button>';
  }).join('') + '</div>' + (d.tab === 'glossar' ? '' : ueWhere(d)) + '</div>' + ueRunStrip();
  var warn = state.ue.models_error ? '<div class="callout err">' + icon('alert') + '<span>' + esc(state.ue.models_error) + '</span></div>' : '';
  if (d.tab === 'glossar') return '<div class="ue-page">' + head + warn + tabs + ueGlossaryTab(d) + '</div>';
  var body = d.tab === 'text' || d.tab === 'verbessern' ? ueTextTab(d, j) : ueFileTab(d, j);
  return '<div class="ue-page">' + head + warn + tabs + ueOptions(d, j) + body + ueHistory(d) + '</div>';
}
// ueRedraw keeps the text being typed and its place.
// While a button is pressed the page is not drawn anew: a job's progress arrives several times a
// second, and a button replaced between press and release loses its click (»Abbrechen« in »Läuft«,
// beta 94). The redraw follows on release.
var uePress = { down: false, waiting: false };
function ueRelease() {
  uePress.down = false;
  if (!uePress.waiting) return;
  uePress.waiting = false;
  // after the click this release belongs to
  setTimeout(function () { if (isView('uebersetzungen')) ueRedraw(); }, 0);
}
function ueRedraw() {
  if (uePress.down) { uePress.waiting = true; return; }
  var t = $('ue-text'), pos = t ? t.selectionStart : null, focus = t && document.activeElement === t;
  if (t) ueState().text = t.value;
  redrawPage(['uebersetzungen']);
  var n = $('ue-text');
  if (n && focus) { n.focus(); n.selectionStart = n.selectionEnd = pos; }
}

// ---- what the page does --------------------------------------------------------------------

function ueTake() {
  var d = ueState();
  if ($('ue-text')) d.text = $('ue-text').value;
  if ($('ue-from')) d.from = $('ue-from').value;
  if ($('ue-to')) d.to = $('ue-to').value;
  if ($('ue-style')) d.style = $('ue-style').value;
  if ($('ue-formality')) d.formality = $('ue-formality').value;
  if ($('ue-translate')) d.translate = $('ue-translate').checked;
  return d;
}
// ueStart sends the job; live: started while typing, it replaces the live one before it.
function ueStart(live) {
  var d = ueTake();
  var req = { kind: d.tab, from: d.from, to: d.tab === 'verbessern' ? '' : d.to, style: d.tab === 'dokument' ? '' : d.style, formality: d.formality };
  if (d.where === 'cloud' && !live) req.where = 'cloud';
  if (d.tab === 'text' || d.tab === 'verbessern') {
    req.text = d.text;
    var before = ueJob(d.job);
    if (before && before.live) req.replace = before.id;
    if (live) req.live = true;
  } else { req.file = d.file; req.translate = d.translate; }
  if (d.tab === 'audio' && !d.translate) req.to = '';
  d.sent = d.text;
  return api('POST', 'uebersetzungen/start', { ue: req }).then(function (j) {
    d.job = j.id;
    d.where = ''; // Cloud is chosen anew for each job
    state.ue.jobs = [j].concat((state.ue.jobs || []).filter(function (x) { return x.id !== req.replace; }));
    drawSide();
    ueRedraw();
  }).catch(function (e) { if (!live) toast(e.message); });
}
// ueTyped: after a short pause the text goes again, if it changed and is not too long.
function ueTyped() {
  var d = ueState();
  clearTimeout(ueTyped.timer);
  if (!d.live || d.where === 'cloud' || !d.text.trim() || d.text.length > UE_LIVE_MAX) return;
  ueTyped.timer = setTimeout(function () {
    var j = ueJob(d.job);
    if (d.text === d.sent || (j && j.state === 'running')) { if (j && j.state === 'running') ueTyped(); return; }
    ueStart(true);
  }, UE_LIVE_WAIT);
}
function ueCopy(text) {
  if (navigator.clipboard) navigator.clipboard.writeText(text || '').then(function () { toast('Kopiert.'); }, function () { toast('Kopieren ging nicht.'); });
}
// ueSrt: the transcript as subtitles (SubRip).
function ueSrt(j) {
  var t = function (s) {
    var ms = Math.round(s * 1000), h = Math.floor(ms / 3600000), m = Math.floor(ms / 60000) % 60, sec = Math.floor(ms / 1000) % 60;
    var two = function (n) { return ('0' + n).slice(-2); };
    return two(h) + ':' + two(m) + ':' + two(sec) + ',' + ('00' + ms % 1000).slice(-3);
  };
  return (j.segments || []).map(function (s, i) { return (i + 1) + '\n' + t(s.start) + ' --> ' + t(s.end) + '\n' + s.text + '\n'; }).join('\n');
}
function ueAlternatives(anchor) {
  var d = ueState(), area = $('ue-result'), j = ueJob(d.job);
  if (!area || !j) return;
  var a = area.selectionStart, b = area.selectionEnd, words = area.value.slice(a, b);
  if (!words.trim()) { toast('Bitte ein Wort oder einen Satz markieren.'); return; }
  anchor.disabled = true;
  api('POST', 'uebersetzungen/alternativen', { ue: { kind: j.kind, to: j.to, style: j.style, formality: j.formality, text: words, context: area.value } })
    .then(function (res) {
      popup(anchor, [{ head: 'Statt „' + words.slice(0, 40) + '“' }].concat(res.alternatives.map(function (x) {
        return { label: x, act: function () { area.value = area.value.slice(0, a) + x + area.value.slice(b); j.result = area.value; } };
      })));
    }).catch(function (e) { toast(e.message); }).then(function () { anchor.disabled = false; });
}
// ueLiveRecord: with the speech recognition of this device the text comes while recording. The
// microphone starts at once and its sound is kept until the job is there, so nothing is lost; it
// goes as 16 kHz PCM in pieces of half a second.
function ueLiveRecord() {
  if (state.ueRec) { state.ueRec.stop(); return; }
  if (!navigator.mediaDevices || !window.AudioContext) { toast('Aufnehmen ist hier nicht möglich.'); return; }
  navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true } }).then(function (stream) {
    var ctx = new AudioContext(), src = ctx.createMediaStreamSource(stream), node = ctx.createScriptProcessor(4096, 1, 1);
    var ratio = ctx.sampleRate / 16000, queue = [], id = '', ended = false, sending = Promise.resolve();
    var send = function (pcm) {
      sending = sending.then(function () {
        return fetch('/api/uebersetzungen/live/chunk?id=' + encodeURIComponent(id), { method: 'POST', headers: { 'X-Token': TOKEN, 'Content-Type': 'application/octet-stream' }, body: pcm });
      }).catch(function () { /* the job tells what went wrong */ });
    };
    var pending = [], size = 0;
    node.onaudioprocess = function (ev) {
      var input = ev.inputBuffer.getChannelData(0), n = Math.floor(input.length / ratio), out = new Int16Array(n);
      for (var i = 0; i < n; i++) { var v = Math.max(-1, Math.min(1, input[Math.floor(i * ratio)])); out[i] = v < 0 ? v * 0x8000 : v * 0x7fff; }
      pending.push(out); size += n;
      if (size < 8000) return; // half a second
      var all = new Int16Array(size), at = 0;
      pending.forEach(function (p) { all.set(p, at); at += p.length; });
      pending = []; size = 0;
      if (id) send(all.buffer); else queue.push(all.buffer);
    };
    src.connect(node); node.connect(ctx.destination);
    var d = ueTake();
    var req = { from: d.from, to: d.translate ? d.to : '', translate: d.translate, formality: d.formality };
    if (d.where === 'cloud' && d.translate) req.where = 'cloud';
    api('POST', 'uebersetzungen/live/start', { ue: req }).then(function (j) {
      id = j.id; d.job = j.id; d.where = '';
      state.ue.jobs = [j].concat(state.ue.jobs || []);
      queue.forEach(send); queue = [];
      if (ended) sending.then(function () { return api('POST', 'uebersetzungen/live/stop', { ue: { id: id } }); });
      ueRedraw();
    }).catch(function (e) { toast(e.message); state.ueRec && state.ueRec.stop(true); });
    state.ueRec = {
      stop: function (failed) {
        ended = true;
        node.disconnect(); src.disconnect(); ctx.close();
        stream.getTracks().forEach(function (t) { t.stop(); });
        state.ueRec = null;
        if (id && !failed) sending.then(function () { return api('POST', 'uebersetzungen/live/stop', { ue: { id: id } }); }).catch(function (e) { toast(e.message); });
        ueRedraw();
      },
    };
    ueRedraw();
  }).catch(function () { toast('Das Mikrofon ist nicht freigegeben.'); });
}
function ueRecord() {
  if ((state.ue || {}).here) { ueLiveRecord(); return; }
  if (state.ueRec) { state.ueRec.stop(); return; }
  if (!navigator.mediaDevices || !window.MediaRecorder) { toast('Aufnehmen ist hier nicht möglich.'); return; }
  navigator.mediaDevices.getUserMedia({ audio: true }).then(function (stream) {
    var rec = new MediaRecorder(stream), parts = [];
    rec.ondataavailable = function (ev) { if (ev.data.size) parts.push(ev.data); };
    rec.onstop = function () {
      stream.getTracks().forEach(function (t) { t.stop(); });
      state.ueRec = null;
      var blob = new Blob(parts, { type: rec.mimeType || 'audio/webm' });
      fetch('/api/uebersetzungen/aufnahme', { method: 'POST', headers: { 'X-Token': TOKEN, 'Content-Type': blob.type }, body: blob })
        .then(function (res) { return res.json().then(function (data) { if (!res.ok) throw new Error(data.error || 'Die Aufnahme ging nicht.'); return data; }); })
        .then(function (res) { ueState().file = res.file; ueRedraw(); })
        .catch(function (e) { toast(e.message); ueRedraw(); });
    };
    state.ueRec = rec;
    rec.start();
    ueRedraw();
  }).catch(function () { toast('Das Mikrofon ist nicht freigegeben.'); });
}
function ueSaveSettings(next, done, quiet) {
  return api('POST', 'uebersetzungen/settings', { ue: { settings: next } }).then(function () {
    state.ue.settings = next;
    if (!quiet) toast('Gespeichert.');
    if (done) done();
  }).catch(function (e) { toast(e.message); });
}
function ueSettings() {
  var s = (state.ue || {}).settings || {}, models = (state.ue || {}).models || [], clouds = (state.ue || {}).cloud_models || [];
  sheet('<div class="sheet-head"><div class="sheet-title">Einstellungen</div></div><div class="sheet-body">' +
    '<div class="field"><label>Bevorzugte Zielsprache</label>' + ueLangSelect('ues-target', s.target || 'de', false) + '</div>' +
    (models.length ? '<div class="field"><label>Modell</label><select id="ues-model">' + ueModelOptions(models, s.model) + '</select></div>' : '') +
    (clouds.length ? '<div class="field"><label>Cloud-Modell</label><select id="ues-cloud">' + ueModelOptions(clouds, s.cloud_model) + '</select></div>' : '') +
    // »Cloud«: new values shown first or masked without asking (not offered when the administrator decided).
    (clouds.length && piiState.mode ? '<div class="field"><label>Neue personenbezogene Daten bei »Cloud«</label><select id="ues-pii">' +
      '<option value="ask"' + (s.pii_auto ? '' : ' selected') + '>Ich entscheide</option>' +
      '<option value="auto"' + (s.pii_auto ? ' selected' : '') + '>Automatisch schützen</option></select></div>' : '') +
    '</div><div class="sheet-foot"><div class="right"><button class="btn" id="ues-cancel">Abbrechen</button><button class="btn btn-primary" id="ues-save">Speichern</button></div></div>');
  $('ues-cancel').onclick = closeSheet;
  $('ues-save').onclick = function () {
    var next = Object.assign({}, s, { target: $('ues-target').value, model: $('ues-model') ? $('ues-model').value : s.model || '', audio_engine: '',
      cloud_model: $('ues-cloud') ? $('ues-cloud').value : s.cloud_model || '', glossary: s.glossary || [],
      pii_auto: $('ues-pii') ? $('ues-pii').value === 'auto' : Boolean(s.pii_auto) });
    ueSaveSettings(next, function () { ueState().to = next.target; closeSheet(); ueRedraw(); });
  };
}
function bindUe() {
  bindPage();
  var main = $('main'), d = ueState();
  if ($('ue-settings')) $('ue-settings').onclick = ueSettings;
  main.querySelectorAll('[data-ue-tab]').forEach(function (b) {
    b.onclick = function () { ueTake(); if (d.tab !== b.dataset.ueTab) { d.tab = b.dataset.ueTab; d.file = ''; d.style = ''; } drawPane(); };
  });
  ['ue-from', 'ue-to', 'ue-style', 'ue-formality'].forEach(function (id) {
    if ($(id)) $(id).onchange = function () { ueTake(); d.sent = ''; if (d.tab === 'text' || d.tab === 'verbessern') ueTyped(); };
  });
  if ($('ue-model')) $('ue-model').onchange = function () {
    var next = Object.assign({}, (state.ue || {}).settings || {});
    next[d.where === 'cloud' ? 'cloud_model' : 'model'] = $('ue-model').value;
    ueSaveSettings(next, null, true);
  };
  if ($('ue-translate')) $('ue-translate').onchange = function () { ueTake(); ueRedraw(); };
  if ($('ue-live')) $('ue-live').onchange = function () { d.live = $('ue-live').checked; store('ue.live', d.live ? '1' : '0'); if (d.live) ueTyped(); };
  if ($('ue-changes')) $('ue-changes').onchange = function () { d.changes = $('ue-changes').checked; ueRedraw(); };
  if ($('ue-text')) $('ue-text').oninput = function () { d.text = $('ue-text').value; $('ue-count').textContent = d.text.length + ' Zeichen'; ueTyped(); };
  if ($('ue-result')) $('ue-result').oninput = function () { var j = ueJob(d.job); if (j) j.result = $('ue-result').value; };
  if ($('ue-swap')) $('ue-swap').onclick = function () {
    ueTake();
    var j = ueJob(d.job), from = d.from || (j && j.detected ? j.from : '');
    if (!from) { toast('Bitte zuerst die Ausgangssprache wählen.'); return; }
    d.from = d.to; d.to = from;
    if (j && j.kind === 'text' && j.state === 'done') { d.text = j.result; d.job = ''; d.sent = ''; }
    drawPane();
    ueTyped();
  };
  if ($('ue-go')) $('ue-go').onclick = function () { $('ue-go').disabled = true; clearTimeout(ueTyped.timer); ueStart(false); };
  if ($('ue-alt')) $('ue-alt').onclick = function () { ueAlternatives($('ue-alt')); };
  if ($('ue-pick')) $('ue-pick').onclick = function () {
    $('ue-pick').blur();
    choose('file').then(function (f) {
      // no button keeps the focus after the system's dialog: a key meant for the dialog must not
      // press »Aufnehmen« (acceptance beta 75: the microphone was asked for that way)
      if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
      if (f) { d.file = f; d.job = ''; ueRedraw(); }
    }).catch(function (e) { toast(e.message); });
  };
  if ($('ue-rec')) $('ue-rec').onclick = ueRecord;
  main.querySelectorAll('[data-ue-where]').forEach(function (b) {
    b.onclick = function () {
      ueTake();
      if (b.dataset.ueWhere !== 'cloud') { d.where = ''; ueRedraw(); return; }
      ueCloud(function (yes) { d.where = yes ? 'cloud' : ''; ueRedraw(); });
    };
  });
  main.querySelectorAll('[data-ue-show]').forEach(function (row) {
    row.onclick = function (ev) {
      if (ev.target.closest('[data-ue-cancel]')) return;
      var j = ueJob(row.dataset.ueShow);
      if (!j) return;
      ueTake();
      d.tab = j.kind; d.job = j.id;
      if (j.file) d.file = j.file;
      if (j.kind === 'text' || j.kind === 'verbessern') d.text = j.input || d.text;
      drawPane();
    };
  });
  main.querySelectorAll('[data-ue-cancel]').forEach(function (b) {
    b.onclick = function () { b.disabled = true; api('POST', 'uebersetzungen/cancel', { ue: { id: b.dataset.ueCancel } }).catch(function (e) { toast(e.message); }); };
  });
  // Glossary
  main.querySelectorAll('[data-ue-term]').forEach(function (el) {
    el.oninput = el.onchange = function () { d.glossary[+el.dataset.ueTerm][el.dataset.f] = el.value; };
  });
  main.querySelectorAll('[data-ue-unterm]').forEach(function (b) { b.onclick = function () { d.glossary.splice(+b.dataset.ueUnterm, 1); drawPane(); }; });
  if ($('ue-addterm')) $('ue-addterm').onclick = function () { d.glossary.push({ source: '', target: '', lang: '' }); drawPane(); };
  if ($('ue-saveterms')) $('ue-saveterms').onclick = function () {
    var s = state.ue.settings || {};
    var terms = d.glossary.filter(function (t) { return t.source.trim() && t.target.trim(); });
    ueSaveSettings({ target: s.target, model: s.model, text_model: s.text_model, speech_model: s.speech_model, audio_engine: s.audio_engine || '',
      cloud_model: s.cloud_model || '', glossary: terms, pii_auto: Boolean(s.pii_auto) }, function () { d.glossary = null; drawPane(); });
  };
  // History and results
  main.querySelectorAll('[data-ue-row]').forEach(function (b) {
    b.onclick = function () { d.open[b.dataset.ueRow] = !d.open[b.dataset.ueRow]; ueRedraw(); };
  });
  main.querySelectorAll('[data-ue-copy]').forEach(function (b) { b.onclick = function () { var j = ueJob(b.dataset.ueCopy) || {}; ueCopy(j.result || j.input); }; });
  main.querySelectorAll('[data-ue-srt]').forEach(function (b) { b.onclick = function () { ueCopy(ueSrt(ueJob(b.dataset.ueSrt) || {})); }; });
  main.querySelectorAll('[data-ue-open]').forEach(function (b) {
    b.onclick = function () { api('POST', 'uebersetzungen/open', { ue: { id: b.dataset.ueOpen } }).catch(function (e) { toast(e.message); }); };
  });
  main.querySelectorAll('[data-ue-folder]').forEach(function (b) {
    b.onclick = function () { api('POST', 'uebersetzungen/open', { ue: { id: b.dataset.ueFolder, kind: 'folder' } }).catch(function (e) { toast(e.message); }); };
  });
  main.querySelectorAll('[data-ue-chat]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      api('POST', 'uebersetzungen/chat', { ue: { id: b.dataset.ueChat } }).then(function (res) {
        loadChats();
        go({ kind: 'chat', id: res.id });
      }).catch(function (e) { toast(e.message); b.disabled = false; });
    };
  });
  main.querySelectorAll('[data-ue-del]').forEach(function (b) {
    b.onclick = function () {
      api('POST', 'uebersetzungen/delete', { ue: { id: b.dataset.ueDel } }).then(function () {
        if (d.job === b.dataset.ueDel) d.job = '';
        loadUe();
      }).catch(function (e) { toast(e.message); });
    };
  });
}
