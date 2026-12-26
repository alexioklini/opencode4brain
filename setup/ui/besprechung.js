/* »Besprechung mitschreiben« (besprechung.go, docs/plan-hex.md): the entry under »Neuer Chat«.
   A click asks whether everybody in the meeting knows, then records the microphone and the
   computer's sound; while it records the entry shows the time and »Stoppen« on every page, and
   its page the transcript as it grows. After »Stoppen« the transcript goes into a chat. */
'use strict';

function loadMeeting(lines) {
  return api('GET', 'besprechung' + (lines ? '?lines=1' : '')).then(function (res) {
    var was = state.meeting && state.meeting.state;
    state.meeting = res;
    meetingTick();
    if (was !== res.state || !lines) drawSide();
    if (state.view.kind === 'besprechung') drawMeetingPage();
    return res;
  }).catch(function () { meetingTick(); /* the entry stays as it was; asked again later */ });
}

// The event of the service: started, stopped, or the chat it went to.
function meetingEvent(data) {
  if (data && data.chat) { toast('Die Mitschrift ist im Chat.'); go({ kind: 'chat', id: data.chat }); loadChats(); }
  else if (data && data.error) toast(data.error);
  loadMeeting(state.view.kind === 'besprechung');
}

// While it records: the time in the entry each second, the transcript on its page every 5 s.
function meetingTick() {
  // also while Hex or its model is still being prepared: the entry turns ready on its own
  var m = state.meeting, on = m && (m.state === 'recording' || m.state === 'saving' || (m.available && !m.ready));
  if (on && !meetingTick.timer) {
    meetingTick.timer = setInterval(function () {
      var el = $('meeting-time');
      if (el && state.meeting && state.meeting.state === 'recording') el.textContent = meetingClock(state.meeting);
      if (++meetingTick.n % 5 === 0) loadMeeting(state.view.kind === 'besprechung');
    }, 1000);
    meetingTick.n = 0;
  } else if (!on && meetingTick.timer) {
    clearInterval(meetingTick.timer);
    meetingTick.timer = null;
  }
  // Hex not there yet (an update brings it after the window started): ask again every 30 s – the entry appears on its own
  if (!(m && m.available) && !meetingTick.later) {
    meetingTick.later = setTimeout(function () {
      meetingTick.later = null;
      // the side is drawn again only once Hex is there
      api('GET', 'besprechung').then(function (res) { if (res && res.available) loadMeeting(false); else meetingTick(); }, meetingTick);
    }, 30000);
  }
}

function meetingClock(m) {
  var s = Math.max(0, Math.floor((Date.now() - m.started) / 1000)), h = Math.floor(s / 3600), min = Math.floor(s / 60) % 60;
  return (h ? h + ':' + (min < 10 ? '0' : '') : '') + min + ':' + ('0' + s % 60).slice(-2);
}

function meetingSide() {
  var m = state.meeting;
  if (!m || !m.available) return '';
  var on = isView('besprechung') ? ' on' : '', sub, title = 'Besprechung mitschreiben', lead = tile('mic', 'slate'), extra = '';
  if (m.state === 'recording') {
    title = 'Aufnahme läuft';
    lead = '<span class="tile t-slate rec">' + icon('mic') + '</span>';
    sub = '<span id="meeting-time">' + meetingClock(m) + '</span>'; // beside »Stoppen« the title has no room for it
    extra = '<button class="btn btn-sm" id="meeting-stop">Stoppen</button>';
  } else if (m.state === 'saving') {
    sub = 'Mitschrift wird erstellt …';
    extra = '<span class="spinner small"></span>';
  } else if (!m.ready) {
    sub = m.preparing ? 'wird vorbereitet … ' + m.preparing + ' %' : 'wird vorbereitet …';
  } else {
    sub = 'Mikrofon und Ton des Computers';
  }
  return '<div class="item menu-item' + on + '" id="meeting-item" role="button" tabindex="0">' + lead +
    '<span class="item-main"><span class="item-title">' + title + '</span><span class="item-sub">' + sub + '</span></span>' + extra + '</div>';
}

// meetingOpen: what a click on »Besprechung mitschreiben« does (the left list and the start page's
// card): ask before recording, else show the running recording or the transcript being made. Why the
// last one has no transcript is shown first, once, to whoever was elsewhere then (Beta 311).
function meetingOpen() {
  var m = state.meeting;
  if (m.state === 'idle' && m.error && !meetingOpen.seen) go({ kind: 'besprechung' });
  else if (m.state === 'idle' && m.ready) meetingAsk();
  else if (m.state === 'idle') loadMeeting(false).then(function (now) {
    if (now && now.state === 'idle' && now.ready) meetingAsk();
    else toast('Die Spracherkennung wird noch vorbereitet – bitte etwas später noch einmal.');
  });
  else go({ kind: 'besprechung' });
}

