// Mail und Kalender: a draft waits for the user (setup/mail_ausgang.go, core.js MAIL_EVENT).
// Recipients, subject and text with their real values; Senden, Ändern (in place), Verwerfen;
// closed without a choice it keeps waiting. The same as in the terminal and the desktop app.
'use strict';

function mailCall(action, id, extra) {
  var body = { action: action, id: id };
  Object.keys(extra || {}).forEach(function (k) { body[k] = extra[k]; });
  return api('POST', 'mail', { mail: body });
}

function mailEvent(data) {
  if (!data || !data.id) return;
  var f = state.frame;
  var shown = isView('chat') && (data.sessionID === state.view.id || (f && data.sessionID === f.session));
  if (!shown || piiState.open) return;
  mailCall('show', data.id).then(function (view) {
    if (!view || view.status !== 'wartet') return;
    mailOpen(data.id, view);
    if (document.hidden || !document.hasFocus()) api('POST', 'show').catch(function () { /* stays */ });
  }).catch(piiFail);
}

function mailOpen(id, view) {
  var st = { editing: false, busy: false, done: false, fields: {} };
  var dialog = piiDialog('mail', BrainPII.mailApprovalView(view).title, function (d) {
    var s = BrainPII.mailApprovalView(view);
    d.title = s.title;
    var o = view.inhalt || {};
    var isMail = String(view.art || '').indexOf('mail-') === 0;
    var editable = { 'Betreff': view.art !== 'termin-antwort' ? 'betreff' : '',
      'Empfänger': isMail && view.art !== 'mail-antworten' && view.art !== 'mail-allen' ? 'an' : '' };
    var table = piiEl('div', 'mail-rows');
    table.style.cssText = 'display:grid;grid-template-columns:8rem minmax(0,1fr);gap:6px 12px;margin-bottom:12px';
    s.rows.forEach(function (row) {
      var label = piiEl('div', 'muted', row.label);
      table.append(label);
      var field = st.editing && editable[row.label];
      if (field) {
        var input = piiEl('input');
        input.type = 'text';
        input.setAttribute('aria-label', row.label);
        input.value = field === 'an' ? (o.an || []).join(', ') : String(o[field] || '');
        input.addEventListener('input', function () { st.fields[field] = input.value; });
        table.append(input);
      } else {
        var value = piiEl('div', 'selectable', row.value);
        value.style.cssText = 'white-space:pre-wrap;word-break:break-word';
        table.append(value);
      }
    });
    d.body.append(table);
    if (s.attachments.length) {
      var box = piiEl('div', 'mail-attachments');
      box.style.cssText = 'display:flex;flex-direction:column;gap:4px;margin-bottom:12px';
      box.append(piiEl('div', 'muted', 'Anhänge'));
      s.attachments.forEach(function (a) {
        var line = piiEl('div');
        line.style.cssText = 'display:flex;align-items:center;gap:8px';
        var name = piiEl('div', 'selectable', a.name + ' · ' + a.size + (a.note ? ' – ' + a.note : ''));
        name.style.cssText = 'flex:1;word-break:break-word';
        line.append(name);
        piiButton(line, 'Entfernen', 'btn-ghost', act('remove:' + a.key));
        box.append(line);
      });
      d.body.append(box);
    }
    if (st.editing) {
      var area = piiEl('textarea');
      area.setAttribute('aria-label', 'Text');
      area.rows = 12;
      area.value = s.text;
      area.addEventListener('input', function () { st.fields.text = area.value; });
      d.body.append(area);
    } else {
      var text = piiEl('div', 'selectable', s.text);
      text.style.cssText = 'white-space:pre-wrap;word-break:break-word;border-top:1px solid var(--line);padding-top:10px;max-height:50vh;overflow:auto';
      d.body.append(text);
    }
    function act(action) {
      return function () {
        if (st.busy) return;
        st.busy = true;
        var done;
        if (action === 'edit') { st.editing = true; st.fields = {}; done = Promise.resolve(); }
        else if (action.indexOf('remove:') === 0) {
          done = mailCall('change', id, { text: BrainPII.mailDraftFile(view, BrainPII.mailWithout(view, action.slice(7))) }).then(function (next) {
            view = next; toast(BrainPII.MAIL_TEXT.changed);
          });
        }
        else if (action === 'apply') {
          var change = {};
          Object.keys(st.fields).forEach(function (k) { change[k] = st.fields[k]; });
          if (change.an !== undefined) change.an = BrainPII.mailPeople(change.an);
          done = mailCall('change', id, { text: BrainPII.mailDraftFile(view, change) }).then(function (next) {
            view = next; st.editing = false; toast(BrainPII.MAIL_TEXT.changed);
          });
        } else if (action === 'send') {
          done = mailCall('send', id, { hash: view.hash }).then(function () { st.done = true; toast(BrainPII.MAIL_TEXT.sent); });
        } else if (action === 'drop') {
          done = mailCall('drop', id).then(function () { st.done = true; toast(BrainPII.MAIL_TEXT.dropped); });
        }
        done.catch(piiFail).then(function () {
          st.busy = false;
          if (st.done) d.close(); else d.render();
        });
      };
    }
    if (st.editing) {
      piiButton(d.foot, 'Abbrechen', 'btn-ghost', function () { st.editing = false; d.render(); });
      piiButton(d.foot, 'Übernehmen', 'btn-primary', act('apply'));
    } else {
      piiButton(d.foot, BrainPII.MAIL_TEXT.drop, 'btn-ghost', act('drop'));
      piiButton(d.foot, BrainPII.MAIL_TEXT.edit, '', act('edit'));
      piiButton(d.foot, BrainPII.MAIL_TEXT.send, 'btn-primary', act('send'));
    }
  });
  if (dialog) dialog.onClose = function () { if (!st.done) toast(BrainPII.MAIL_TEXT.kept); };
}
