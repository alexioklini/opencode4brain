/* Brain-Agent – »Skills« und »Konnektoren« (faehigkeiten.go). Loaded before app.js, whose helpers
   ($, esc, api, sheet, go, …) it uses when its functions are called.

   Two entries in the settings, each with a list built like »Wissen« (tabs, the level per row, »Öffnen«) and a
   page of settings per entry. Every entry has one of three levels, which the user may always
   change – a level that comes centrally is only a default. What comes centrally is shown; own
   skills and – where allowed – own connectors are managed here.

   Above a chat stand »Skills« and »Konnektoren« with the number this chat uses; each opens a
   window like the one of »Wissen« (search, »Dabei«, »Nicht dabei«, a switch per entry,
   »Zurücksetzen«). What is »Aus« is not listed there.

   A connector that can raise events lists them on its page, each with the agents that start on
   it and »+ Agent«. The same lists fill »Wenn etwas passiert« of an execution (local.js): the
   connector, the event and its filters as fields. Every name there comes from outside. */
'use strict';

var F_MODES = [['off', 'Aus'], ['ask', 'Auf Anfrage'], ['always', 'Immer dabei']];
var F_TABS = [['', 'Alle'], ['own', 'Eigene'], ['given', 'Vorgegeben']];
var F_KINDS = [['net', 'Adresse im Netz'], ['local', 'Programm auf diesem Gerät']];
var F_AUTH = [['login', 'Im Browser anmelden'], ['key', 'Schlüssel'], ['none', 'Nicht nötig']];
// state of a connector: the pill of its page, the word of its row
var F_STATE = { ok: ['Verbunden', 'pill-ok', 'verbunden'], login: ['Anmeldung nötig', 'pill-warn', 'Anmeldung nötig'],
  err: ['Nicht erreichbar', 'pill-err', 'nicht erreichbar'], wait: ['Wird verbunden', 'pill-warn', 'wird verbunden'] };
// The two kinds of entries: the view of the list and of one entry, the icon, the words.
var F = {
  skills: { one: 'skill', icon: 'star', title: 'Skills', sub: 'Was der Chat zusätzlich kann', gone: 'Diesen Skill gibt es nicht mehr.' },
  connectors: { one: 'connector', icon: 'plug', title: 'Konnektoren', sub: 'Verbindungen zu anderen Programmen', gone: 'Diesen Konnektor gibt es nicht mehr.' }
};

// ---- data ------------------------------------------------------------------------------------

function fList(kind) { var d = state.faeh[kind]; return d ? d.list : null; }
function fById(kind, id) { return (fList(kind) || []).filter(function (x) { return x.id === id; })[0]; }
function loadFaeh(kind) {
  var d = state.faeh;
  return api('GET', kind).then(function (res) { d[kind] = { list: res[kind] || [], mayAdd: kind === 'skills' || !!res.may_add }; d.error[kind] = ''; })
    .catch(function (e) { d[kind] = d[kind] || { list: [], mayAdd: false }; d.error[kind] = e.message; })
    .then(function () {
      // A field the user went on to keeps the cursor when the page is drawn anew.
      var at = document.activeElement, field = at && /^f[csa]-/.test(at.id || '') ? at.id : '';
      redrawFaehCard();
      redrawPage([kind, F[kind].one]);
      if (field && $(field)) $(field).focus();
    });
}
function loadSkills() { return loadFaeh('skills'); }
function loadConnectors() { return loadFaeh('connectors').then(function () { loadEvents(); }); }
// Something changed (here, in another window, or the connection of a connector).
function faehEvent() {
  loadSkills(); loadConnectors();
  state.fchat = { skills: {}, connectors: {} };
  if (isView('chat') && !$('popup')) drawChatBar(state.view.id);
}
function fCall(kind, what, body) { return api('POST', kind + '/' + what, { cap: body }); }
function fByName(a, b) { return a.name.localeCompare(b.name, 'de', { sensitivity: 'base' }) || a.name.localeCompare(b.name, 'de'); }

// ---- pieces ----------------------------------------------------------------------------------

function fIcon(kind, size) {
  return '<span class="w-ic" style="width:' + (size || 34) + 'px;height:' + (size || 34) + 'px">' + icon(F[kind].icon) + '</span>';
}
function fOptions(list, cur) {
  return list.map(function (o) { return '<option value="' + o[0] + '"' + (o[0] === cur ? ' selected' : '') + '>' + o[1] + '</option>'; }).join('');
}
function fOrigin(x) { return x.given ? 'Vorgegeben' : 'Eigene'; }
// The level of an entry as three buttons.
function fModeSeg(x) {
  return '<div class="seg w-seg">' + F_MODES.map(function (m) {
    return '<button data-fmode="' + m[0] + '" class="' + (x.mode === m[0] ? 'on' : '') + '">' + m[1] + '</button>';
  }).join('') + '</div>';
}
function fRow(label, html) { return '<div class="f-row"><label>' + label + '</label><div class="f-val">' + html + '</div></div>'; }
function fText(v) { return '<span>' + (v ? esc(v) : '–') + '</span>'; }
function fSub(title, right) { return '<div class="f-sub"><h2>' + title + '</h2>' + (right || '') + '</div>'; }
function fBack(kind) { return '<a class="link back" data-go="' + kind + '" title="Zurück">' + icon('back') + '</a>'; }
function fSetMode(kind, id, mode) {
  return fCall(kind, 'mode', { id: id, mode: mode }).then(function () { toast('Gespeichert.'); })
    .catch(function (e) { toast(e.message); }).then(function () { return loadFaeh(kind); });
}

// ---- in the settings -------------------------------------------------------------------------

