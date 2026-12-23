/* Brain-Agent: projects (setup/projekte.go) – a named preset of all a chat can be set to: folder and
   further folders, model and thinking, skills, connectors, knowledge, »DSGVO«, »Belege«.

   - in the list on the left: every project with its chats below it, above the chats without one;
   - above a chat: the button that shows its project, moves it into another one, takes the
     project's settings over or saves the chat's settings as a project;
   - the project's page. What it sets counts for new chats; chats that exist stay as they are. */
'use strict';

var PRO_CHATS = 8; // chats shown per project before »Weitere …«
var PRO_THINK = { none: 'aus', minimal: 'kaum', low: 'wenig', medium: 'mittel', high: 'viel', xhigh: 'sehr viel', max: 'maximal' };
var PRO_KINDS = [['skills', 'skills', 'Skills', 'Keine Skills.'], ['connectors', 'konnektoren', 'Konnektoren', 'Keine Konnektoren.'], ['wissen', 'wissen', 'Wissen', 'Keine Sammlungen.']];

function proById(id) { return id ? (state.projects || []).filter(function (p) { return p.id === id; })[0] : undefined; }
function proOpen(id) { return store('open.pro.' + id) !== '0'; }

// ---- the list on the left ------------------------------------------------------------------------

// chats: those that match the search and do not stand at the top (»Braucht dich«).
function proSide(chats, searching) {
  var html = '<div class="group chats-head">Projekte<span class="group-links"><button class="group-link" data-pro-new title="Neues Projekt">' + icon('plus') + 'Neu</button></span></div>';
  if (state.projectsError) return html + '<div class="side-callout">' + icon('alert') + '<div>' + esc(state.projectsError) + '</div></div>';
  // the default project first: new chats begin there
  var order = (state.projects || []).slice().sort(function (a, b) { return (b.id === state.defProject) - (a.id === state.defProject); });
  order.forEach(function (p) {
    var whole = (state.chats || []).filter(function (c) { return c.project === p.id; });
    var named = searching && matches(p.name + ' ' + (p.beschreibung || ''));
    var mine = (named ? whole : chats).filter(function (c) { return c.project === p.id; });
    if (searching && !named && !mine.length) return;
    var open = searching || proOpen(p.id), std = p.id === state.defProject;
    var unread = !open && mine.some(function (c) { return c.unread; }), busy = !open && mine.some(function (c) { return c.state === 'busy'; });
    html += '<div class="item pro-item' + (isView('projekt', p.id) ? ' on' : '') + (unread ? ' unread' : '') + '" data-pro="' + esc(p.id) + '" role="button" tabindex="0" aria-expanded="' + open + '"' +
      (p.beschreibung ? ' title="' + esc(p.beschreibung) + '"' : '') + '>' +
      '<span class="chev' + (open && whole.length ? ' open' : '') + '">' + (whole.length ? icon('chevron') : '') + '</span>' +
      '<span class="item-main"><span class="item-title">' + esc(p.name) + '</span></span>' +
      (std ? '<span class="pill pill-muted">Standard</span>' : '') + (busy || unread ? '<span class="pro-mark"><span class="mark ' + (busy ? 'm-busy' : 'm-unread') + '"></span></span>' : '') +
      '<span class="count">' + whole.length + '</span>' +
      '<button class="more-btn" data-pro-chat="' + esc(p.id) + '" title="Neuer Chat in diesem Projekt" aria-label="Neuer Chat in ' + esc(p.name) + '">' + icon('plus') + '</button>' +
      '<button class="more-btn" data-pro-menu="' + esc(p.id) + '" title="Mehr" aria-label="Mehr zu ' + esc(p.name) + '">' + icon('more') + '</button></div>';
    // an empty project is one line: with a »Noch keine Chats.« below it the first chat slid out of
    // sight in a window of usual size (mac-test, Beta 284)
    if (!open || !whole.length) return;
    var all = searching || (state.proMore || {})[p.id], list = all ? mine : mine.slice(0, PRO_CHATS);
    html += '<div class="sub-list pro-chats">' + (list.length ? list.map(chatItem).join('') : '<div class="empty">Keine weiteren Chats.</div>') +
      (mine.length > list.length ? '<button class="more-link" data-pro-more="' + esc(p.id) + '">Weitere ' + (mine.length - list.length) + ' Chats anzeigen</button>' : '') + '</div>';
  });
  return html;
}

