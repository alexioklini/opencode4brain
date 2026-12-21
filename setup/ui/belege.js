/* Brain-Agent: »Belege« under an answer (docs/plan-belege-pruefen.md phase 1). The plugin checks
   beside the chat whether an answer's claims stand in the sources it read (src/belege.js) and keeps
   the checks per chat; the app reads them (belege.go, GET /api/belege) and tells of new ones (event
   "belege"). The chat view is a frame of its own (chatview.js): it gets them by message
   ({brain: 'belege', session, entries}) and draws the strip under the answer. Like »Sicherheit«
   (sicherheit.js): loaded when the chat's bar is drawn, sent again when the frame is ready. */
'use strict';

// per chat the entries as known (oldest first); loading: the request running for a chat
var belState = { entries: {}, loading: {}, prices: null };

function belPost(chatID, entries) {
  var f = typeof state !== 'undefined' && state.frame;
  var frame = typeof document !== 'undefined' && document.getElementById('chat-frame');
  if (!f || !f.base || !f.ready || !frame || !frame.contentWindow) return false;
  frame.contentWindow.postMessage({ brain: 'belege', session: chatID, entries: entries || belState.entries[chatID] || [], prices: belState.prices }, f.base);
  return true;
}

function belLoad(chatID) {
  if (!chatID || belState.loading[chatID]) return belState.loading[chatID] || null;
  belState.loading[chatID] = api('GET', 'belege?id=' + encodeURIComponent(chatID)).then(function (res) {
    belState.entries[chatID] = (res && res.entries) || [];
    if (res && res.preise) belState.prices = res.preise;
    belPost(chatID);
    return belState.entries[chatID];
  }).catch(function () { return null; }).then(function (entries) {
    delete belState.loading[chatID];
    return entries;
  });
  return belState.loading[chatID];
}

// a new check (or one that runs now): kept and sent on at once
function belEvent(data) {
  if (!data || !data.sessionID || !data.entry || !data.entry.kind) return;
  var chatID = data.sessionID;
  if (data.entry.kind === 'pruefung') (belState.entries[chatID] || (belState.entries[chatID] = [])).push(data.entry);
  belPost(chatID, [data.entry]);
}

// the frame is ready: everything known again
function belFrameReady() {
  Object.keys(belState.entries).forEach(function (id) { belPost(id); });
}