// faehCard: »Skills« and »Konnektoren« stand in the settings, not in the left list (operator,
// 26.12.2026): set once, chosen per chat above it. A connector that needs a login says so here.
function faehCard() {
  return '<section class="card list-card span2" id="faeh-card">' + ['skills', 'connectors'].map(function (kind) {
    var list = fList(kind), wait = kind === 'connectors' ? (list || []).filter(function (x) { return x.mode !== 'off' && x.state === 'login'; }).length : 0;
    return '<button type="button" class="list-row" data-go="' + kind + '">' + tile(F[kind].icon, 'slate') +
      '<span class="list-main"><b>' + F[kind].title + '</b><span class="muted">' + F[kind].sub + '</span></span>' +
      '<span class="list-side">' + (wait ? '<span class="pill pill-warn">Anmeldung nötig</span>' : '') + (list ? '<span class="count">' + list.length + '</span>' : '') + '</span>' + icon('chevron') + '</button>';
  }).join('') + '</section>';
}
function redrawFaehCard() {
  var c = $('faeh-card');
  if (!c || afterPress(c, redrawFaehCard)) return;
  c.outerHTML = faehCard();
  bindGo($('faeh-card'));
}

// ---- the lists -------------------------------------------------------------------------------

function faehPage(kind) {
  var d = state.faeh[kind], error = state.faeh.error[kind];
  var head = pageHead(F[kind].title, '', d && d.mayAdd ? '<button class="btn btn-primary" id="f-new">' + icon('plus') + 'Neu</button>' : '', fBack('settings'));
  if (!d) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var tab = state.faeh.tab[kind] || '';
  var q = state[kind + 'Q'] || '';
  var rows = d.list.slice().sort(fByName).filter(function (x) { return (!tab || (tab === 'given') === !!x.given) && listMatches(q, [x.name, x.description || '']); });
  var tabs = '<div class="f-top"><div class="seg">' + F_TABS.map(function (t) {
    return '<button class="' + (t[0] === tab ? 'on' : '') + '" data-ftab="' + t[0] + '">' + t[1] + '</button>';
  }).join('') + '</div>' + (d.list.length > 8 || q ? listSearch('f-q', q, F[kind].title + ' durchsuchen …') : '') + '</div>';
  var list = rows.length ? '<div class="card list-card f-list">' + rows.map(function (x) {
    var st = kind === 'connectors' && x.mode !== 'off' && F_STATE[x.state] ? ' · ' + F_STATE[x.state][2] : '';
    return '<div class="list-row w-row">' + fIcon(kind, 26) +
      '<span class="list-main" data-fopen="' + esc(x.id) + '"><b>' + esc(x.name) + '</b><span class="muted">' + fOrigin(x) + st + '</span></span>' +
      '<span class="list-side"><select data-fmode-of="' + esc(x.id) + '" aria-label="Im Chat">' + fOptions(F_MODES, x.mode) + '</select></span>' +
      '<button class="btn btn-sm" data-fopen="' + esc(x.id) + '">Öffnen</button></div>';
  }).join('') + '</div>'
    : '<div class="empty-card">' + tile(F[kind].icon, 'slate') + '<div><b>' + (q ? 'Keine Treffer.' : tab ? 'Hier ist nichts.' : 'Noch nichts angelegt') + '</b></div></div>';
  return head + (error ? '<div class="callout err">' + esc(error) + '</div>' : '') + tabs + list;
}
function bindFaeh(kind) {
  bindPage();
  var main = $('main');
  main.querySelectorAll('[data-ftab]').forEach(function (b) { b.onclick = function () { state.faeh.tab[kind] = b.dataset.ftab; drawPane(); }; });
  main.querySelectorAll('[data-fmode-of]').forEach(function (s) { s.onchange = function () { fSetMode(kind, s.dataset.fmodeOf, s.value); }; });
  main.querySelectorAll('[data-fopen]').forEach(function (b) { b.onclick = function () { state.faeh.draft = null; go({ kind: F[kind].one, id: b.dataset.fopen }); }; });
  if ($('f-q')) bindListSearch('f-q', kind + 'Q', function () { if (isView(kind)) { main.innerHTML = faehPage(kind); bindFaeh(kind); } });
  if ($('f-new')) $('f-new').onclick = function () { if (kind === 'skills') skillNew(); else connectorSheet(); };
}

// What an entry's page shows while the list loads or when the entry is gone; '' when it is there.
function fMissing(kind, id) {
  if (fById(kind, id)) return '';
  var head = pageHead(F[kind].title, '', '', fBack(kind));
  if (!state.faeh[kind]) return head + '<div class="loading small"><div class="spinner"></div></div>';
  return head + '<div class="callout err">' + esc(state.faeh.error[kind] || F[kind].gone) + '</div>';
}
function bindFEntry(kind, id) {
  bindPage();
  var main = $('main');
  main.querySelectorAll('[data-fmode]').forEach(function (b) { b.onclick = function () { fSetMode(kind, id, b.dataset.fmode); }; });
  var del = $('f-remove');
  if (del) del.onclick = function () {
    if (!del.dataset.sure) { del.dataset.sure = '1'; del.textContent = 'Wirklich entfernen?'; return; }
    del.disabled = true;
    fCall(kind, 'remove', { id: id }).then(function () { toast('Entfernt.'); go({ kind: kind }); return loadFaeh(kind); })
      .catch(function (e) { toast(e.message); del.disabled = false; });
  };
}

// ---- a skill ---------------------------------------------------------------------------------

