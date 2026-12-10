// »Fähigkeiten und Rechte« of an agent (agent_caps.go): the same bar and the same window as above a
// chat – Skills, Konnektoren, Wissen with their number – but what is »Dabei« here is final: the
// agent uses exactly that. Saved as three full lists (capabilities).

var AC = {
  skills: { title: 'Skills', icon: 'star', head: 'Skills für diesen Agenten', none: 'Keine Skills.' },
  connectors: { title: 'Konnektoren', icon: 'plug', head: 'Konnektoren für diesen Agenten', none: 'Keine Konnektoren.' },
  knowledge: { title: 'Wissen', icon: 'book', head: 'Wissen für diesen Agenten', none: 'Keine Sammlungen.' }
};
var AC_KINDS = ['skills', 'connectors', 'knowledge'];

// What this device has, per kind: [{name, title, off}] – null while it is still loading.
function acDevice(kind) {
  if (kind === 'knowledge') {
    if (!state.wissen) return null;
    return (state.wissen.wikis || []).map(function (w) { return { name: w.name, title: w.name, description: w.description || '', always: w.search === 'always' }; });
  }
  var list = fList(kind);
  if (!list) return null;
  return list.map(function (x) { return { name: x.id, title: x.name || x.id, description: x.description || '', off: x.mode === 'off', always: x.mode === 'always', state: x.state }; });
}
function acLoaded() { return AC_KINDS.every(function (k) { return acDevice(k) !== null; }); }
function acLoad(done) {
  var wait = [];
  if (!fList('skills')) wait.push(loadFaeh('skills'));
  if (!fList('connectors')) wait.push(loadFaeh('connectors'));
  if (!state.wissen) wait.push(loadWissen());
  if (wait.length) Promise.all(wait).then(done, done);
}

// acPreset: the lists of an agent that has none yet – a new one starts with what is »Immer dabei«
// on this device; one from before keeps what it used so far (its knowledge, the connector of its
// event, all skills if its rules allowed all of them).
function acPreset(d) {
  var pick = function (kind, f) { return (acDevice(kind) || []).filter(f).map(function (x) { return x.name; }); };
  var allSkills = (d.permissions || []).some(function (p) { return p.action === 'skill' && (p.resource || '*') === '*' && p.effect === 'allow'; });
  var c = {
    skills: pick('skills', function (x) { return !x.off && (allSkills || x.always); }),
    connectors: pick('connectors', function (x) { return !x.off && x.always; }),
    knowledge: []
  };
  var ev = d.run && d.run.event && d.run.event.server;
  if (ev && c.connectors.indexOf(ev) < 0) c.connectors.push(ev);
  var k = d.knowledge;
  if (k && k.only !== false) c.knowledge = (k.collections || []).slice();
  else {
    c.knowledge = pick('knowledge', function (x) { return x.always; });
    ((k && k.collections) || []).forEach(function (n) { if (c.knowledge.indexOf(n) < 0) c.knowledge.push(n); });
  }
  return c;
}
// acEnsure: the editor's definition has its three lists (once the device's lists are there).
function acEnsure(d) {
  if (d.capabilities || !acLoaded()) return !!d.capabilities;
  d.capabilities = acPreset(d);
  // The old field is replaced by the list; a saved agent keeps working the same way.
  delete d.knowledge;
  d.permissions = (d.permissions || []).filter(function (p) { return !(p.action === 'skill' && (p.resource || '*') === '*' && p.effect === 'allow'); });
  return true;
}

// acItems: every entry to choose from – this device's, and chosen ones it does not have.
function acItems(kind, d) {
  var chosen = ((d.capabilities || {})[kind] || []);
  var items = (acDevice(kind) || []).map(function (x) {
    return { name: x.name, title: x.title, description: x.description, on: chosen.indexOf(x.name) >= 0, note: x.off ? 'auf diesem Gerät aus' : (kind === 'connectors' && FC_STATE[x.state]) || '' };
  });
  chosen.forEach(function (n) {
    if (!items.some(function (x) { return x.name === n; })) items.push({ name: n, title: n, on: true, note: 'auf diesem Gerät nicht vorhanden' });
  });
  return items.sort(function (a, b) { return a.title.localeCompare(b.title, 'de'); });
}