function bindMeetingSide(root) {
  var item = root.querySelector('#meeting-item');
  if (!item) return;
  item.onclick = function (ev) { if (!ev.target.closest('#meeting-stop')) meetingOpen(); };
  item.onkeydown = function (ev) { if (ev.key === 'Enter') item.onclick(ev); };
  var stop = root.querySelector('#meeting-stop');
  if (stop) stop.onclick = function (ev) { ev.stopPropagation(); meetingStop(stop); };
}

// Before every recording: everybody in the meeting must know.
function meetingAsk() {
  var m = state.meeting;
  sheet('<div class="sheet-head"><div class="sheet-title">' + icon('mic') + ' Besprechung mitschreiben</div></div>' +
    '<div class="sheet-body"><p><b>Sind alle Teilnehmenden informiert, dass die Besprechung mitgeschrieben wird?</b></p>' +
    '<p class="muted">Aufgenommen werden Ihr Mikrofon und der Ton des Computers, also auch die anderen in Teams, Zoom oder am Telefon. ' +
    'Die Mitschrift entsteht auf diesem Gerät; danach öffnet sich ein Chat, der sie zusammenfasst.</p>' +
    (m.firstTime ? '<div class="callout">' + icon('alert') + '<div>Beim ersten Mal fragt macOS, ob das Mikrofon und der Ton des Computers aufgenommen werden dürfen. Bitte beides erlauben.</div></div>' : '') +
    '<div class="callout err hidden" id="meeting-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="meeting-cancel">Abbrechen</button>' +
    '<button class="btn btn-primary" id="meeting-go">Ja, alle sind informiert – starten</button></div></div>');
  $('meeting-cancel').onclick = closeSheet;
  $('meeting-go').onclick = function () {
    var b = $('meeting-go');
    b.disabled = true;
    api('POST', 'besprechung/start', { dir: state.dir || '' }).then(function (res) {
      state.meeting = res;
      closeSheet();
      meetingTick();
      go({ kind: 'besprechung' });
    }).catch(function (e) {
      b.disabled = false;
      var err = $('meeting-err');
      err.textContent = e.message;
      err.classList.remove('hidden');
    });
  };
}

function meetingStop(button) {
  if (button) button.disabled = true;
  api('POST', 'besprechung/stop', {}).then(function (res) {
    state.meeting = res;
    drawSide();
    if (state.view.kind === 'besprechung') drawMeetingPage();
  }).catch(function (e) { if (button) button.disabled = false; toast(e.message); });
}

// ---- the page ---------------------------------------------------------------------------------

function meetingPage() {
  return '<div class="meeting-page" id="meeting-page"></div>';
}

function drawMeetingPage() {
  var el = $('meeting-page');
  if (!el || afterPress(el, drawMeetingPage)) return; // »Stoppen« stays while it is being clicked
  var m = state.meeting || {}, html;
  meetingOpen.seen = m.state === 'idle' && !!m.error; // on this page it is read
  if (m.state === 'recording') {
    html = pageHead('<span class="rec-dot"></span> Aufnahme läuft', esc(m.title || ''), '<button class="btn btn-primary" id="meeting-page-stop">Stoppen</button>');
  } else if (m.state === 'saving') {
    html = pageHead('Mitschrift wird erstellt …', esc(m.title || ''), '<span class="spinner small"></span>');
  } else {
    // why the last recording has no transcript stays here until the next one; the toast is gone in seconds
    html = pageHead('Besprechung mitschreiben', '') + (m.error ? '<div class="callout" id="meeting-last">' + esc(m.error) + '</div>' : '') + '<p class="muted">Es läuft keine Aufnahme.' +
      (m.ready ? ' <a class="link" id="meeting-page-start">Jetzt starten</a>' : '') + '</p>';
  }
  var lines = m.lines || [];
  if (m.state) {
    html += lines.length ? '<div class="meeting-lines">' + lines.map(function (l) {
      return '<div class="meeting-line ' + (l.who === 'Ich' ? 'me' : 'them') + '"><div class="meeting-who">' + esc(l.who) +
        ' <span class="muted">' + Math.floor(l.at / 60) + ':' + ('0' + l.at % 60).slice(-2) + '</span></div><div>' + esc(l.text) + '</div></div>';
    }).join('') + '</div>'
      : (m.state === 'recording' ? '<p class="muted">Die Mitschrift erscheint hier nach den ersten Sätzen.</p>' : '');
  }
  var main = $('main'), stick = main.scrollHeight - main.scrollTop - main.clientHeight < 40;
  el.innerHTML = html;
  if (stick) main.scrollTop = main.scrollHeight;
  if ($('meeting-page-stop')) $('meeting-page-stop').onclick = function () { meetingStop($('meeting-page-stop')); };
  if ($('meeting-page-start')) $('meeting-page-start').onclick = meetingAsk;
}

function bindMeetingPage() {
  drawMeetingPage();
  loadMeeting(true);
}