// »Neu«: a folder with a skill is taken in.
function skillNew() {
  choose('folder').then(function (dir) {
    if (!dir) return null;
    return fCall('skills', 'add', { folder: dir }).then(function (res) {
      toast('Hinzugefügt.');
      return loadSkills().then(function () { go({ kind: 'skill', id: res.id }); });
    });
  }).catch(function (e) { toast(e.message); });
}
function skillPage(id) {
  var missing = fMissing('skills', id);
  if (missing) return missing;
  var s = fById('skills', id), own = !s.given;
  return '<div class="w-narrow">' + pageHead(esc(s.name), '', fModeSeg(s), fBack('skills') + fIcon('skills', 44)) +
    '<div class="card f-rows">' +
      (own ? fRow('Name', '<input type="text" id="fs-name" value="' + esc(s.id) + '" spellcheck="false" autocomplete="off">') : '') +
      fRow('Beschreibung', own ? '<input type="text" id="fs-desc" value="' + esc(s.description) + '" autocomplete="off">' : fText(s.description)) +
      (own ? fRow('Ordner', '<span title="' + esc(s.dir) + '">' + esc(shortPath(s.dir)) + '</span><button class="btn btn-sm" id="fs-open">Öffnen</button>')
        : s.version ? fRow('Version', fText(s.version)) : '') +
    '</div>' + accessCard(s) + zugriffCard(s) +
    // The text is shown for every skill; only an own one can be edited.
    fSub('Anleitung', own ? '<button class="btn btn-sm" id="fs-edit">Bearbeiten</button>' : '') +
      '<div class="card"><pre class="f-doc selectable">' + esc(s.text) + '</pre></div>' +
    (own ? '<div class="f-foot"><button class="btn btn-danger" id="f-remove">Entfernen</button></div>' : '') + '</div>';
}
// Access data a skill (zugang.json) or a central connector (manifest) asks for: kept on this device
// only; a stored password is never shown, left empty it stays.
function accessCard(x) {
  if (!x.access || !x.access.length) return '';
  return fSub('Zugangsdaten', '<button class="btn btn-sm" id="fa-save">Speichern</button>') +
    '<div class="card f-rows">' + x.access.map(function (f, i) {
      // what was typed and not yet saved stays when the page is drawn anew (beta 107, win-test: a
      // change elsewhere redrew the page and emptied the fields before »Speichern«)
      var typed = accessDraft(x)[f.key];
      var id = 'fa-' + i, v = typed !== undefined ? typed : f.set ? (f.value || '') : (f.default || ''), input;
      if (f.kind === 'bool') input = '<input type="checkbox" id="' + id + '"' + (v === '1' ? ' checked' : '') + '>';
      else input = '<input type="' + (f.kind === 'secret' ? 'password' : f.kind === 'number' ? 'number' : 'text') + '" id="' + id + '" value="' +
        (f.kind === 'secret' && typed === undefined ? '' : esc(v)) + '"' + (f.kind === 'secret' && f.set ? ' placeholder="gespeichert"' : '') + ' autocomplete="off" spellcheck="false">';
      // the label names its field: a click on it puts the cursor there (people and the acceptance driver)
      return '<div class="f-row"><label for="' + id + '">' + esc(f.label) + '</label><div class="f-val">' + input +
        (f.hint ? '<div class="small muted">' + esc(f.hint) + '</div>' : '') + '</div></div>';
    }).join('') + '</div>';
}
// Mail und Kalender on a Mac: macOS asks once whether Brain Setup may read Mail and the calendar.
// »Zugriff erlauben« has it ask now, while the user looks (mail_zugriff.go).
var Z_WORDS = {
  'erlaubt': 'Erlaubt', 'nicht-gefragt': 'Noch nicht erlaubt', 'abgelehnt': 'Nicht erlaubt', 'gesperrt': 'Auf diesem Mac gesperrt',
  'nur-schreiben': 'Nur Hinzufügen erlaubt', 'frage-offen': 'macOS wartet auf Ihre Antwort', 'fehlt': 'Mail ist nicht eingerichtet',
  'startet-nicht': 'Mail startet nicht', 'unbekannt': 'Unbekannt', 'nicht-erlaubt': 'Nicht erlaubt'
};
// »Mail-Daten lesen« (Full Disk Access): macOS asks nothing; the button opens its settings page.
var Z_DATEN = { 'erlaubt': 'Erlaubt', 'nicht-erlaubt': 'Nicht erlaubt', 'fehlt': 'Mail ist nicht eingerichtet', 'unbekannt': 'Nicht möglich' };
function zugriffState() { return (state.faeh.zugriff = state.faeh.zugriff || {}); }
function zugriffCard(x) {
  if (!x.zugriff) return '';
  var z = zugriffState(), v = z.view;
  if (!v && !z.busy && !z.error) zugriffLoad(false);
  var word = function (w, what) {
    if (what === 'mail' && w === 'unbekannt') return 'Wird beim Erlauben geprüft';
    return Z_WORDS[w] || '–';
  };
  var body = z.busy === 'ask' ? '<div class="small muted">macOS fragt jetzt. Bitte im Fenster von macOS »Erlauben« bzw. »Vollzugriff erlauben« wählen.</div>'
    : z.error ? '<div class="small muted">' + esc(z.error) + '</div>' : '';
  var all = v && v.mail === 'erlaubt' && v.kalender === 'erlaubt';
  return fSub('Zugriff', '<button class="btn btn-sm' + (all ? '' : ' btn-primary') + '" id="fz-ask"' + (z.busy ? ' disabled' : '') + '>Zugriff erlauben</button>') +
    '<div class="card f-rows">' +
      fRow('Mail', fText(v ? word(v.mail, 'mail') : (z.busy ? 'Wird geprüft …' : ''))) +
      fRow('Kalender', fText(v ? word(v.kalender) : (z.busy ? 'Wird geprüft …' : ''))) +
      (v && v.mail_daten ? fRow('Mail-Daten lesen', fText(Z_DATEN[v.mail_daten] || '–') +
        (v.mail_daten === 'nicht-erlaubt' ? ' <button class="btn btn-sm" id="fz-daten">Einstellungen öffnen</button>' : '')) +
        (v.mail_daten === 'nicht-erlaubt' ? '<div class="small muted">Macht die Suche in großen Postfächern schnell: dort »Brain Setup« einschalten, danach Brain Setup neu starten.</div>' : '') : '') +
      (v && v.hinweis ? '<div class="small muted">' + esc(v.hinweis) + '</div>' : '') + body +
    '</div>';
}
function zugriffLoad(ask) {
  var z = zugriffState();
  z.busy = ask ? 'ask' : 'read';
  z.error = '';
  if (ask) drawPane();
  return fCall('skills', 'zugriff', { id: 'mail-kalender', fragen: !!ask })
    .then(function (res) { z.view = res; })
    .catch(function (e) { z.error = e.message; })
    .then(function () { z.busy = ''; if (state.view && state.view.kind === 'skill' && state.view.id === 'mail-kalender') drawPane(); });
}
function bindZugriff() {
  if ($('fz-ask')) $('fz-ask').onclick = function () { zugriffLoad(true); };
  if ($('fz-daten')) $('fz-daten').onclick = function () {
    fCall('skills', 'zugriff-einstellungen', { id: 'mail-kalender' }).catch(function (e) { zugriffState().error = e.message; drawPane(); });
    // back in the window: read the state again
    window.addEventListener('focus', function again() { window.removeEventListener('focus', again); zugriffLoad(false); });
  };
}
function accessDraft(x) {
  state.faeh.access = state.faeh.access || {};
  return state.faeh.access[x.id] || {};
}
function bindAccess(kind, id, reload) {
  if (!$('fa-save')) return;
  (fById(kind, id).access || []).forEach(function (f, i) {
    var el = $('fa-' + i);
    el.oninput = el.onchange = function () {
      var all = state.faeh.access = state.faeh.access || {};
      (all[id] = all[id] || {})[f.key] = f.kind === 'bool' ? (el.checked ? '1' : '0') : el.value;
    };
  });
  $('fa-save').onclick = function () {
    var x = fById(kind, id), values = {};
    (x.access || []).forEach(function (f, i) {
      var el = $('fa-' + i);
      values[f.key] = f.kind === 'bool' ? (el.checked ? '1' : '0') : el.value;
    });
    fCall(kind, 'access', { id: id, values: values }).then(function () {
      if (state.faeh.access) delete state.faeh.access[id];
      toast('Gespeichert.');
      return reload();
    })
      .catch(function (e) { toast(e.message); });
  };
}
function bindSkill(id) {
  bindFEntry('skills', id);
  var save = function () {
    fCall('skills', 'save', { id: id, name: $('fs-name').value.trim(), description: $('fs-desc').value }).then(function (res) {
      toast('Gespeichert.');
      if (res.id && res.id !== id) { state.view = { kind: 'skill', id: res.id }; store('view', JSON.stringify(state.view)); }
      return loadSkills();
    }).catch(function (e) { toast(e.message); drawPane(); });
  };
  ['fs-name', 'fs-desc'].forEach(function (f) { if ($(f)) $(f).onchange = save; });
  bindAccess('skills', id, loadSkills);
  bindZugriff();
  ['open', 'edit'].forEach(function (what) {
    if ($('fs-' + what)) $('fs-' + what).onclick = function () { fCall('skills', what, { id: id }).catch(function (e) { toast(e.message); }); };
  });
}