function bindProSide(list) {
  var on = function (sel, act) {
    list.querySelectorAll('[' + sel + ']').forEach(function (b) {
      b.onclick = function (ev) { ev.stopPropagation(); act(b, b.getAttribute(sel)); };
    });
  };
  on('data-pro', function (b, id) { store('open.pro.' + id, proOpen(id) ? '0' : '1'); drawSide(); });
  list.querySelectorAll('[data-pro]').forEach(function (b) {
    b.onkeydown = function (ev) { if (ev.target === b && (ev.key === 'Enter' || ev.key === ' ')) { ev.preventDefault(); b.click(); } };
  });
  on('data-pro-new', function () { proEdit({}); });
  on('data-pro-chat', function (b, id) { newChat(id); });
  on('data-pro-menu', function (b, id) { proMenu(b, id); });
  on('data-pro-more', function (b, id) { state.proMore = state.proMore || {}; state.proMore[id] = true; drawSide(); });
}

function proMenu(anchor, id) {
  var p = proById(id);
  if (!p) return;
  var std = id === state.defProject;
  var items = [{ head: p.name },
    { label: 'Neuer Chat', icon: 'plus', act: function () { newChat(id); } },
    { label: 'Bearbeiten …', icon: 'pencil', act: function () { proEdit(p); } },
    { label: std ? 'Nicht mehr Standard' : 'Als Standard für neue Chats', icon: 'star', act: function () { proStandard(std ? '' : id); } }];
  if (p.ordner) items.push({ label: 'Ordner öffnen', icon: 'folder-open', act: function () { api('POST', 'projekte/ordner', { id: id }).catch(function (e) { toast(e.message); }); } });
  popup(anchor, items.concat([{ sep: true },
    { label: 'Archivieren (mit allen Chats)', icon: 'archive', act: function () { proArchive(p); } },
    { label: 'Löschen …', icon: 'trash', danger: true, act: function () { proDelete(p); } }]));
}

function proStandard(id) {
  return api('POST', 'projekte/standard', { id: id }).then(function () {
    state.defProject = id;
    drawSide(); redrawHome(); loadChats();
    toast(id ? 'Neue Chats beginnen jetzt in „' + (proById(id) || {}).name + '“.' : 'Neue Chats beginnen wieder ohne Projekt.');
  }).catch(function (e) { toast(e.message); });
}

// Archiving hides the project with its chats (page »Archiv«); it comes back with the same chats.
function proArchive(p) {
  var c = isView('chat') && (state.chats || []).filter(function (x) { return x.id === state.view.id; })[0];
  if (isView('projekt', p.id) || (c && c.project === p.id)) go({ kind: 'home' });
  api('POST', 'projekte/archivieren', { id: p.id, on: true }).then(function (res) {
    toast('Projekt „' + p.name + '“ archiviert' + (res.chats ? ', mit ' + proCount(res.chats) : '') + '. Es liegt unter »Archiv«.' +
      (res.fehler ? ' ' + proCount(res.fehler) + (res.fehler === 1 ? ' ließ' : ' ließen') + ' sich nicht archivieren.' : ''), res.fehler ? 9000 : 0);
    loadChats();
  }).catch(function (e) { toast(e.message); });
}
function proRestore(p) {
  api('POST', 'projekte/archivieren', { id: p.id, on: false }).then(function (res) {
    toast('Projekt „' + p.name + '“ wiederhergestellt' + (res.chats ? ', mit ' + proCount(res.chats) : '') + '.' +
      (res.fehler ? ' ' + proCount(res.fehler) + (res.fehler === 1 ? ' blieb' : ' blieben') + ' im Archiv.' : ''), res.fehler ? 9000 : 0);
    loadChats(); loadArchive();
  }).catch(function (e) { toast(e.message); });
}
function proCount(n) { return n === 1 ? '1 Chat' : n + ' Chats'; }

