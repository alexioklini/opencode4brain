/* Brain-Agent: »Feedback« above a chat – the same as /feedback in terminal (src/tui.js) and desktop
   (src/gui.js openFeedback): rating, comment, masked or plain text, then the chat goes to the router's
   page »Feedback«; »Meine Feedbacks« shows what was sent with its status and the answers.
   Built from the plugin's core (pii-core.js); the app reads the chat and calls the router with the
   plugin's keys (feedback.go). A change belongs in all three places. */
'use strict';

// fbProgress(sent, total) while a chat is on its way: a long chat is several MB, the dialog shows how
// far it is (operator, 2026-12-18). XMLHttpRequest, because fetch tells nothing about the upload.
var fbProgress = null;
var fbRouter = BrainPII.createRouterClient(function (method, path, body) {
  var data = JSON.stringify({ fb: { method: method, path: path, body: body === undefined ? '' : JSON.stringify(body) } });
  return new Promise(function (resolve, reject) {
    var x = new XMLHttpRequest();
    x.open('POST', '/api/feedback');
    x.setRequestHeader('X-Token', TOKEN);
    x.setRequestHeader('Content-Type', 'application/json');
    if (fbProgress) {
      var report = fbProgress;
      x.upload.onprogress = function (e) { if (e.lengthComputable) report(e.loaded, e.total); };
      x.upload.onload = function () { report(-1, 0); };
    }
    x.onload = function () {
      var out = {};
      try { out = JSON.parse(x.responseText || '{}'); } catch (e) { /* not JSON */ }
      if (x.status >= 200 && x.status < 300) resolve(out); else reject(new Error(out.error || ('HTTP ' + x.status)));
    };
    x.onerror = function () { reject(new Error('Keine Verbindung')); };
    x.send(data);
  });
});
function fbMB(n) { return (n / 1048576).toLocaleString('de-DE', { maximumFractionDigits: 1, minimumFractionDigits: 1 }) + ' MB'; }

function feedbackBarButton(bar, chatID) {
  var b = piiEl('button', 'chat-dir chat-wissen chat-feedback');
  b.type = 'button';
  b.id = 'chat-feedback';
  b.setAttribute('aria-label', 'Feedback zu diesem Chat');
  b.innerHTML = icon('thumb') + '<span>Feedback</span>';
  b.addEventListener('click', function () { feedbackOpen(chatID); });
  bar.append(b);
}

function feedbackOpen(chatID) {
  if (piiState.open) return;
  api('GET', 'feedback/chat?id=' + encodeURIComponent(chatID)).then(function (chat) {
    if (!chat.router) { toast('Der Router ist auf diesem Gerät nicht eingerichtet.'); return; }
    feedbackDialog(chatID, chat);
  }).catch(piiFail);
}