function acBar(d) {
  if (!acEnsure(d)) return '<div class="loading small"><div class="spinner"></div></div>';
  var c = d.capabilities;
  var bar = '<div class="chat-bar ac-bar">' + AC_KINDS.map(function (kind) {
    return '<button type="button" class="chat-dir chat-wissen" id="ac-' + kind + '" data-ac="' + kind + '" title="' + AC[kind].head + '">' +
      icon(AC[kind].icon) + '<span>' + AC[kind].title + '</span><span class="w-n">' + c[kind].length + '</span></button>';
  }).join('') + '</div>';
  var marks = AC_KINDS.map(function (kind) {
    return acItems(kind, d).filter(function (x) { return x.on; }).map(function (x) {
      return '<span class="pill ' + (x.note ? 'pill-warn' : 'pill-muted') + '" title="' + esc(x.note || AC[kind].title) + '">' + esc(x.title) + '</span>';
    }).join(' ');
  }).filter(Boolean).join(' ');
  return bar + (marks ? '<div class="ac-marks">' + marks + '</div>' : '') +
    '<div class="hint">Der Agent nutzt genau, was dabei ist.</div>';
}

function acCard(d, abilities) {
  return '<div class="card"><h2>Fähigkeiten und Rechte</h2><div id="ac-host">' + acBar(d) + '</div>' +
    '<div class="section-title" style="margin-top:14px">Was der Agent darf</div><div class="ed-perms">' + abilities + '</div></div>';
}

function acRedraw(ed) {
  if (state.edit !== ed || !$('ac-host')) return;
  $('ac-host').innerHTML = acBar(ed.def);
  acBind(ed);
}
function acBind(ed) {
  if (!acLoaded()) { acLoad(function () { acRedraw(ed); }); return; }
  document.querySelectorAll('[data-ac]').forEach(function (b) {
    b.onmousedown = function (ev) { ev.stopPropagation(); };
    b.onclick = function () {
      var p = $('popup');
      if (p && p.dataset.pop === 'ac-' + b.dataset.ac) { closePopup(); return; }
      acPopover(b, b.dataset.ac, ed);
    };
  });
}

// acPopover: the window of the chat's bar (search, »Dabei«, »Nicht dabei«, a switch per entry),
// working on the editor's lists instead of a chat.
function acPopover(anchor, kind, ed) {
  closePopup();
  var q = '', d = ed.def;
  var m = document.createElement('div');
  m.className = 'w-pop';
  m.id = 'popup';
  m.dataset.pop = 'ac-' + kind;
  document.body.appendChild(m);
  var place = function () {
    var r = anchor.getBoundingClientRect(), w = m.offsetWidth;
    m.style.left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) + 'px';
    m.style.top = (r.bottom + 6) + 'px';
  };
  var row = function (x) {
    var sub = x.note || x.description ? '<span>' + esc(x.note || x.description) + '</span>' : '';
    return '<button class="w-pop-item' + (x.on ? ' on' : '') + '" data-acset="' + esc(x.name) + '" role="switch" aria-checked="' + (x.on ? 'true' : 'false') + '">' +
      '<span class="w-pop-ic">' + icon(AC[kind].icon) + '</span><span class="w-pop-t"><b>' + esc(x.title) + '</b>' + sub + '</span><span class="w-tog"></span></button>';
  };
  var draw = function () {
    var all = acItems(kind, d);
    var match = function (x) { return !q || x.title.toLowerCase().indexOf(q) >= 0; };
    var yes = all.filter(function (x) { return x.on && match(x); }), no = all.filter(function (x) { return !x.on && match(x); });
    var input = m.querySelector('#acpop-q'), focus = input && document.activeElement === input;
    m.innerHTML = '<div class="w-pop-head">' + AC[kind].head + '</div>' +
      '<div class="w-pop-search"><input type="search" id="acpop-q" placeholder="Suchen" value="' + esc(q) + '" autocomplete="off"></div>' +
      '<div class="w-pop-list">' + (yes.length ? '<div class="popup-head">Dabei</div>' + yes.map(row).join('') : '') +
        (no.length ? '<div class="popup-head">Nicht dabei</div>' + no.map(row).join('') : '') +
        (!all.length ? '<div class="empty">' + AC[kind].none + '</div>' : !yes.length && !no.length ? '<div class="empty">Keine Treffer.</div>' : '') + '</div>';
    m.querySelectorAll('[data-acset]').forEach(function (b) {
      b.onclick = function () {
        var list = d.capabilities[kind], name = b.dataset.acset, at = list.indexOf(name);
        if (at >= 0) list.splice(at, 1); else list.push(name);
        ed.dirty = true;
        draw();
        var host = $('ac-host');
        if (host) { host.innerHTML = acBar(d); acBind(ed); var b2 = $('ac-' + kind); if (b2) b2.classList.add('on'); }
      };
    });
    var inp = $('acpop-q');
    inp.oninput = function () { q = inp.value.trim().toLowerCase(); draw(); };
    if (focus) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
    place();
  };
  draw();
}