// »Löschen …«: the project alone, or with every chat of it (the archived ones too).
function proDelete(p, after) {
  api('POST', 'projekte/chats', { id: p.id }).then(function (res) {
    var n = res.chats + res.archiviert, more = res.archiviert ? ', davon ' + res.archiviert + ' im Archiv' : '';
    sheet('<div class="sheet-head"><div class="sheet-title">Projekt löschen</div></div>' +
      '<div class="sheet-body"><p>„' + esc(p.name) + '“ löschen?</p>' + (n ?
        '<div class="modes"><label class="mode"><input type="radio" name="pro-del" value="" checked><span><b>Nur das Projekt</b><span class="muted">' + proCount(n) + more + ' – ' + (n === 1 ? 'bleibt' : 'bleiben') + ' ohne Projekt erhalten</span></span></label>' +
        '<label class="mode"><input type="radio" name="pro-del" value="1"><span><b>Projekt und alle Chats</b><span class="muted">' + proCount(n) + more + ' – danach noch 30 Tage im Papierkorb</span></span></label></div>' +
        '<div class="hidden" id="pro-del-more"><label class="check-line"><input type="checkbox" id="pro-del-work" checked><span>Arbeitsdateien der Chats mitlöschen</span></label>' +
        '<label class="check-line"><input type="checkbox" id="pro-del-results"><span>Ergebnisse der Chats mitlöschen (z. B. erstellte Dokumente)</span></label></div>' : '') +
      (p.ordner ? '<p class="muted">Der Arbeitsordner des Projekts bleibt, solange etwas darin liegt.</p>' : '') + '</div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="pro-del-no">Abbrechen</button><button class="btn btn-danger" id="pro-del-ok">Löschen</button></div></div>');
    var all = function () { return !!(document.querySelector('[name=pro-del]:checked') || {}).value; };
    document.querySelectorAll('[name=pro-del]').forEach(function (r) {
      r.onchange = function () {
        $('pro-del-more').classList.toggle('hidden', !all());
        $('pro-del-ok').textContent = all() ? 'Projekt und ' + proCount(n) + ' löschen' : 'Löschen';
      };
    });
    $('pro-del-no').onclick = closeSheet;
    $('pro-del-ok').onclick = function () {
      var body = { id: p.id }, with_ = all();
      if (with_) body.loeschen = { papierkorb: true, arbeitsdateien: $('pro-del-work').checked, ergebnisse: $('pro-del-results').checked };
      $('pro-del-ok').disabled = true;
      api('POST', 'projekte/loeschen', body).then(function (out) {
        closeSheet();
        var why = (out.probleme || []).slice(0, 3).join(' ');
        if (out.fehler) toast(proCount(out.chats) + ' gelöscht, ' + out.fehler + ' nicht – das Projekt bleibt. ' + why, 12000);
        else toast('Projekt „' + p.name + '“ gelöscht' + (with_ ? ', mit ' + proCount(out.chats) + '. Die Chats liegen im Papierkorb.' : '.') + (why ? ' ' + why : ''), why ? 9000 : 0);
        var c = isView('chat') && (state.chats || []).filter(function (x) { return x.id === state.view.id; })[0];
        if (isView('projekt') || (with_ && c && c.project === p.id)) go({ kind: 'home' });
        loadChats();
        if (after) after();
      }).catch(function (e) { $('pro-del-ok').disabled = false; toast(e.message, 9000); });
    };
  }).catch(function (e) { toast(e.message); });
}

// The archived projects at the head of the page »Archiv« (archivePage in app.js).
function proArchiveRows() {
  var list = (state.archivedProjects || []).filter(function (p) { return listMatches(state.archivedQ || '', [p.name, p.beschreibung || '']); });
  if (!list.length) return '';
  return '<h2 class="pro-arch-head">Projekte</h2><div class="card list-card">' + list.map(function (p) {
    return '<div class="list-row">' + icon('project') + '<span class="list-main"><b>' + esc(p.name) + '</b><span class="muted">' + (p.chats ? proCount(p.chats) : 'ohne Chats') + '</span></span>' +
      '<button class="btn" data-pro-back="' + esc(p.id) + '">Wiederherstellen</button><button class="btn btn-danger" data-pro-gone="' + esc(p.id) + '">Löschen …</button></div>';
  }).join('') + '</div><h2 class="pro-arch-head">Chats</h2>';
}
function bindProArchive(main) {
  var of = function (id) { return (state.archivedProjects || []).filter(function (p) { return p.id === id; })[0]; };
  main.querySelectorAll('[data-pro-back]').forEach(function (b) { b.onclick = function () { b.disabled = true; proRestore(of(b.dataset.proBack)); }; });
  main.querySelectorAll('[data-pro-gone]').forEach(function (b) { b.onclick = function () { proDelete(of(b.dataset.proGone), loadArchive); }; });
}