// ---- a connector -----------------------------------------------------------------------------

// The fields of a connector as the page or the dialog holds them (prefix: fc for the page, fn for
// the dialog).
function connectorFields(prefix) {
  var local = $(prefix + '-kind').value === 'local';
  return { title: $(prefix + '-name').value.trim(), description: $(prefix + '-desc') ? $(prefix + '-desc').value : '',
    local: local, address: $(prefix + '-addr').value.trim(), auth: local && $(prefix + '-auth').value === 'login' ? 'none' : $(prefix + '-auth').value };
}
// A program on this device has no sign-in with the browser.
function fAuthOptions(local, cur) {
  return fOptions(F_AUTH.filter(function (o) { return !local || o[0] !== 'login'; }), local && cur === 'login' ? 'none' : cur);
}
// »Neu«: the dialog.
function connectorSheet() {
  var n = { title: '', local: false, address: '', auth: 'login' };
  var draw = function () {
    sheet('<div class="sheet-head"><div class="sheet-title">Konnektor hinzufügen</div></div><div class="sheet-body">' +
      '<div class="field"><label for="fn-name">Name</label><input type="text" id="fn-name" value="' + esc(n.title) + '" autocomplete="off"></div>' +
      '<div class="field"><label for="fn-kind">Art</label><select id="fn-kind">' + fOptions(F_KINDS, n.local ? 'local' : 'net') + '</select></div>' +
      '<div class="field"><label for="fn-addr">' + (n.local ? 'Programm' : 'Adresse') + '</label><input type="text" id="fn-addr" value="' + esc(n.address) + '"' +
        (n.local ? '' : ' placeholder="https://"') + ' spellcheck="false" autocomplete="off"></div>' +
      '<div class="field"><label for="fn-auth">Anmeldung</label><select id="fn-auth">' + fAuthOptions(n.local, n.auth) + '</select></div>' +
      '<div class="callout err hidden" id="fn-err"></div></div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="fn-cancel">Abbrechen</button>' +
        '<button class="btn btn-primary" id="fn-ok">Hinzufügen</button></div></div>');
    $('fn-kind').onchange = function () { n = connectorFields('fn'); n.address = ''; draw(); };
    $('fn-cancel').onclick = closeSheet;
    $('fn-ok').onclick = function () {
      n = connectorFields('fn');
      $('fn-ok').disabled = true;
      fCall('connectors', 'add', n).then(function (res) {
        closeSheet();
        toast('Hinzugefügt.');
        return loadConnectors().then(function () { go({ kind: 'connector', id: res.id }); });
      }).catch(function (e) { $('fn-err').textContent = e.message; $('fn-err').classList.remove('hidden'); $('fn-ok').disabled = false; });
    };
    $('fn-name').focus();
  };
  draw();
}
// Signing in opens the browser; the page hears when it is over (faehEvent).
function connectorLogin(id) { return fCall('connectors', 'login', { id: id }); }
function connectorLogout(id) { return fCall('connectors', 'logout', { id: id }); }

