/* Brain-Agent: »Feedback« above a chat – the same as /feedback in terminal (src/tui.js) and desktop
   (src/gui.js openFeedback): rating, comment, masked or plain text, then the chat goes to the router's
   page »Feedback«; »Meine Feedbacks« shows what was sent with its status and the answers.
   Built from the plugin's core (pii-core.js); the app reads the chat and calls the router with the
   plugin's keys (feedback.go). A change belongs in all three places. */
'use strict';

var fbRouter = BrainPII.createRouterClient(function (method, path, body) {
  return api('POST', 'feedback', { fb: { method: method, path: path, body: body === undefined ? '' : JSON.stringify(body) } });
});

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
    view.body.append(piiEl('div', 'muted', lines[0] + ' · ' + lines[1] + (chat.more ? ' (die letzten 200 Nachrichten)' : '')));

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
      view.render();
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
          view.close();
          toast('Feedback gesendet (Nr. ' + (res && res.id) + (masked ? ', ' + replaced + ' Wert(e) maskiert' : ', Klartext') + ').');
        });
      }).catch(function (e) {
        st.sending = false;
        view.render();
        piiFail(e);
      });
    });
    send.disabled = st.sending;
  });
}