// ---- the button above a chat ---------------------------------------------------------------------

function proBarButton(bar, c) {
  var p = proById(c.project), b = document.createElement('button');
  b.type = 'button';
  b.className = 'chat-dir chat-projekt';
  b.id = 'chat-projekt';
  b.title = p ? 'Projekt: ' + p.name : 'Dieser Chat gehört zu keinem Projekt';
  b.innerHTML = icon('project') + '<span>' + (p ? esc(p.name) : 'Kein Projekt') + '</span>' + icon('chevron');
  b.onclick = function () { popup(b, proChatItems(c, true)); };
  bar.append(b);
}

// proChatItems: the projects to move the chat to; full: what else the bar's button offers.
function proChatItems(c, full) {
  var cur = proById(c.project);
  var items = [{ head: 'Projekt dieses Chats' }].concat((state.projects || []).map(function (p) {
    return { label: p.name, icon: 'project', check: p === cur, act: function () { if (p !== cur) proMove(c, p.id); } };
  }), [{ label: 'Kein Projekt', icon: 'chat', check: !cur, act: function () { if (cur) proMove(c, ''); } }]);
  if (!full) return items;
  items.push({ sep: true });
  if (cur) {
    items.push({ label: 'Einstellungen des Projekts übernehmen', icon: 'refresh', act: function () { proTake(c, cur.id); } });
    items.push({ label: 'Projekt bearbeiten …', icon: 'pencil', act: function () { proEdit(cur); } });
  }
  items.push({ label: 'Als neues Projekt speichern …', icon: 'plus', act: function () { proFromChat(c); } });
  return items;
}

// Moving only files the chat elsewhere; one nobody wrote in yet is as good as new and takes the
// project's settings at once.
function proMove(c, id) {
  proEmpty(c).then(function (empty) {
    if (id && empty) proTake(c, id); else proFile(c, id);
  });
}
// proEmpty: »Neuer Chat« opened it and nobody wrote in it yet – the window alone does not know when
// the first message went out (win-test and mac-test, Beta 285), so the service is asked.
function proEmpty(c) {
  if (c.id !== state.fresh) return Promise.resolve(false);
  return api('POST', 'chat/leer', { id: c.id }).then(function (res) {
    if (!res.leer && state.fresh === c.id) state.fresh = '';
    return !!res.leer;
  }, function () { return false; });
}
function proFile(c, id) {
  api('POST', 'chat/projekt', { id: c.id, project: id }).then(function () {
    c.project = id;
    if (id) store('open.pro.' + id, '1');
    toast(id ? 'Verschoben nach „' + (proById(id) || {}).name + '“. Die Einstellungen des Chats bleiben.' : 'Der Chat gehört zu keinem Projekt mehr.');
    drawSide();
    if (isView('chat', c.id)) drawChatBar(c.id);
    loadChats();
  }).catch(function (e) { toast(e.message); });
}

function proTake(c, id, files) {
  api('POST', 'chat/projekt', { id: c.id, project: id, apply: true, files: files || '' }).then(function (res) {
    if (res.ask) { chatMoveAsk(c, '', res.ask, function (d, how) { proTake(c, id, how); }); return; }
    if ($('mv-take')) closeSheet();
    c.project = id;
    c.directory = res.directory || c.directory;
    store('open.pro.' + id, '1');
    // everything the bar knows about the chat is asked anew
    [state.fchat.skills, state.fchat.connectors, state.wchat, piiState.modes, piiState.unchosenChats].forEach(function (k) { delete k[c.id]; });
    if (state.frame.ready) $('chat-frame').contentWindow.postMessage({ brain: 'settings', session: c.id }, state.frame.base);
    drawSide();
    if (isView('chat', c.id)) drawChatBar(c.id);
    loadChats();
    var hints = res.hinweise || [];
    toast('Der Chat hat jetzt die Einstellungen von „' + (proById(id) || {}).name + '“.' + (hints.length ? ' ' + hints.join(' ') : ''), hints.length ? 9000 : 0);
  }).catch(function (e) { if ($('mv-take')) $('mv-take').disabled = $('mv-leave').disabled = false; toast(e.message); });
}