function connectorPage(id) {
  var missing = fMissing('connectors', id);
  if (missing) return missing;
  var c = fById('connectors', id), edit = c.editable;
  // »Art« was switched and the new address is not typed yet: the page holds that until it is saved.
  var draft = state.faeh.draft && state.faeh.draft.id === id ? state.faeh.draft : null;
  var local = draft ? draft.local : c.local, auth = draft ? draft.auth : c.auth, address = draft ? draft.address : c.address;
  var st = c.mode !== 'off' && F_STATE[c.state] ? '<span class="pill ' + F_STATE[c.state][1] + '">' + F_STATE[c.state][0] + '</span>' : '';
  var sign;
  if (auth === 'key') {
    sign = fRow('Schlüssel', edit ? '<input type="password" id="fc-key" autocomplete="off"' + (c.has_key ? ' placeholder="••••••••"' : '') + '>' +
      '<button class="btn btn-sm" id="fc-key-save">Speichern</button>' : fText(c.has_key ? '••••••••' : ''));
  } else if (auth === 'login') {
    var can = c.mode !== 'off' && !draft;
    sign = fRow('Status', c.state === 'wait' && can ? '<span class="muted">wird verbunden</span>'
      : c.state === 'ok' && can ? '<span>Angemeldet</span><button class="btn btn-sm" id="fc-logout">Abmelden</button>'
      : '<button class="btn btn-sm' + (c.state === 'login' ? ' btn-primary' : '') + '" id="fc-login"' + (can ? '' : ' disabled') + '>Anmelden</button>');
  } else sign = fRow('Angemeldet', '<span class="muted">Nicht nötig</span>');
  return '<div class="w-narrow">' + pageHead(esc(c.name), '', st + fModeSeg(c), fBack('connectors') + fIcon('connectors', 44)) +
    '<div class="card f-rows">' +
      (edit ? fRow('Name', '<input type="text" id="fc-name" value="' + esc(c.name) + '" autocomplete="off">') +
          fRow('Beschreibung', '<input type="text" id="fc-desc" value="' + esc(c.description) + '" autocomplete="off">') +
          fRow('Art', '<select id="fc-kind">' + fOptions(F_KINDS, local ? 'local' : 'net') + '</select>')
        : fRow('Beschreibung', fText(c.description))) +
      // where a connector that comes centrally lives is nothing the user needs to see
      (c.given ? '' : fRow(local ? 'Programm' : 'Adresse', edit ? '<input type="text" id="fc-addr" value="' + esc(address) + '"' + (local ? '' : ' placeholder="https://"') +
        ' spellcheck="false" autocomplete="off">' : fText(c.address))) +
    '</div>' +
    fSub('Anmeldung') + '<div class="card f-rows">' +
      (edit ? fRow('Art', '<select id="fc-auth">' + fAuthOptions(local, auth) + '</select>') : '') + sign +
      // always (operator 2026-12-22): after a new state of the connector its new tools and guide come at once
      (c.mode !== 'off' && !draft && (c.state === 'ok' || c.state === 'err') ? fRow('Verbindung', (c.state === 'err' ? '' : '<span class="muted">Nach einer neuen Version des Konnektors</span>') +
        '<button class="btn btn-sm' + (c.state === 'err' ? ' btn-primary' : '') + '" id="fc-again">Erneut verbinden</button>') : '') +
    '</div>' + accessCard(c) +
    eventsCard(c) + guideCard(c) +
    (edit ? '<div class="f-foot"><button class="btn btn-danger" id="f-remove">Entfernen</button></div>' : '') + '</div>';
}
function bindConnector(id) {
  bindFEntry('connectors', id);
  var c = fById('connectors', id);
  if (!c) return;
  $('main').querySelectorAll('[data-fevent]').forEach(function (b) {
    b.onclick = function () { var ev = fEvents(id)[+b.dataset.fevent]; if (ev) eventAgentNew(id, ev.name); };
  });
  var save = function () {
    var f = connectorFields('fc');
    if (!f.address) { state.faeh.draft = { id: id, local: f.local, auth: f.auth, address: '' }; return; }
    fCall('connectors', 'save', { id: id, title: f.title, description: f.description, local: f.local, address: f.address, auth: f.auth }).then(function () {
      state.faeh.draft = null;
      toast('Gespeichert.');
      return loadConnectors();
    }).catch(function (e) { toast(e.message); });
  };
  ['fc-name', 'fc-desc', 'fc-addr', 'fc-auth'].forEach(function (f) { if ($(f)) $(f).onchange = save; });
  if ($('fc-kind')) $('fc-kind').onchange = function () {
    var f = connectorFields('fc');
    state.faeh.draft = f.local === c.local ? null : { id: id, local: f.local, auth: f.auth, address: '' };
    drawPane();
    if ($('fc-addr')) $('fc-addr').focus();
  };
  bindAccess('connectors', id, loadConnectors);
  if ($('fc-key-save')) $('fc-key-save').onclick = function () {
    fCall('connectors', 'key', { id: id, key: $('fc-key').value }).then(function () { toast('Gespeichert.'); return loadConnectors(); })
      .catch(function (e) { toast(e.message); });
  };
  ['login', 'logout'].forEach(function (what) {
    var b = $('fc-' + what);
    if (b) b.onclick = function () {
      b.disabled = true;
      (what === 'login' ? connectorLogin(id) : connectorLogout(id)).catch(function (e) { toast(e.message); }).then(loadConnectors);
    };
  });
  bindGuide(c);
  if ($('fc-again')) $('fc-again').onclick = function () {
    $('fc-again').disabled = true;
    if (state.faeh.guides) delete state.faeh.guides[id];
    fCall('connectors', 'reconnect', { id: id }).then(function () { toast('Neu verbunden.'); }, function (e) { toast(e.message); }).then(loadConnectors);
  };
}

// ---- what a connector tells the model (»Leitfaden ansehen«) -------------------------------------