function feedbackDialog(chatID, chat) {
  var exported = chat.exported;
  var st = BrainPII.feedbackParse('');
  st.masked = Boolean(chat.masking);
  st.sending = false;
  st.view = 'form';
  st.mine = null;
  st.open = null;
  var section = function (view, label) {
    var box = piiEl('div', 'field');
    box.append(piiEl('label', '', label));
    view.body.append(box);
    return box;
  };
  piiDialog('feedback', 'Feedback zu diesem Chat', function (view) {
    if (st.view === 'mine') {
      view.title = 'Meine Feedbacks';
      if (!st.mine) view.body.append(piiEl('div', 'muted', 'Lade …'));
      else if (!st.mine.length) view.body.append(piiEl('div', 'muted', 'Du hast noch kein Feedback gesendet.'));
      var group = '';
      (st.mine || []).forEach(function (item) {
        var label = BrainPII.FEEDBACK_STATUS_LABEL[item.status] || 'Offen';
        if (label !== group) { group = label; view.body.append(piiEl('div', 'section-title', label)); }
        var row = piiEl('button', 'fb-row', BrainPII.feedbackMineLine(item));
        row.type = 'button';
        row.addEventListener('click', function () { st.open = st.open === item ? null : item; view.render(); });
        view.body.append(row);
        if (st.open === item) view.body.append(piiEl('pre', 'fb-detail selectable', BrainPII.feedbackMineDetails(item)));
      });
      piiButton(view.foot, '← Zurück', 'btn-ghost', function () { st.view = 'form'; view.title = 'Feedback zu diesem Chat'; view.render(); });
      piiButton(view.foot, 'Schließen', 'btn-primary', view.close);
      return;
    }
    var rating = piiEl('div', 'chips');
    ['good', 'bad', ''].forEach(function (value) {
      piiChip(rating, BrainPII.FEEDBACK_RATING_LABEL[value], st.rating === value, function () { st.rating = value; view.render(); });
    });
    section(view, 'Bewertung').append(rating);

    var comment = piiEl('textarea', 'fb-comment');
    comment.rows = 4;
    comment.placeholder = 'Optional: was war gut oder schlecht?';
    comment.maxLength = BrainPII.FEEDBACK_MAX_COMMENT;
    comment.value = st.comment;
    comment.addEventListener('input', function () { st.comment = comment.value; });
    section(view, 'Kommentar').append(comment);

    var data = piiEl('div', 'chips');
    if (chat.masking) piiChip(data, 'Maskiert', st.masked, function () { st.masked = true; view.render(); });
    piiChip(data, 'Klartext', !st.masked, function () { st.masked = false; view.render(); });
    var box = section(view, 'Daten');
    box.append(data);
    box.append(piiEl('div', 'hint', st.masked
      ? 'Personendaten gehen als Platzhalter wie [[PERSON_1]] hinaus – so, wie das Modell sie gesehen hat.'
      : 'Achtung: Der Chat geht mit allen Namen, Adressen und Werten hinaus.'));

    var lines = BrainPII.feedbackSummary(st, exported).split('\n');
    // the model by its name, not the router's id »llmrouter/rhapsody-4.1« (mac-test, Beta 207)
    var title = (exported && exported.info && exported.info.title) || 'ohne Titel';
    var id = ((exported && exported.info && exported.info.model) || {}).id || '';
    var nice = id ? id.split('/').pop().replace(/-/g, ' ').replace(/^./, function (c) { return c.toUpperCase(); }) : '';
    view.body.append(piiEl('div', 'muted', 'Chat: ' + title + (nice ? ' (' + nice + ')' : '') + ' · ' + lines[1] + (chat.more ? ' (die letzten 200 Nachrichten)' : '')));

    if (st.sending) {
      var prog = piiEl('div', 'fb-progress');
      var bar = piiEl('div', 'fb-bar');
      var fill = piiEl('div', 'fb-fill' + (st.step === 'upload' ? '' : ' fb-busy'));
      fill.style.width = st.step === 'upload' && st.total ? Math.max(2, Math.round(st.sent / st.total * 100)) + '%' : '100%';
      bar.append(fill);
      prog.append(bar, piiEl('div', 'muted', st.step === 'upload' && st.total
        ? 'Chat wird hochgeladen … ' + fbMB(st.sent) + ' von ' + fbMB(st.total)
        : st.step === 'router' ? 'Hochgeladen – der Router speichert das Feedback …' : st.masked ? 'Personendaten werden maskiert …' : 'Wird vorbereitet …'));
      view.body.append(prog);
    }
    piiButton(view.foot, 'Meine Feedbacks', 'btn-ghost', function () {
      st.comment = comment.value;
      st.view = 'mine';
      st.mine = null;
      view.render();
      fbRouter.myFeedback(50).then(function (items) { st.mine = BrainPII.feedbackMineSorted(items); view.render(); })
        .catch(function (e) { st.view = 'form'; view.render(); piiFail(e); });
    });
    piiButton(view.foot, 'Abbrechen', 'btn-ghost', view.close);
    var send = piiButton(view.foot, st.sending ? 'Sende …' : st.masked ? 'Senden' : 'Klartext senden', 'btn-primary', function () {
      if (st.sending) return;
      st.comment = comment.value.trim();
      st.sending = true;
      st.step = 'prepare'; st.sent = 0; st.total = 0;
      view.render();
      // the bar is redrawn at most every 150 ms; the rest of the dialog stays as it is
      var last = 0;
      fbProgress = function (sent, total) {
        if (sent < 0) { st.step = 'router'; view.render(); return; }
        st.step = 'upload'; st.sent = sent; st.total = total;
        var now = Date.now();
        if (now - last > 150 || sent >= total) { last = now; view.render(); }
      };
      var masked = st.masked;
      (masked ? piiVault.tokens(chatID) : Promise.resolve(null)).then(function (tokens) {
        var transcript = exported, replaced = 0;
        if (masked) {
          var m = BrainPII.feedbackMask(exported, tokens);
          transcript = m.value;
          replaced = m.replaced;
        }
        var payload = BrainPII.feedbackPayload({
          exported: transcript, sessionID: chatID, rating: st.rating, comment: st.comment, masked: masked,
          client: { app: 'brain-agent', plugin: BrainPII.feedbackPluginVersion() },
        });
        return fbRouter.feedback(payload).then(function (res) {
          fbProgress = null;
          view.close();
          toast('Feedback gesendet (Nr. ' + (res && res.id) + (masked ? ', ' + replaced + ' Wert(e) maskiert' : ', Klartext') + ').');
        });
      }).catch(function (e) {
        fbProgress = null;
        st.sending = false;
        view.render();
        piiFail(e);
      });
    });
    send.disabled = st.sending;
  });
}