function proFromChat(c) {
  // an empty chat goes when its page is left: the project then starts a new one
  Promise.all([api('POST', 'projekte/aus-chat', { id: c.id }), proEmpty(c)]).then(function (got) {
    var res = got[0];
    proEdit(res.projekt, got[1] ? { start: true } : { chat: c.id }, res.hinweise);
  }).catch(function (e) { toast(e.message); });
}

// ---- the page --------------------------------------------------------------------------------------

function proEdit(p, from, hints) {
  state.pro = { def: proDraft(p), from: from || {}, hints: hints || [], std: !!(p && p.id && p.id === state.defProject), options: null };
  go({ kind: 'projekt', id: (p && p.id) || '' });
}

// proDraft: a copy to change; a new project gets a folder of its own, shared by its chats.
function proDraft(p) {
  var d = JSON.parse(JSON.stringify(p || {}));
  if (!d.id && !d.ordner) d.projektordner = d.jeChat = true; // each chat in a folder of its own (operator, 23.12.2026)
  d.eigen = proOwnDir(d.ordner) ? d.ordner : ''; // its own folder as it is, to come back to
  return d;
}
function proOwnDir(dir) {
  return /^[\\/]Projekte[\\/][^\\/]+$/.test(baseRest(dir));
}
// what is typed as the folder's name, as projekte.go projectFolderName makes it (shown only)
function proOwnPath(d) {
  var base = shortPath((state.bases || [])[0] || 'Brain Agent'), sep = base.indexOf('\\') >= 0 ? '\\' : '/';
  return base + sep + 'Projekte' + sep + (String(d.name || '').replace(/[<>:"\/\\|?*]+/g, ' ').replace(/\s+/g, ' ').replace(/^[. ]+|[. ]+$/g, '') || '…');
}

function proLoadOptions(ed) {
  ed.loading = true;
  api('POST', 'projekte/optionen', { dir: ed.def.ordner || '' }).then(function (res) { ed.options = res; }, function (e) { ed.optionsError = e.message; })
    .then(function () { ed.loading = false; if (state.pro === ed && isView('projekt')) proDraw(); });
}

// The page is drawn anew after a click: what is typed is in the draft, the scroll stays.
function proDraw() {
  var top = $('main').scrollTop, at = document.activeElement && document.activeElement.id;
  $('main').innerHTML = proPage();
  bindPro();
  $('main').scrollTop = top;
  if (at && $(at) && $('main').contains($(at))) $(at).focus();
}

function proPage() {
  var id = state.view.id || '', ed = state.pro;
  if (!ed || (ed.def.id || '') !== id) {
    if (id && !state.projects) return '<div class="loading"><div class="spinner"></div></div>';
    if (id && !proById(id)) return pageHead('Projekt', '', '') + '<div class="card"><div class="empty">Dieses Projekt gibt es nicht mehr.</div></div>';
    ed = state.pro = { def: proDraft(proById(id)), from: {}, hints: [], std: !!id && id === state.defProject, options: null };
  }
  var d = ed.def, o = ed.options, opt = function (v, label, cur) { return '<option value="' + esc(v) + '"' + (v === (cur || '') ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  var wait = '<div class="empty">' + (ed.optionsError ? esc(ed.optionsError) : '<span class="spinner small"></span> Lade …') + '</div>';
  var html = pageHead(d.id ? esc(d.name || 'Projekt') : 'Neues Projekt', 'Gilt für neue Chats in diesem Projekt. Jeder Chat lässt sich danach einzeln anders einstellen.',
    (d.id ? '<button class="btn btn-danger" id="pro-del">Löschen …</button>' : '') + '<button class="btn" id="pro-cancel">Abbrechen</button><button class="btn btn-primary" id="pro-save">Speichern</button>');
  html += '<div class="callout err hidden" id="pro-err"></div>';
  if (ed.hints.length) html += '<div class="callout warn">' + ed.hints.map(esc).join('<br>') + '</div>';
  html += '<div class="card"><h2>Allgemein</h2>' +
    '<div class="field"><label for="pro-name">Name</label><input type="text" id="pro-name" maxlength="80" value="' + esc(d.name || '') + '" placeholder="z. B. Kreditprüfung"></div>' +
    '<div class="field"><label for="pro-desc">Beschreibung (optional)</label><input type="text" id="pro-desc" maxlength="500" value="' + esc(d.beschreibung || '') + '"></div>' +
    '<label class="check-line"><input type="checkbox" id="pro-std"' + (ed.std ? ' checked' : '') + '><span>Standard: »Neuer Chat« beginnt in diesem Projekt</span></label></div>';
  var place = d.projektordner || proOwnDir(d.ordner) ? 'projekt' : d.ordner ? 'wahl' : 'chat';
  html += '<div class="card"><h2>Ordner</h2>' +
    '<div class="field"><label for="pro-dir">Arbeitsordner</label><div class="pro-row"><select id="pro-dir">' + opt('projekt', 'Ordner des Projekts', place) + (place === 'chat' ? opt('chat', 'Eigener Ordner je Chat', place) : '') +
      (place === 'wahl' ? opt('wahl', 'Gewählter Ordner', place) : '') + opt('neu', 'Anderer Ordner …', place) + '</select>' +
      (place === 'chat' ? '' : '<span class="pro-path" id="pro-dir-path">' + icon('folder') + '<span>' + esc(d.projektordner ? proOwnPath(d) : shortPath(d.ordner)) + '</span></span>') + '</div>' +
      (place === 'chat' ? '' : '<label class="check-line"><input type="checkbox" id="pro-each"' + (d.jeChat ? ' checked' : '') + '><span>Eigener Unterordner für jeden Chat<br><span class="hint">Aus: Alle Chats des Projekts arbeiten im selben Ordner und sehen dieselben Dateien.</span></span></label>') + '</div>' +
    '<div class="field"><label>Weitere Ordner</label>' + (d.weitere || []).map(function (f, i) {
      var how = f.off ? 'off' : f.write ? 'write' : 'read';
      return '<div class="pro-row"><span class="pro-path" title="' + esc(f.path) + '">' + icon('folder') + esc(shortPath(f.path)) + '</span>' +
        '<select data-pro-how="' + i + '" aria-label="Zugriff auf ' + esc(shortPath(f.path)) + '">' + opt('write', 'Lesen und schreiben', how) + opt('read', 'Nur lesen', how) + opt('off', 'Nicht verwenden', how) + '</select>' +
        '<select data-pro-flat="' + i + '" aria-label="Unterordner von ' + esc(shortPath(f.path)) + '">' + opt('', 'Mit Unterordnern', f.flat ? '1' : '') + opt('1', 'Ohne Unterordner', f.flat ? '1' : '') + '</select>' +
        '<button class="btn btn-sm btn-ghost" data-pro-drop="' + i + '" title="Entfernen" aria-label="' + esc(shortPath(f.path)) + ' entfernen">' + icon('x') + '</button></div>';
    }).join('') + '<button class="btn btn-sm" id="pro-add">' + icon('folder-plus') + 'Ordner freigeben …</button></div></div>';
  var m = d.modell || null, key = m ? m.providerID + ':' + m.id : '', models = (o && o.modelle) || [];
  var hit = models.filter(function (x) { return x.providerID + ':' + x.id === key; })[0];
  var levels = Object.keys(PRO_THINK).filter(function (v) { return hit && (hit.variants || []).indexOf(v) >= 0; });
  html += '<div class="card"><h2>Modell</h2>' + (!o ? wait : '<div class="ed-grid"><label>Modell<select id="pro-model">' + opt('', 'Standard', key) +
      models.map(function (x) { return opt(x.providerID + ':' + x.id, x.name || x.id, key); }).join('') + (m && !hit ? opt(key, m.name || m.id, key) : '') + '</select></label>' +
    '<label>Denken<select id="pro-think"' + (levels.length ? '' : ' disabled') + '>' + opt('', 'Standard', m && m.variant) + levels.map(function (v) { return opt(v, PRO_THINK[v], m && m.variant); }).join('') + '</select></label></div>') + '</div>';
  PRO_KINDS.forEach(function (k) {
    var own = d[k[1]] || {}, items = ((o && o[k[0]]) || []).slice().sort(function (a, b) { return (a.title || a.name).localeCompare(b.title || b.name, 'de'); });
    var on = items.filter(function (x) { return x.name in own ? own[x.name] : x.preset; }).length, open = (ed.open || {})[k[0]];
    html += '<div class="card"><h2>' + k[2] + (o ? '<span class="pro-n">' + on + ' von ' + items.length + '</span>' : '') +
      (items.length ? '<button class="btn btn-sm w-h2-btn" data-pro-open="' + k[0] + '" aria-expanded="' + !!open + '">' + (open ? 'Zuklappen' : 'Auswählen') + '</button>' : '') + '</h2>' +
      (!o ? wait : !items.length ? '<div class="empty">' + ((o.fehlt || []).indexOf(k[2]) >= 0 ? k[2] + ': gerade nicht lesbar. Die gespeicherte Auswahl bleibt.' : k[3]) + '</div>'
        : !open ? '' : '<div class="pro-list">' + items.map(function (x) {
          var yes = x.name in own ? own[x.name] : x.preset;
          return '<button type="button" class="w-pop-item' + (yes ? ' on' : '') + '" data-pro-kind="' + k[1] + '" data-pro-set="' + esc(x.name) + '" data-pro-preset="' + (x.preset ? '1' : '') + '" role="switch" aria-checked="' + !!yes + '">' +
            '<span class="w-pop-t"><b>' + esc(x.title || x.name) + '</b>' + (x.description ? '<span>' + esc(x.description) + '</span>' : '') + '</span><span class="w-tog"></span></button>';
        }).join('') + '</div>') + '</div>';
  });
  var bel = d.belege === true ? 'an' : d.belege === false ? 'aus' : '';
  html += '<div class="card"><h2>Schutz und Prüfung</h2>' + (!o ? wait : '<div class="ed-grid">' +
    (o.dsgvo ? '<label>DSGVO<select id="pro-pii">' + opt('', 'Wie allgemein (' + (o.dsgvoAuto ? 'automatisch' : 'ich entscheide') + ')', d.dsgvo) + opt('ask', 'Ich entscheide', d.dsgvo) + opt('auto', 'Automatisch schützen', d.dsgvo) + '</select></label>' : '') +
    '<label>Belege prüfen<select id="pro-bel">' + opt('', 'Wie allgemein (' + ({ immer: 'immer', recherche: 'bei Recherchen', aus: 'aus' }[o.belege] || '') + ')', bel) + opt('an', 'An', bel) + opt('aus', 'Aus', bel) + '</select></label></div>') + '</div>';
  return html;
}

function bindPro() {
  var ed = state.pro;
  if (!ed || !$('pro-save')) return;
  if (!ed.options && !ed.loading && !ed.optionsError) proLoadOptions(ed);
  var d = ed.def, main = $('main');
  var each = function (sel, act) { main.querySelectorAll('[' + sel + ']').forEach(function (b) { act(b, b.getAttribute(sel)); }); };
  var pick = function (then) { choose('folder').then(function (x) { if (x) { then(x); proDraw(); } }).catch(function (e) { toast(e.message); }); };
  $('pro-name').oninput = function () {
    d.name = $('pro-name').value;
    if (d.projektordner && $('pro-dir-path')) $('pro-dir-path').lastChild.textContent = proOwnPath(d);
  };
  $('pro-desc').oninput = function () { d.beschreibung = $('pro-desc').value; };
  $('pro-std').onchange = function () { ed.std = $('pro-std').checked; };
  $('pro-dir').onchange = function () {
    var v = $('pro-dir').value;
    if (v === 'neu') {
      proDraw(); // cancelled, the choice stays as it was
      pick(function (x) { if (x === state.home) { toast('Den ganzen persönlichen Ordner bitte nicht – wähle einen Ordner darin.'); return; } d.projektordner = false; d.ordner = x; });
      return;
    }
    d.projektordner = v === 'projekt' && !d.eigen;
    d.ordner = v === 'projekt' ? d.eigen : '';
    proDraw();
  };
  if ($('pro-each')) $('pro-each').onchange = function () { d.jeChat = $('pro-each').checked; };
  $('pro-add').onclick = function () {
    pick(function (x) {
      d.weitere = d.weitere || [];
      if (!d.weitere.some(function (f) { return f.path.toLowerCase() === x.toLowerCase(); })) d.weitere.push({ path: x, write: true, flat: false });
    });
  };
  each('data-pro-how', function (s, i) { s.onchange = function () { var f = d.weitere[+i]; f.off = s.value === 'off'; if (!f.off) f.write = s.value === 'write'; }; });
  each('data-pro-flat', function (s, i) { s.onchange = function () { d.weitere[+i].flat = !!s.value; }; });
  each('data-pro-drop', function (b, i) { b.onclick = function () { d.weitere.splice(+i, 1); proDraw(); }; });
  if ($('pro-model')) $('pro-model').onchange = function () {
    var v = $('pro-model').value, x = ed.options.modelle.filter(function (y) { return y.providerID + ':' + y.id === v; })[0];
    if (!v) delete d.modell;
    else if (x) d.modell = { id: x.id, providerID: x.providerID, name: x.name };
    proDraw();
  };
  if ($('pro-think')) $('pro-think').onchange = function () { if (d.modell) d.modell.variant = $('pro-think').value; };
  each('data-pro-open', function (b, k) { b.onclick = function () { ed.open = ed.open || {}; ed.open[k] = !ed.open[k]; proDraw(); }; });
  each('data-pro-set', function (b, name) {
    b.onclick = function () {
      var kind = b.getAttribute('data-pro-kind'), preset = !!b.getAttribute('data-pro-preset'), own = d[kind] = d[kind] || {};
      var next = !(name in own ? own[name] : preset);
      // what the general setting says anyway is not kept: it goes on following it
      if (next === preset) delete own[name]; else own[name] = next;
      var top = main.querySelector('.pro-list') ? b.parentNode.scrollTop : 0;
      proDraw();
      each('data-pro-set', function (x, n) { if (n === name && x.getAttribute('data-pro-kind') === kind) { x.parentNode.scrollTop = top; x.focus({ preventScroll: true }); } });
    };
  });
  if ($('pro-pii')) $('pro-pii').onchange = function () { d.dsgvo = $('pro-pii').value; };
  if ($('pro-bel')) $('pro-bel').onchange = function () { var v = $('pro-bel').value; if (v) d.belege = v === 'an'; else delete d.belege; };
  var back = function () { state.pro = null; go(ed.from.chat ? { kind: 'chat', id: ed.from.chat } : { kind: 'home' }); };
  $('pro-cancel').onclick = back;
  if ($('pro-del')) $('pro-del').onclick = function () { proDelete(d); };
  $('pro-save').onclick = function () { proSave(ed, back); };
  if (!d.id && !d.name && !(document.activeElement && main.contains(document.activeElement))) $('pro-name').focus();
}

function proSave(ed, back) {
  var b = $('pro-save'), id = '';
  b.disabled = true;
  api('POST', 'projekte/speichern', { projekt: ed.def }).then(function (res) {
    id = res.projekt.id;
    Object.assign(ed.def, { id: id, name: res.projekt.name, ordner: res.projekt.ordner || '' }, { projektordner: false }); // a later step that fails must not make a second project on the next try
    var std = ed.std === (id === state.defProject) ? null : api('POST', 'projekte/standard', { id: ed.std ? id : '' });
    return Promise.resolve(std).then(function () { if (ed.from.chat) return api('POST', 'chat/projekt', { id: ed.from.chat, project: id }); });
  }).then(function () {
    store('open.pro.' + id, '1');
    toast('Projekt „' + ed.def.name + '“ gespeichert.');
    loadChats();
    if (ed.from.start) { state.pro = null; newChat(id); } else back();
  }).catch(function (e) {
    b.disabled = false;
    if (state.pro !== ed || !$('pro-err')) { toast(e.message); return; }
    $('pro-err').textContent = e.message;
    $('pro-err').classList.remove('hidden');
    $('main').scrollTop = 0;
  });
}