// The connector is asked when its page opens; the answer is kept for the page (and in the service
// for ten minutes). Only a connector with a guide or instructions shows the card.
function guideCard(c) {
  if (c.mode === 'off') return '';
  var g = (state.faeh.guides || {})[c.id];
  if (!g || (!g.guide && !g.instructions)) return '<div id="fc-guide"></div>';
  return '<div id="fc-guide">' + fSub('Wissen') + '<div class="card f-rows">' +
    fRow('Leitfaden', '<span class="muted">Was das Modell über diesen Konnektor erfährt</span><button class="btn btn-sm" id="fc-guide-open">Ansehen</button>') +
    '</div></div>';
}
function bindGuide(c) {
  if (c.mode === 'off') return;
  state.faeh.guides = state.faeh.guides || {};
  var open = function () {
    var g = state.faeh.guides[c.id] || {};
    var s = sheet('<div class="sheet-head"><div class="sheet-title">Leitfaden: ' + esc(c.name) + '</div></div>' +
      '<div class="sheet-body selectable">' +
      (g.instructions ? '<p class="muted">Geht mit jeder Anfrage an das Modell:</p><div class="callout">' + esc(g.instructions) + '</div>' : '') +
      (g.guide ? (g.instructions ? '<p class="muted">Liest das Modell vor der ersten Abfrage:</p>' : '') + '<div class="w-summary">' + mdHtml(g.guide) + '</div>' : '') +
      '</div><div class="sheet-foot"><div class="right"><button class="btn btn-primary" id="fc-guide-close">Schließen</button></div></div>', true);
    s.querySelector('#fc-guide-close').onclick = closeSheet;
  };
  if ($('fc-guide-open')) $('fc-guide-open').onclick = open;
  if (state.faeh.guides[c.id]) return;
  state.faeh.guides[c.id] = { loading: true };
  api('GET', 'connectors/guide?name=' + encodeURIComponent(c.id)).then(function (g) {
    state.faeh.guides[c.id] = { guide: g.guide || '', instructions: g.instructions || '' };
  }, function () { delete state.faeh.guides[c.id]; }).then(function () {
    var place = $('fc-guide');
    if (!place) return;
    var html = guideCard(c), box = document.createElement('div');
    box.innerHTML = html;
    place.replaceWith(box.firstChild);
    if ($('fc-guide-open')) $('fc-guide-open').onclick = open;
  });
}

// ---- the events of a connector ----------------------------------------------------------------

// loadEvents: per connector that is not »Aus« the events it can raise, with the agents that start
// on them. An open execution takes the lists when they come.
function loadEvents() {
  var before = JSON.stringify(state.faeh.events);
  return api('GET', 'connectors/events').then(function (res) { state.faeh.events = res.connectors || {}; }, function () { state.faeh.events = state.faeh.events || {}; })
    .then(function () {
      if (JSON.stringify(state.faeh.events) === before) return;
      var at = document.activeElement, field = at && /^f[csa]-/.test(at.id || '') ? at.id : '';
      redrawPage(['connector', 'mine']);
      if (field && $(field)) $(field).focus();
      if (state.faeh.eventSheet && $('x-event')) state.faeh.eventSheet();
    });
}
function fEvents(id) { return (state.faeh.events || {})[id] || []; }
function eventFind(server, name) { return fEvents(server).filter(function (ev) { return ev.name === name; })[0]; }
// The title of an event; its name only when the connector gave none.
function eventLabel(server, name) { var ev = eventFind(server, name); return ev && ev.title ? ev.title : name; }
// The connectors an agent can start on: not »Aus«, with events.
function eventConnectors() {
  return (fList('connectors') || []).filter(function (c) { return c.mode !== 'off' && fEvents(c.id).length; }).sort(fByName);
}
// eventGone: the connector of a stored trigger is gone or »Aus«, or no longer names the event.
// Nothing is said before the lists are there.
function eventGone(ev) {
  if (!ev || !ev.server || !fList('connectors')) return false;
  var c = fById('connectors', ev.server);
  if (!c || c.mode === 'off') return true;
  return !!state.faeh.events && !eventFind(ev.server, ev.event);
}
var EVENT_GONE = 'Konnektor nicht verfügbar';

// The section of a connector's page; nothing without events.
function eventsCard(c) {
  var list = c.mode === 'off' ? [] : fEvents(c.id);
  if (!list.length) return '';
  return fSub('Ereignisse') + '<div class="card list-card">' + list.map(function (ev, i) {
    return '<div class="list-row"><span class="list-main"><b>' + esc(ev.title || ev.name) + '</b></span>' +
      (ev.agents || []).map(function (a) { return '<span class="pill pill-muted">' + esc(a.name) + '</span>'; }).join('') +
      '<span class="row-btns"><button class="btn btn-sm" data-fevent="' + i + '">' + icon('plus') + 'Agent</button></span></div>';
  }).join('') + '</div>';
}
// »+ Agent«: a new own agent; once it is switched live, its execution opens with this event.
function eventAgentNew(server, name) {
  state.edit = null;
  state.eventStart = { server: server, event: name, id: '' };
  go({ kind: 'edit', id: '' });
}

