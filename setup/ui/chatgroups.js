/* Brain-Agent chat: steps of an answer folded into one line (chatview.js), as Claude does it:
   »Im Web gesucht (4×), 1 Webseite gelesen ›«. Here only the logic, without the page: which runs of
   thinking and steps become a group, their line in words, what is open at first.

   A run: thinking and steps (tools) one after the other, across the messages of one answer. A text
   with words, a question to the user (question tool), a step waiting for a permission or an answer,
   a note (an own message, a sub-agent's report, a failure) end it; they are never folded. A run of a
   single step stays a plain line.

   »Denken im Chat« (mode): »hide« (Zugeklappt) – a group already while the model works, closed;
   »show« (Aufgeklappt) – a group already while it works, open; »current« (Nur aktuelles aufgeklappt)
   – the steps show as plain lines while they go on, once the run is finished (an answer follows, or
   the turn ended) it folds into a closed group. The user's own opening or closing (chatview.js)
   wins over this. */
(function (root) {
  'use strict';

  // classify: 'step' (folds), 'stop' (ends a run, stays visible), 'none' (not drawn)
  function classify(p, asks) {
    if (!p) return 'none';
    if (p.type === 'text') return (p.text && String(p.text).trim()) || p._live ? 'stop' : 'none';
    if (p.type === 'reasoning') return (p.text && String(p.text).trim()) || p._live ? 'step' : 'none';
    if (p.type === 'tool') {
      if (p.name === 'question') return 'stop';
      if (asks && p.id && asks[p.id]) return 'stop';
      return 'step';
    }
    return 'none';
  }
  function status(p) { return (p && p.state && p.state.status) || ''; }
  function running(p) {
    if (p.type === 'reasoning') return !!p._live;
    var st = status(p);
    return st === 'streaming' || st === 'running' || st === 'pending';
  }
  function failed(p) { var st = status(p); return p.type === 'tool' && (st === 'error' || st === 'failed'); }

  // kinds of steps and their words: [one, many] (many with the number) or [words, null] for »(4×)«
  var KINDS = {
    read: ['1 Datei gelesen', '# Dateien gelesen'],
    write: ['1 Datei geschrieben', '# Dateien geschrieben'],
    edit: ['1 Datei geändert', '# Dateien geändert'],
    shell: ['1 Befehl ausgeführt', '# Befehle ausgeführt'],
    find: ['Dateien durchsucht', null],
    fetch: ['1 Webseite gelesen', '# Webseiten gelesen'],
    search: ['Im Web gesucht', null],
    task: ['1 Unter-Agent beauftragt', '# Unter-Agenten beauftragt'],
    skill: ['1 Fähigkeit genutzt', '# Fähigkeiten genutzt'],
    todo: ['Aufgabenliste aktualisiert', null],
    execute: ['Schritte ausgeführt', null],
    other: ['1 Werkzeug genutzt', '# Werkzeuge genutzt']
  };
  // A command that runs a program or script of an installed skill (opencode's configuration folder,
  // Brain Setup's folder): the skill's name for the person, not the path (Brain Agent 20.12.:
  // »Befehl ausgeführt /Users/…/mail-kalender/bin/brain-mail …«). '' = none.
  var SKILL_NAMES = { 'mail-kalender': 'Mail & Kalender', 'office-files': 'Office', 'office-create': 'Office', 'excel': 'Excel',
    'uebersetzen': 'Übersetzen', 'uebersetzungen': 'Übersetzen', 'llm-wiki': 'Wissen', 'wiki': 'Wissen',
    'brain-ansichten': 'Ansichten', 'ansichten': 'Ansichten', 'infografik': 'Infografik', 'make-it-click': 'Erklären',
    'brain-agenten': 'Agenten', 'tambas': 'TAMBAS', 'python-env': 'Office', 'tiefenrecherche': 'Tiefenrecherche', 'gremium': 'Gremium' };
  function ownSkill(command) {
    var words = String(command || '').trim().replace(/\\/g, '/').split(/\s+/);
    var first = words[0] || '';
    if (/(^|\/)(python\d*(\.\d+)*w?|py|node)(\.exe)?$/i.test(first)) {
      // the interpreter of the skills (python-env) or another: the script decides
      var script = words.slice(1).filter(function (w) { return !/^-/.test(w); })[0] || '';
      if (/\/\.config\/opencode\/|\/opencode\/(skills|python-env)\//i.test(script)) first = script;
    }
    first = first.replace(/^['"]|['"]$/g, '');
    if (/\/\.brain-setup\/brain-setup(-app|-cli)?(\.exe)?$/i.test(first)) return 'Wissen';   // the wiki skill's »wissen sync«
    var m = first.match(/(?:\/\.config\/opencode|\/appdata\/roaming\/opencode|\/\.brain-setup(?:\/plugins)?)\/(?:skills\/)?([^\/]+)\//i);
    if (!m) return '';
    var name = m[1].toLowerCase().replace(/-\d[\w.]*$/, '');
    return SKILL_NAMES[name] || name.replace(/^opencode4brain$/, 'Brain Agent').replace(/-/g, ' ');
  }
  // a skill's id as the person reads it (»brain-ansichten« → »Ansichten«)
  function skillName(id) {
    var name = String(id || '').toLowerCase();
    return SKILL_NAMES[name] || String(id || '');
  }
  function kindOf(p) {
    var inp = (p.state && p.state.input) || {};
    if ((p.name === 'shell' || p.name === 'bash') && ownSkill(inp.command)) return 'skill';
    switch (String(p.name || '')) {
      case 'read': return 'read';
      case 'write': return 'write';
      case 'edit': case 'patch': case 'apply_patch': case 'multiedit': return 'edit';
      case 'shell': case 'bash': return 'shell';
      case 'glob': case 'grep': case 'list': case 'ls': return 'find';
      case 'webfetch': case 'fetch': return 'fetch';
      case 'websearch': case 'search': return 'search';
      case 'task': case 'subagent': case 'agent': return 'task';
      case 'skill': return 'skill';
      case 'todowrite': case 'todo': case 'todoread': return 'todo';
      case 'codemode': case 'execute': return 'execute';
    }
    return 'other';
  }
  function words(kind, n) {
    var k = KINDS[kind];
    if (!k[1]) return n > 1 ? k[0] + ' (' + n + '×)' : k[0];
    return n === 1 ? k[0] : k[1].replace('#', String(n));
  }

  // label: the group's line – counts per kind in the order they first came; more than three kinds
  // become »N Schritte ausgeführt«, thinking alone »Nachgedacht«
  function label(parts) {
    var order = [], count = {}, tools = 0, thought = false, bad = 0, live = false;
    parts.forEach(function (p) {
      if (running(p)) live = true;
      if (p.type === 'reasoning') { thought = true; return; }
      tools++;
      if (failed(p)) bad++;
      var k = kindOf(p);
      if (!count[k]) { count[k] = 0; order.push(k); }
      count[k]++;
    });
    var text;
    if (!tools) text = 'Nachgedacht';
    else if (order.length > 3) text = (thought ? 'Nachgedacht und ' : '') + tools + ' Schritte ausgeführt';
    else text = order.map(function (k) { return words(k, count[k]); }).join(', ');
    return { text: text, failed: bad, bad: bad ? (bad + ' fehlgeschlagen') : '', live: live };
  }

  // plan: the groups of a chat. msgs: the messages drawn, in order; opts: {mode, busy (the turn still
  // goes on), asks (call ids with an open permission or question)}. A group: {key (the first step's
  // »message:index«, stays while the run grows), steps [{id, i}], text, bad, failed, live, open}.
  function plan(msgs, opts) {
    opts = opts || {};
    var mode = opts.mode || 'current', runs = [], run = null;
    function end(closed) { if (run) { run.closed = closed; runs.push(run); run = null; } }
    (msgs || []).forEach(function (m) {
      if (!m) return;
      if (m.type !== 'assistant') { end(true); return; }
      (m.content || []).forEach(function (p, i) {
        var c = classify(p, opts.asks);
        if (c === 'none') return;
        if (c === 'stop') { end(true); return; }
        if (!run) run = { key: m.id + ':' + i, steps: [], parts: [] };
        run.steps.push({ id: m.id, i: i });
        run.parts.push(p);
      });
      if (m.error) end(true);
    });
    end(!opts.busy);
    var out = [];
    runs.forEach(function (r) {
      if (r.steps.length < 2) return;
      var l = label(r.parts), finished = r.closed && !l.live;
      if (mode === 'current' && !finished) return;
      out.push({ key: r.key, steps: r.steps, text: l.text, bad: l.bad, failed: l.failed, live: l.live,
        finished: finished, open: mode === 'show' });
    });
    return out;
  }

  var api = { plan: plan, label: label, classify: classify, kindOf: kindOf, ownSkill: ownSkill, skillName: skillName };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.brainGroups = api;
})(typeof window !== 'undefined' ? window : this);
