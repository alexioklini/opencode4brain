// »Unter-Agenten« above the chat (operator 22.12.2026): which helpers of this chat run and ran, how
// long, how they ended; one that runs can be stopped, the finished ones removed. The button shows
// the state like »PII« and »Sicherheit«: its symbol pulses while one runs, red after an error.
// Shown only when the chat has had one. Server side: setup/unteragenten.go.

var subState = { lists: {}, timer: null, chat: '' };

function subBarButton(bar, chatID) {
  var b = piiEl('button', 'chat-dir chat-wissen chat-unter');
  b.type = 'button';
  b.id = 'chat-unter';
  b.setAttribute('aria-label', 'Unter-Agenten dieses Chats');
  b.title = 'Unter-Agenten dieses Chats';
  b.hidden = true;
  b.addEventListener('click', function () { subOpen(chatID); });
  bar.append(b);
  subState.chat = chatID;
  subPaint(chatID);
  subLoad(chatID);
}

function subLoad(chatID) {
  return api('POST', 'chat/subagents', { id: chatID }).then(function (res) {
    subState.lists[chatID] = (res && res.agents) || [];
    subPaint(chatID);
    subTick(chatID);
    if (piiState.open && piiState.open.kind === 'unteragenten' && piiState.open.chat === chatID) piiState.open.render();
    return subState.lists[chatID];
  }).catch(function () { return subState.lists[chatID] || []; });
}

// subTick: while one runs, the list is asked again every 3 s (only for the chat shown).
function subTick(chatID) {
  clearTimeout(subState.timer);
  var list = subState.lists[chatID] || [];
  var open = piiState.open && piiState.open.kind === 'unteragenten';
  if (!list.some(function (s) { return s.running; }) && !open) return;
  subState.timer = setTimeout(function () {
    if (subState.chat === chatID && $('chat-unter')) subLoad(chatID);
  }, 3000);
}

function subCounts(list) {
  var c = { running: 0, failed: 0, all: list.length };
  list.forEach(function (s) { if (s.running) c.running++; else if (s.state === 'failed') c.failed++; });
  return c;
}

function subPaint(chatID) {
  var b = $('chat-unter');
  if (!b) return;
  var list = subState.lists[chatID] || [];
  var c = subCounts(list);
  b.hidden = !list.length;
  var extra = c.running ? ' · ' + c.running + ' aktiv' : c.failed ? ' · ' + c.failed + ' Fehler' : '';
  b.innerHTML = icon('spark') + '<span>Unter-Agenten' + extra + '</span>';
  b.classList.toggle('working', c.running > 0);
  b.classList.toggle('sec-locked', !c.running && c.failed > 0);
  b.classList.toggle('sec-ok', !c.running && !c.failed && c.all > 0);
}

function subDuration(sec) {
  sec = Math.max(0, Math.round(sec || 0));
  if (sec < 60) return sec + ' s';
  var m = Math.floor(sec / 60), s = sec % 60;
  if (m < 60) return m + ' Min.' + (s ? ' ' + s + ' s' : '');
  return Math.floor(m / 60) + ' Std. ' + (m % 60) + ' Min.';
}

var SUB_STATE = { running: ['läuft', 'pill-warn'], done: ['fertig', 'pill-ok'], failed: ['Fehler', 'pill-err'], stopped: ['beendet', ''] };

function subOpen(chatID) {
  if (piiState.open) return;
  var busy = false;
  var view = piiDialog('unteragenten', 'Unter-Agenten', function (v) {
    var list = subState.lists[chatID] || [];
    if (!list.length) { v.body.append(piiEl('div', 'muted', 'Dieser Chat hat keine Unter-Agenten.')); return; }
    var box = piiEl('div', 'sub-list');
    list.forEach(function (s) {
      var row = piiEl('div', 'sub-row');
      var head = piiEl('div', 'sub-head');
      head.append(piiEl('b', '', s.name));
      var st = SUB_STATE[s.state] || SUB_STATE.done;
      head.append(piiEl('span', 'pill ' + st[1], st[0]));
      head.append(piiEl('span', 'muted', (s.running ? 'seit ' : '') + subDuration(s.seconds)));
      if (s.running) {
        var stop = piiButton(head, 'Beenden', 'btn-ghost sub-stop', function () {
          if (busy) return;
          busy = true; stop.disabled = true;
          api('POST', 'chat/subagents/stop', { id: chatID, sub: s.id }).then(function (res) {
            subState.lists[chatID] = (res && res.agents) || [];
            subPaint(chatID); v.render();
          }).catch(function (e) { toast(e.message); }).then(function () { busy = false; });
        });
      }
      row.append(head);
      if (s.task) row.append(piiEl('div', 'sub-task', s.task));
      box.append(row);
    });
    v.body.append(box);
    var finished = list.filter(function (s) { return !s.running; }).length;
    if (finished) {
      v.foot.append(piiEl('div', 'muted sub-note', 'Ihre Ergebnisse bleiben im Chat.'));
      var tidy = piiButton(v.foot, 'Beendete entfernen (' + finished + ')', 'btn-ghost', function () {
        if (busy) return;
        busy = true; tidy.disabled = true;
        api('POST', 'chat/subagents/tidy', { id: chatID }).then(function (res) {
          subState.lists[chatID] = (res && res.agents) || [];
          subPaint(chatID); v.render();
        }).catch(function (e) { toast(e.message); }).then(function () { busy = false; });
      });
    }
  });
  if (!view) return;
  view.chat = chatID;
  view.onClose = function () { subTick(chatID); };
  subLoad(chatID);
}