// eventChoice: what »Wenn etwas passiert« of an execution holds – the stored trigger and what the
// two lists show. A stored one that cannot be chosen any more stays until another is picked; a
// new execution starts with the first event there is.
function eventChoice(stored) {
  var ch = { stored: stored && stored.server ? stored : null, server: '', event: '', args: {}, touched: false };
  eventChoiceInit(ch);
  return ch;
}
function eventChoiceInit(ch) {
  var s = ch.stored, cs = eventConnectors();
  ch.server = ch.event = ''; ch.args = {};
  if (s && !eventGone(s) && cs.some(function (c) { return c.id === s.server; }) && eventFind(s.server, s.event)) {
    ch.server = s.server; ch.event = s.event; ch.args = s.args && typeof s.args === 'object' ? s.args : {};
  } else if (!s && cs.length) {
    ch.server = cs[0].id; ch.event = fEvents(cs[0].id)[0].name;
  }
}
function eventChosen(ch) { return !!(ch.server && ch.event) || !!ch.stored; }
function eventFieldHtml(f, i, value) {
  var id = 'xe-f' + i, v = value == null ? '' : String(value), control;
  var opt = function (val, label) { return '<option value="' + esc(val) + '"' + (val === v ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  if (f.type === 'select') control = '<select id="' + id + '">' + opt('', 'Alle') + (f.options || []).map(function (o) { return opt(String(o), String(o)); }).join('') + '</select>';
  else if (f.type === 'bool') control = '<select id="' + id + '">' + opt('', 'Alle') + opt('true', 'Ja') + opt('false', 'Nein') + '</select>';
  else control = '<input type="' + (f.type === 'number' ? 'number" step="any' : 'text') + '" id="' + id + '" value="' + esc(v) + '" placeholder="Alle" autocomplete="off">';
  return '<div class="field"><label for="' + id + '">' + esc(f.title || f.name) + (f.required ? ' <span class="text-err">*</span>' : '') + '</label>' + control + '</div>';
}
// eventBlock: the stored trigger as text while none is chosen, the two lists, the filters of the
// chosen event. Without a connector that has events: the stored one, or how to set one up.
function eventBlock(ch, agent) {
  var cs = eventConnectors(), s = ch.stored, html = '';
  if (s && !ch.server) {
    html = '<div class="callout">' + icon('bell') + '<span>Startet bei: ' + esc(eventLabel(s.server, s.event)) +
      (eventGone(s) ? ' · <span class="text-err">' + EVENT_GONE + '</span>' : '') + '</span></div>';
  }
  if (!cs.length) {
    return html || '<div class="callout">' + icon('chat') + '<span>Im Chat einrichten: „Starte ' + esc(agent) + ', wenn eine E-Mail von einem Kunden eintrifft.“</span></div>';
  }
  var opt = function (val, label, cur) { return '<option value="' + esc(val) + '"' + (val === cur ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  var none = ch.server ? '' : opt('', '–', '');
  var ev = eventFind(ch.server, ch.event);
  return html +
    '<div class="field"><label for="xe-conn">Konnektor</label><select id="xe-conn">' + none + cs.map(function (c) { return opt(c.id, c.name, ch.server); }).join('') + '</select></div>' +
    '<div class="field"><label for="xe-event">Ereignis</label><select id="xe-event"' + (ch.server ? '' : ' disabled') + '>' + none +
      fEvents(ch.server).map(function (e) { return opt(e.name, e.title || e.name, ch.event); }).join('') + '</select></div>' +
    (ev ? (ev.fields || []).map(function (f, i) { return eventFieldHtml(f, i, ch.args[f.name]); }).join('') : '');
}
// eventValue: what a field holds as the connector expects it; undefined for an empty one.
function eventValue(f, text) {
  text = String(text == null ? '' : text).trim();
  if (!text) return undefined;
  if (f.type === 'bool') return text === 'true';
  if (f.type === 'number' || (f.type === 'select' && f.numeric)) { var n = Number(text.replace(',', '.')); return isFinite(n) ? n : undefined; }
  return text;
}
// eventRead: {event: {server, event, args}} as it is stored – only the filters filled in – or
// {error}. Nothing chosen: the stored trigger stays as it is.
function eventRead(ch, get) {
  if (!ch.server || !ch.event) return ch.stored ? { event: ch.stored } : { error: 'Bitte ein Ereignis wählen.' };
  var ev = eventFind(ch.server, ch.event), args = {}, missing = '';
  ((ev || {}).fields || []).forEach(function (f, i) {
    var v = eventValue(f, get('xe-f' + i));
    if (v !== undefined) args[f.name] = v;
    else if (f.required && !missing) missing = f.title || f.name;
  });
  if (missing) return { error: '„' + missing + '“ fehlt.' };
  var out = { server: ch.server, event: ch.event };
  if (Object.keys(args).length) out.args = args;
  return { event: out };
}
// bindEventBlock draws the block of an execution's sheet and keeps it in step with the choice.
function bindEventBlock(ch, agent, changed) {
  var draw = function () {
    $('x-event').innerHTML = eventBlock(ch, agent);
    if ($('xe-conn')) $('xe-conn').onchange = function () {
      ch.touched = true;
      ch.server = $('xe-conn').value;
      ch.event = ch.server ? fEvents(ch.server)[0].name : '';
      ch.args = {};
      draw();
    };
    if ($('xe-event')) $('xe-event').onchange = function () { ch.touched = true; ch.event = $('xe-event').value; ch.args = {}; draw(); };
    changed();
  };
  // The lists came (or changed) while the sheet is open: a choice nobody touched follows them.
  state.faeh.eventSheet = function () {
    if (ch.touched) {
      if (!eventFind(ch.server, ch.event)) { ch.server = ch.event = ''; ch.args = {}; }
      else ch.args = (eventRead(ch, function (id) { return $(id) ? $(id).value : ''; }).event || {}).args || ch.args;
    } else eventChoiceInit(ch);
    draw();
  };
  draw();
}

// ---- »Skills« and »Konnektoren« above a chat --------------------------------------------------

var FC = {
  skills: { id: 'chat-skills', head: 'Skills in diesem Chat', none: 'Keine Skills.' },
  connectors: { id: 'chat-connectors', head: 'Konnektoren in diesem Chat', none: 'Keine Konnektoren.' }
};
// a connector that is not connected says why
var FC_STATE = { login: 'Anmeldung nötig', err: 'Nicht erreichbar', wait: 'wird verbunden' };

function chatCapOn(k) { return ((k.data || {}).items || []).filter(function (x) { return x.on; }).length; }

// loadChatCaps: what this chat uses; the bar is drawn again when it comes.
function loadChatCaps(kind, c) {
  var store = state.fchat[kind], k = store[c.id];
  if (k && k.busy) return;
  store[c.id] = { busy: true, data: k && k.data };
  fCall(kind, 'chat', { session: c.id }).then(function (res) { store[c.id] = { data: res }; }, function () { store[c.id] = { error: 'Das hat nicht geklappt.' }; })
    .then(function () { if (state.fchat[kind] === store && isView('chat', c.id) && !$('popup')) drawChatBar(c.id); });
}

// The two buttons look pressed only while their window is open.
function capBarSync() {
  var p = $('popup');
  ['skills', 'connectors'].forEach(function (kind) {
    var b = $(FC[kind].id);
    if (b) b.classList.toggle('on', !!p && p.dataset.pop === kind);
  });
}

// capBarButtons: »Skills« and »Konnektoren« with the number this chat uses. A kind with nothing
// to choose from has no button.
function capBarButtons(bar, c) {
  ['skills', 'connectors'].forEach(function (kind) {
    var k = state.fchat[kind][c.id];
    if (!k) { loadChatCaps(kind, c); k = state.fchat[kind][c.id]; }
    if (!k || !k.data || !(k.data.items || []).length) return;
    var b = document.createElement('button');
    b.type = 'button';
    b.className = 'chat-dir chat-wissen';
    b.id = FC[kind].id;
    // a name for screen readers only: a tooltip would sit over the window's own heading
    b.setAttribute('aria-label', FC[kind].head);
    b.innerHTML = icon(F[kind].icon) + '<span>' + F[kind].title + '</span><span class="w-n" id="' + b.id + '-n">' + chatCapOn(k) + '</span>';
    b.onmousedown = function (ev) { ev.stopPropagation(); };
    b.onclick = function () {
      var p = $('popup');
      if (p && p.dataset.pop === kind) { closePopup(); capBarSync(); return; }
      capPopover(b, kind, c);
    };
    bar.append(b);
  });
}

function capPopover(anchor, kind, c) {
  closePopup();
  var q = '', store = state.fchat[kind];
  var m = document.createElement('div');
  m.className = 'w-pop';
  m.id = 'popup';
  m.dataset.pop = kind;
  document.body.appendChild(m);
  capBarSync();
  if ($('chat-wissen')) $('chat-wissen').classList.remove('on');
  var place = function () {
    var r = anchor.getBoundingClientRect(), w = m.offsetWidth;
    m.style.left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) + 'px';
    m.style.top = (r.bottom + 6) + 'px';
    // The list takes the room down to the window's edge; what still does not fit fades out at
    // the bottom, so it is clear that there is more.
    var list = m.querySelector('#fpop-list');
    if (!list) return;
    var rest = m.offsetHeight - list.offsetHeight;
    list.style.maxHeight = Math.max(160, window.innerHeight - r.bottom - 6 - rest - 12) + 'px';
    var more = function () { list.classList.toggle('more', list.scrollTop + list.clientHeight < list.scrollHeight - 2); };
    list.onscroll = more;
    more();
  };
  // Clicks are queued and sent one at a time; each answer is taken in order, with what is still
  // queued shown on top of it – so the last click wins and nothing jumps back.
  var queue = [], flight = null, good = (store[c.id] || {}).data || null;
  var shown = function () {
    var d = JSON.parse(JSON.stringify(good || { items: [] }));
    (flight ? [flight] : []).concat(queue).forEach(function (b) {
      (d.items || []).forEach(function (x) {
        if (b.reset) x.on = !!x.preset;
        else if (b.name === x.name) x.on = b.on;
      });
      if (b.reset || b.name) d.changed = (d.items || []).some(function (x) { return !!x.on !== !!x.preset; });
    });
    return d;
  };
  var count = function () { var n = $(anchor.id + '-n'); if (n) n.textContent = chatCapOn(store[c.id] || {}); };
  var show = function () {
    var k = store[c.id] || {};
    store[c.id] = { data: good ? shown() : null, error: good ? '' : k.error };
    if ($('popup') === m) draw(); else count();
  };
  var pump = function () {
    if (flight || !queue.length) return;
    flight = queue.shift();
    var body = { session: c.id };
    if (flight.reset) body.reset = true;
    if (flight.name) { body.name = flight.name; body.on = flight.on; }
    fCall(kind, 'chat', body).then(function (res) { good = res; if (res.warning) toast(res.warning); }, function (e) {
      if (!flight.fetch) toast(e.message);
      if (!good) store[c.id] = { error: 'Das hat nicht geklappt.' };
    }).then(function () { flight = null; show(); pump(); });
  };
  var set = function (body) { queue.push(body); show(); pump(); };
  var row = function (x) {
    // What it is for, in one line; a connector that is not connected says why instead.
    var line = kind === 'connectors' && FC_STATE[x.state] ? FC_STATE[x.state] : esc(x.description || '');
    var sub = line ? '<span>' + line + '</span>' : '';
    var inner = '<span class="w-pop-ic">' + icon(F[kind].icon) + '</span><span class="w-pop-t"><b>' + esc(x.title || x.name) + '</b>' + sub + '</span>';
    return '<button class="w-pop-item' + (x.on ? ' on' : '') + '" data-fset="' + esc(x.name) + '" role="switch" aria-checked="' + (x.on ? 'true' : 'false') + '">' +
      inner + '<span class="w-tog"></span></button>';
  };
  var draw = function () {
    var k = store[c.id] || {}, data = k.data || {};
    var all = (data.items || []).slice().sort(function (a, b) { return (a.title || a.name).localeCompare(b.title || b.name, 'de'); });
    count();
    var match = function (x) { return !q || (x.title || x.name).toLowerCase().indexOf(q) >= 0; };
    var yes = all.filter(function (x) { return x.on && match(x); }), no = all.filter(function (x) { return !x.on && match(x); });
    var input = m.querySelector('#fpop-q'), focus = input && document.activeElement === input;
    m.innerHTML = '<div class="w-pop-head">' + FC[kind].head + '</div>' +
      '<div class="w-pop-search"><input type="search" id="fpop-q" placeholder="Suchen" value="' + esc(q) + '" autocomplete="off"></div>' +
      '<div class="w-pop-list" id="fpop-list">' + (yes.length ? '<div class="popup-head">Dabei</div>' + yes.map(row).join('') : '') +
        (no.length ? '<div class="popup-head">Nicht dabei</div>' + no.map(row).join('') : '') +
        (!all.length ? '<div class="empty">' + (k.error ? esc(k.error) : FC[kind].none) + '</div>' : !yes.length && !no.length ? '<div class="empty">Keine Treffer.</div>' : '') + '</div>' +
      '<div class="w-pop-foot"><button class="btn btn-sm" id="fpop-reset"' + (data.changed ? '' : ' disabled') + '>Zurücksetzen</button></div>';
    m.querySelectorAll('[data-fset]').forEach(function (b) {
      b.onclick = function () {
        var x = all.filter(function (y) { return y.name === b.dataset.fset; })[0];
        if (x) set({ name: x.name, on: !x.on });
      };
    });
    $('fpop-reset').onclick = function () { set({ reset: true }); };
    var inp = $('fpop-q');
    inp.oninput = function () { q = inp.value.trim().toLowerCase(); draw(); };
    if (focus) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
    place();
  };
  draw();
  // A click into the chat (another document) closes it as well.
  var blur = function () { if ($('popup') === m) { closePopup(); capBarSync(); } window.removeEventListener('blur', blur); };
  window.addEventListener('blur', blur);
  // the newest state
  set({ fetch: true });
}

document.addEventListener('mousedown', function () { setTimeout(capBarSync, 0); });
document.addEventListener('click', function () { setTimeout(capBarSync, 0); });
