'use strict';
// Web GUI of the PII vault. Plain DOM, no libraries. Everything that comes from the service is
// put into the page as text nodes, never as markup.
(function () {
  const app = document.getElementById('app');
  const ZONE = 'Europe/Vienna';
  const number = new Intl.NumberFormat('de-AT', { maximumFractionDigits: 1 });
  const stamp = new Intl.DateTimeFormat('de-AT', { timeZone: ZONE, day: '2-digit', month: '2-digit', year: 'numeric',
    hour: '2-digit', minute: '2-digit', second: '2-digit' });
  const localParts = new Intl.DateTimeFormat('sv-SE', { timeZone: ZONE, year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit' });

  const KIND = {
    anonymize: 'Anfrage gedeckt', deanonymize: 'Zurückübersetzt', confidential: 'Streng vertraulich',
    review_opened: 'Prüfung geöffnet', review_attended: 'Prüfung übernommen', review_resolved: 'Prüfung entschieden',
    review_closed: 'Prüfung geschlossen', decision: 'Entscheidung', session_deleted: 'Chat gelöscht',
    purge: 'Aufgeräumt', service_started: 'Dienst gestartet', error: 'Fehler', rejected: 'Abgewiesen',
    gui_login: 'Anmeldung', gui_login_failed: 'Anmeldung fehlgeschlagen', gui_lockout: 'Anmeldung gesperrt',
    gui_logout: 'Abmeldung', gui_reveal: 'Echte Werte angezeigt', gui_action: 'Aktion in der Weboberfläche',
    rule_derived: 'Regel abgeleitet', rule_withdrawn: 'Regel entfallen', rule_lifted: 'Regel aufgehoben',
    session_claimed: 'Chat einem Nutzer zugeordnet', column_rule_deleted: 'Spaltenregel gelöscht',
    column_rule_widened: 'Spaltenregel gilt für alle', type_state: 'Art umgeschaltet',
  };
  // The kinds of values, as the plugin names them (src/core.js PII_TYPE), in the order of the page »Arten«.
  const TYPE_NAME = {
    PERSON: 'Person', ORGANIZATION: 'Organisation (Firma)', LOCATION: 'Ort', STREET_ADDRESS: 'Adresse',
    EMAIL_ADDRESS: 'E-Mail', PHONE_NUMBER: 'Telefon', DATE_OF_BIRTH: 'Geburtsdatum', IBAN_CODE: 'IBAN', BIC_CODE: 'BIC',
    CREDIT_CARD: 'Kreditkarte', AT_SVNR: 'Sozialversicherungsnummer', AT_DE_UID: 'UID-Nummer',
    AT_DE_COMPANY_REG: 'Firmenbuchnummer', AT_DE_TAX_ID: 'Steuernummer', PASSPORT_ID: 'Ausweisnummer',
    CUSTOMER_ID: 'Kundennummer', ISIN: 'Wertpapierkennnummer (ISIN)', API_KEY: 'Zugangsschlüssel',
    DB_URI: 'Datenbankzugang', URL: 'Adresse im Netz', IP_ADDRESS: 'IP-Adresse',
  };
  const STATE_NAME = { on: 'An', columns: 'Nur in Tabellenspalten', off: 'Aus' };
  const STATE_HINT = { on: 'wird überall gefunden und geschützt',
    columns: 'wird nur in Tabellenspalten geschützt, deren Überschrift dazu passt',
    off: 'wird nicht mehr erkannt und nicht mehr geschützt' };
  const COLUMN_EXAMPLE = { PERSON: 'Name', ORGANIZATION: 'Firma', LOCATION: 'Ort', STREET_ADDRESS: 'Adresse', DATE_OF_BIRTH: 'Geburtsdatum' };
  const DECISION = { confirmed: 'maskieren', once: 'nur in diesem Chat maskieren', false_positive: 'Fehlalarm',
    once_false_positive: 'Fehlalarm nur in diesem Chat', reset: 'zurückgesetzt' };
  const RATING = { confirmed: 'maskieren, gemerkt', once: 'nur in diesem Chat', false_positive: 'Fehlalarm',
    once_false_positive: 'Fehlalarm, nur in diesem Chat', open: 'offen, ohne Entscheidung' };
  // How a finding of a chat was settled (the service's `how`).
  const SETTLED = { open: 'offen, noch nicht entschieden', auto: 'ohne Entscheidung maskiert', known: 'bestätigt durch frühere Entscheidung',
    user: 'bestätigt in diesem Chat', fp_known: 'Fehlalarm aus früherer Entscheidung', fp_user: 'Fehlalarm, in diesem Chat entschieden' };
  const ORIGIN = { confirmed: 'gemerkte Entscheidung', once: 'nur dieser Chat', auto: 'ohne Entscheidung' };
  const MODE = { full: 'voll', fast: 'schnell', vault: 'nur Bekanntes' };
  const CLOSED = { unattended: 'keine Oberfläche hat sie übernommen; die Werte wurden ohne Entscheidung gedeckt',
    timeout: 'Zeitgrenze erreicht', resolved: 'entschieden' };
  const FIELD = { method: 'Methode', path: 'Pfad', error: 'Fehlerklasse', message: 'Meldung', status: 'Status', address: 'Adresse',
    items: 'Texte', chars: 'Zeichen', modes: 'Prüfstufen', interactive: 'Mit Rückfrage', lock_wait_ms: 'Warten auf die Sperre (ms)',
    detect_ms: 'Erkennung (ms)', mask_ms: 'Decken (ms)', detected_texts: 'Neu erkannte Texte', masked_texts: 'Neu gedeckte Texte',
    new_values: 'Neue Werte', pending: 'Zu entscheiden', review: 'Prüfung', placeholders: 'Platzhalter im Ergebnis',
    texts: 'Texte', unknown_placeholders: 'Unbekannte Platzhalter', hits: 'Kennzeichnungen', findings: 'Funde', sources: 'Herkunft',
    waited_ms: 'Gewartet (ms)', decisions: 'Entscheidungen', open_ms: 'Offen (ms)', reason: 'Grund', attended: 'Übernommen',
    version: 'Version', failures: 'Fehlversuche', seconds: 'Sekunden', scope: 'Geltung', what: 'Was', values: 'Einträge',
    action: 'Aktion', entity_type: 'Art des Werts', decision: 'Entscheidung', before: 'Vorher', sessions: 'Chats',
    older_than_days: 'Älter als (Tage)', level: 'Stufe', team: 'Team', voters: 'Stimmen (Nutzer-IDs)',
    votes_free: 'Stimmen Fehlalarm (Nutzer-IDs)', votes_mask: 'Stimmen maskieren (Nutzer-IDs)', user: 'Nutzer-ID', name: 'Kennung',
    after: 'Nachher', by: 'Von' };
  const LEVEL = { global: 'für alle', team: 'für ein Team', user: 'für einen Nutzer', chat: 'für einen Chat', session: 'für einen Chat' };
  const HOW = { bestand: 'Bestand', rule: 'aus Stimmen abgeleitet', admin: 'von der Verwaltung gesetzt' };
  const ACTION = { chat_deleted: 'Chat gelöscht', decision_changed: 'Entscheidung geändert', decision_deleted: 'Entscheidung gelöscht',
    rule_lifted: 'Abgeleitete Regel aufgehoben', column_rule_deleted: 'Spaltenregel gelöscht', column_rule_widened: 'Spaltenregel gilt jetzt für alle' };

  // ---- small tools ----------------------------------------------------------------

  function h(tag, attrs, ...kids) {
    const node = document.createElement(tag);
    for (const [key, value] of Object.entries(attrs || {})) {
      if (value === null || value === undefined || value === false) continue;
      if (key === 'class') node.className = value;
      else if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
      else if (key === 'value') node.value = value;
      else if (key === 'checked' || key === 'disabled' || key === 'selected') node[key] = Boolean(value);
      else node.setAttribute(key, value === true ? '' : String(value));
    }
    add(node, kids);
    return node;
  }

  function add(node, kids) {
    for (const kid of [kids].flat(Infinity)) {
      if (kid === null || kid === undefined || kid === false) continue;
      node.appendChild(kid instanceof Node ? kid : document.createTextNode(String(kid)));
    }
    return node;
  }

  function fill(node, ...kids) {
    node.replaceChildren();
    return add(node, kids);
  }

  function parseTime(text) {
    if (!text) return null;
    const date = new Date(String(text).replace(' ', 'T') + 'Z');
    return Number.isNaN(date.getTime()) ? null : date;
  }

  function when(text) {
    const date = parseTime(text);
    return date ? stamp.format(date) : '–';
  }

  function ago(text) {
    const date = parseTime(text);
    if (!date) return '';
    const seconds = Math.max(0, Math.round((Date.now() - date.getTime()) / 1000));
    if (seconds < 60) return 'vor ' + seconds + ' s';
    if (seconds < 3600) return 'vor ' + Math.round(seconds / 60) + ' min';
    if (seconds < 172800) return 'vor ' + Math.round(seconds / 3600) + ' h';
    return 'vor ' + Math.round(seconds / 86400) + ' Tagen';
  }

  function timeCell(text) {
    return h('td', { class: 'nowrap time', title: ago(text) }, when(text));
  }

  // Vienna wall-clock time in the form of an <input type="datetime-local">.
  function viennaInput(date) {
    return localParts.format(date).replace(' ', 'T');
  }

  function ms(value) {
    if (value === null || value === undefined) return '–';
    if (value < 1000) return number.format(value) + ' ms';
    if (value < 60000) return number.format(value / 1000) + ' s';
    return number.format(value / 60000) + ' min';
  }

  function count(value) {
    return value === null || value === undefined ? '–' : number.format(value);
  }

  // "1 Wert", "2 Werte"
  function some(value, one, many) {
    return count(value) + ' ' + (value === 1 ? one : many);
  }

  function qs(values) {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(values)) {
      if (value !== '' && value !== null && value !== undefined && value !== false) query.set(key, value === true ? '1' : String(value));
    }
    const text = query.toString();
    return text ? '?' + text : '';
  }

  function chatLink(id) {
    return h('a', { href: '#/chat/' + encodeURIComponent(id), class: 'mono', title: id }, id);
  }

  function requestLink(id) {
    return id ? h('a', { href: '#/vorgang/' + encodeURIComponent(id), class: 'mono', onclick: (event) => event.stopPropagation() }, id) : '';
  }

  function tag(text, tone) {
    return h('span', { class: 'tag' + (tone ? ' ' + tone : '') }, text);
  }

  // ---- talking to the service -------------------------------------------------------

  class ApiError extends Error {
    constructor(status, message, data) {
      super(message);
      this.status = status;
      this.data = data || {};
    }
  }

  async function api(path, options) {
    const { method = 'GET', body, background = false } = options || {};
    const headers = { Accept: 'application/json' };
    if (method !== 'GET') {
      headers['X-PII-GUI'] = '1';
      headers['Content-Type'] = 'application/json';
    }
    if (background) headers['X-PII-GUI-Background'] = '1';
    let response;
    try {
      response = await fetch('api/' + path, { method, headers, credentials: 'same-origin', cache: 'no-store',
        body: body === undefined ? undefined : JSON.stringify(body) });
    } catch (error) {
      throw new ApiError(0, 'Der Dienst ist nicht erreichbar.');
    }
    let data = null;
    try { data = await response.json(); } catch (error) { data = null; }
    if (response.ok) return data;
    const detail = data && data.detail;
    const message = typeof detail === 'string' ? detail : 'Der Dienst antwortet mit Status ' + response.status + '.';
    if (response.status === 401 && path !== 'login') showLogin('Die Anmeldung ist abgelaufen.');
    if (response.status === 503 && path !== 'login') window.location.reload();
    throw new ApiError(response.status, message, data);
  }

  // ---- refreshing and routing -------------------------------------------------------

  let timers = [];
  let shown = 0;       // changes with every view, so late answers of an old view are dropped

  function every(milliseconds, task) {
    let busy = false;
    timers.push(window.setInterval(async () => {
      if (busy || document.hidden) return;
      busy = true;
      try { await task(); } catch (error) { /* the next round tries again; a 401 has already shown the login */ }
      busy = false;
    }, milliseconds));
  }

  function leave() {
    timers.forEach((timer) => window.clearInterval(timer));
    timers = [];
    shown += 1;
    return shown;
  }

  function failure(error, retry) {
    return h('div', { class: 'failure', role: 'alert' }, error && error.message ? error.message : 'Unbekannter Fehler.',
      retry ? [' ', h('button', { class: 'small', onclick: retry }, 'Noch einmal versuchen')] : null);
  }

  function ask(title, text, confirmLabel) {
    return new Promise((resolve) => {
      const dialog = h('dialog', {},
        h('h2', {}, title),
        [].concat(text).map((line) => h('p', {}, line)),
        h('div', { class: 'actions' },
          h('button', { onclick: () => dialog.close('no'), autofocus: true }, 'Abbrechen'),
          h('button', { class: 'danger', onclick: () => dialog.close('yes') }, confirmLabel)));
      dialog.addEventListener('close', () => {
        dialog.remove();
        resolve(dialog.returnValue === 'yes');
      });
      document.body.appendChild(dialog);
      dialog.showModal();
    });
  }

  // ---- diary events -----------------------------------------------------------------

  function tone(event) {
    const data = event.data || {};
    if (event.kind === 'error' || event.kind === 'gui_lockout') return 'bad';
    if (event.kind === 'rejected' || event.kind === 'confidential' || event.kind === 'gui_login_failed') return 'warn';
    if (event.kind === 'review_closed' && data.reason !== 'resolved') return 'warn';
    if (event.kind === 'deanonymize' && (data.unknown_placeholders || []).length) return 'warn';
    return '';
  }

  function pairs(object, names) {
    return Object.entries(object || {}).map(([key, value]) => ((names && names[key]) || key) + ' ' + count(value)).join(', ');
  }

  function describe(event) {
    const d = event.data || {};
    const parts = [];
    switch (event.kind) {
      case 'anonymize': {
        parts.push(some(d.items, 'Text', 'Texte') + ', ' + count(d.chars) + ' Zeichen' + (d.modes ? ' (' + pairs(d.modes, MODE) + ')' : ''));
        parts.push('Sperre ' + ms(d.lock_wait_ms) + ', Erkennung ' + ms(d.detect_ms) + ', Decken ' + ms(d.mask_ms));
        if (d.detected_texts || d.masked_texts) parts.push('neu gerechnet: ' + count(d.detected_texts) + ' erkannt, ' + count(d.masked_texts) + ' gedeckt');
        if ((d.new_values || []).length) parts.push('neue Werte: ' + d.new_values.map((v) => v.token + ' (' + (ORIGIN[v.origin] || v.origin) + ')').join(', '));
        if (d.pending && Object.keys(d.pending).length) parts.push('zu entscheiden: ' + pairs(d.pending));
        if (d.review) parts.push('Prüfung ' + String(d.review).slice(0, 8));
        parts.push(count(d.placeholders) + ' Platzhalter im Ergebnis');
        if (d.interactive === false) parts.push('ohne Rückfrage');
        break;
      }
      case 'deanonymize':
        parts.push(some(d.texts, 'Text', 'Texte'));
        if ((d.unknown_placeholders || []).length) parts.push('vom Modell erfundene oder veränderte Platzhalter: ' + d.unknown_placeholders.join(', '));
        break;
      case 'confidential':
        parts.push('Anfrage nicht verarbeitet');
        (d.hits || []).forEach((hit) => parts.push('„' + hit.marker + '“' + (hit.source ? ' aus ' + hit.source : '')));
        break;
      case 'review_opened':
        parts.push(some(d.findings, 'Fund', 'Funde') + ', Prüfung ' + String(d.review || '').slice(0, 8));
        if ((d.sources || []).filter(Boolean).length) parts.push('Herkunft: ' + d.sources.filter(Boolean).join(', '));
        break;
      case 'review_attended':
        parts.push('eine Oberfläche zeigt den Dialog, nach ' + ms(d.waited_ms) + ', Prüfung ' + String(d.review || '').slice(0, 8));
        break;
      case 'review_resolved':
        parts.push(pairs(d.decisions, DECISION) || 'keine Entscheidungen');
        parts.push('offen für ' + ms(d.open_ms) + ', Prüfung ' + String(d.review || '').slice(0, 8));
        break;
      case 'review_closed':
        parts.push((CLOSED[d.reason] || d.reason || 'ohne Angabe'));
        parts.push('offen für ' + ms(d.open_ms) + ', Prüfung ' + String(d.review || '').slice(0, 8));
        break;
      case 'decision':
        parts.push((d.decisions || []).map((entry) => entry.entity_type + ': ' + (DECISION[entry.decision] || entry.decision)).join(', ') || 'keine');
        break;
      case 'error':
        parts.push((d.method || '') + ' ' + (d.path || ''));
        parts.push((d.error || 'Fehler') + (d.message ? ': ' + d.message : ''));
        break;
      case 'rejected':
        parts.push((d.method || '') + ' ' + (d.path || ''));
        parts.push('Status ' + d.status);
        break;
      case 'purge':
        parts.push(some(d.sessions, 'Chat', 'Chats') + ' gelöscht, älter als ' + count(d.older_than_days) + ' Tage');
        break;
      case 'service_started':
        parts.push('Version ' + (d.version || '?'));
        break;
      case 'gui_login': case 'gui_logout':
        parts.push('von ' + (d.address || '?'));
        break;
      case 'gui_login_failed':
        parts.push('von ' + (d.address || '?') + ', ' + count(d.failures) + '. Fehlversuch');
        break;
      case 'gui_lockout':
        parts.push((d.scope === 'all' ? 'alle Anmeldungen' : 'Adresse ' + (d.address || '?')) + ' für ' + ms((d.seconds || 0) * 1000) + ' gesperrt');
        break;
      case 'gui_reveal':
        parts.push((d.what === 'decisions' ? 'Texte der Entscheidungen' : 'Werte des Chats') + ', ' + some(d.values, 'Eintrag', 'Einträge') + ', von ' + (d.address || '?'));
        break;
      case 'rule_derived':
      case 'rule_withdrawn':
      case 'rule_lifted':
        parts.push((d.entity_type || '') + ' · Fehlalarm ' + (d.level === 'team' ? 'für Team ' + (d.team || d.scope || '?') : 'für alle'));
        if (d.voters) parts.push('Stimmen von Nutzer ' + d.voters.join(', '));
        if (d.votes_mask && d.votes_mask.length) parts.push('Gegenstimme von Nutzer ' + d.votes_mask.join(', '));
        break;
      case 'type_state':
        parts.push((TYPE_NAME[d.entity_type] || d.entity_type || '') + ': ' + (STATE_NAME[d.before] || d.before || '?') + ' → '
          + (STATE_NAME[d.after] || d.after || '?'));
        if (d.by) parts.push('von ' + d.by);
        break;
      case 'gui_action':
        parts.push(ACTION[d.action] || d.action || '');
        if (d.entity_type) parts.push(d.entity_type + (d.decision ? ': ' + (DECISION[d.decision] || d.decision) : ''));
        parts.push('von ' + (d.address || '?'));
        break;
      default:
        parts.push(Object.entries(d).map(([key, value]) => key + ': ' + (typeof value === 'object' ? JSON.stringify(value) : value)).join(', '));
    }
    return parts.filter(Boolean).join(' · ');
  }

  function eventDetail(event) {
    const list = h('dl', { class: 'facts' });
    const row = (name, value) => add(list, [h('dt', {}, name), h('dd', {}, value)]);
    row('Zeit', when(event.ts) + ' (' + ZONE + ')');
    row('Art', (KIND[event.kind] || event.kind) + ' (' + event.kind + ')');
    if (event.session_id) row('Chat', chatLink(event.session_id));
    if (event.request_id) row('Vorgang', requestLink(event.request_id));
    if (event.duration_ms !== null && event.duration_ms !== undefined) row('Dauer', ms(event.duration_ms));
    let trace = null;
    for (const [key, value] of Object.entries(event.data || {})) {
      if (key === 'traceback') trace = String(value);
      else row(FIELD[key] || key, typeof value === 'object' && value !== null ? JSON.stringify(value) : String(value));
    }
    const around = parseTime(event.ts);
    const links = around ? h('p', {}, h('a', { href: '#/protokoll' + qs({
      start: viennaInput(new Date(around.getTime() - 120000)), end: viennaInput(new Date(around.getTime() + 180000)) }) },
    'Was davor und danach geschah')) : null;
    return h('div', {}, list, trace ? [h('p', { class: 'dim' }, 'Ablaufverfolgung (die letzten 4 000 Zeichen; die Ursache steht am Ende):'), h('pre', { class: 'trace' }, trace)] : null, links);
  }

  // A table of diary events. Rows open on click and stay open while new rows arrive.
  function eventTable(options) {
    const showChat = !options || options.showChat !== false;
    const openAll = Boolean(options && options.openAll);
    const body = h('tbody');
    const columns = showChat ? 6 : 5;
    const node = h('div', { class: 'tablewrap' }, h('table', {},
      h('thead', {}, h('tr', {}, h('th', {}, 'Zeit'), h('th', {}, 'Art'), showChat ? h('th', {}, 'Chat') : null,
        h('th', {}, 'Vorgang'), h('th', { class: 'num' }, 'Dauer'), h('th', {}, 'Was geschah'))),
      body));
    const empty = h('div', { class: 'empty' }, (options && options.emptyText) || 'Keine Einträge.');
    const holder = h('div', {}, node, empty);

    function rows(event) {
      const detail = h('tr', { class: 'detail' + (openAll ? '' : ' hidden') }, h('td', { colspan: columns }));
      let built = false;
      const build = () => {
        if (!built) fill(detail.firstChild, eventDetail(event));
        built = true;
      };
      if (openAll) build();
      const main = h('tr', { class: 'click ' + tone(event), onclick: () => {
        build();
        detail.classList.toggle('hidden');
      } },
      timeCell(event.ts),
      h('td', { class: 'nowrap' }, tag(KIND[event.kind] || event.kind, tone(event))),
      showChat ? h('td', { class: 'id' }, event.session_id
        ? h('a', { href: '#/chat/' + encodeURIComponent(event.session_id), title: event.session_id,
          onclick: (click) => click.stopPropagation() }, event.session_id) : '') : null,
      h('td', { class: 'nowrap' }, requestLink(event.request_id)),
      h('td', { class: 'num' }, event.duration_ms === null || event.duration_ms === undefined ? '' : ms(event.duration_ms)),
      h('td', { class: 'wide' }, describe(event)));
      return [main, detail];
    }

    function state() {
      const none = !body.firstChild;
      node.classList.toggle('hidden', none);
      empty.classList.toggle('hidden', !none);
    }

    state();
    return {
      node: holder,
      set(events) { fill(body, events.map(rows)); state(); },
      prepend(events) { body.prepend(...events.flatMap(rows)); state(); },
      append(events) { add(body, events.map(rows)); state(); },
    };
  }

  // Filters, the table, "older" and the refreshing: used for the diary, the errors and a chat.
  function eventList(root, fixed, options) {
    const token = shown;
    const settings = Object.assign({ showChat: true, problems: false, interval: 5000 }, options || {});
    const preset = settings.preset || {};
    const table = eventTable({ showChat: settings.showChat, emptyText: settings.emptyText });
    const status = h('span', { class: 'dim' });
    const kind = h('select', { 'aria-label': 'Art' }, h('option', { value: '' }, settings.problems ? 'Fehler und abgewiesene' : 'Alle Arten'));
    const chat = h('input', { type: 'search', placeholder: 'Chat-ID', 'aria-label': 'Chat-ID' });
    const request = h('input', { type: 'search', placeholder: 'Vorgang', 'aria-label': 'Vorgang', value: preset.request_id || '' });
    const custom = Boolean(preset.start || preset.end);
    const span = h('select', { 'aria-label': 'Zeitraum' },
      [['', 'Gesamte Zeit'], ['15', 'Letzte 15 Minuten'], ['60', 'Letzte Stunde'], ['1440', 'Letzte 24 Stunden'],
        ['10080', 'Letzte 7 Tage'], ['custom', 'Von … bis …']].map(([value, label]) => h('option', { value, selected: custom && value === 'custom' }, label)));
    const start = h('input', { type: 'datetime-local', 'aria-label': 'Von', value: preset.start || '' });
    const end = h('input', { type: 'datetime-local', 'aria-label': 'Bis', value: preset.end || '' });
    const range = h('span', { class: custom ? '' : 'hidden' }, start, ' bis ', end, ' ', h('span', { class: 'dim' }, '(Wiener Zeit)'));
    const no404 = h('input', { type: 'checkbox', checked: true });
    const live = h('input', { type: 'checkbox', checked: true });
    const more = h('button', { onclick: older }, 'Ältere laden');
    const problem = h('div');
    let newest = 0;
    let oldest = 0;
    let kindsKnown = '';

    if (settings.problems) add(kind, [h('option', { value: 'error' }, 'Nur Fehler'), h('option', { value: 'rejected' }, 'Nur abgewiesene')]);

    function query(extra) {
      const custom = span.value === 'custom';
      return 'events' + qs(Object.assign({
        kind: kind.value, chat: fixed.chat || chat.value.trim(), request_id: request.value.trim(),
        problems: settings.problems, no404: settings.problems && no404.checked,
        since_minutes: custom ? '' : span.value, start: custom ? start.value : '', end: custom ? end.value : '',
      }, extra || {}));
    }

    function kinds(list) {
      if (settings.problems || list.join() === kindsKnown) return;
      kindsKnown = list.join();
      const chosen = kind.value;
      fill(kind, h('option', { value: '' }, 'Alle Arten'), list.map((name) => h('option', { value: name, selected: name === chosen }, KIND[name] || name)));
    }

    async function load() {
      fill(problem);
      status.textContent = 'Lädt …';
      try {
        const data = await api(query({ limit: 200 }));
        if (token !== shown) return;
        kinds(data.kinds || []);
        table.set(data.events);
        newest = data.events.length ? data.events[0].id : 0;
        oldest = data.events.length ? data.events[data.events.length - 1].id : 0;
        more.disabled = data.events.length < 200;
        status.textContent = data.events.length === 200 ? 'Die 200 neuesten Einträge' : some(data.events.length, 'Eintrag', 'Einträge');
      } catch (error) {
        if (token !== shown) return;
        status.textContent = '';
        fill(problem, failure(error, load));
      }
    }

    async function older() {
      if (!oldest) return;
      more.disabled = true;
      try {
        const data = await api(query({ limit: 200, before: oldest }));
        if (token !== shown) return;
        table.append(data.events);
        if (data.events.length) oldest = data.events[data.events.length - 1].id;
        more.disabled = data.events.length < 200;
      } catch (error) {
        if (token === shown) fill(problem, failure(error, older));
      }
    }

    async function fresh() {
      if (!live.checked || (span.value === 'custom' && end.value)) return;
      const data = await api(query({ limit: 200, after: newest || '' }), { background: true });
      if (token !== shown || !data.events.length) return;
      kinds(data.kinds || []);
      if (newest) table.prepend(data.events); else table.set(data.events);
      newest = data.events[0].id;
      if (!oldest) oldest = data.events[data.events.length - 1].id;
      status.textContent = 'Zuletzt neu: ' + when(data.events[0].ts);
    }

    let typing = 0;
    const later = () => {
      window.clearTimeout(typing);
      typing = window.setTimeout(load, 300);
    };
    kind.addEventListener('change', load);
    span.addEventListener('change', () => {
      range.classList.toggle('hidden', span.value !== 'custom');
      load();
    });
    [start, end, no404].forEach((input) => input.addEventListener('change', load));
    [chat, request].forEach((input) => input.addEventListener('input', later));

    add(root, [
      h('div', { class: 'filters' }, kind, fixed.chat ? null : chat, request, span, range,
        settings.problems ? h('label', {}, no404, 'Unbekannte Adressen (404) ausblenden') : null,
        h('label', {}, live, 'Laufend aktualisieren'), status),
      problem, table.node, h('div', { class: 'actions' }, more)]);
    every(settings.interval, fresh);
    return load();
  }

  // ---- views ------------------------------------------------------------------------

  function viewOverview(root) {
    const token = shown;
    const body = h('div', {}, h('p', { class: 'dim' }, 'Lädt …'));
    add(root, [h('h1', {}, 'Übersicht'), body]);

    function fact(label, value, sub, bad) {
      return h('div', { class: 'fact' + (bad ? ' bad' : '') }, h('div', { class: 'label' }, label),
        h('div', { class: 'value' }, value), sub ? h('div', { class: 'sub' }, sub) : null);
    }

    function draw(data) {
      const day = data.last_24h || {};
      const cache = data.cache || {};
      const lookups = (cache.hits || 0) + (cache.misses || 0);
      const decisions = data.decisions || {};
      const types = Object.entries(data.values_by_type || {}).sort((a, b) => b[1] - a[1]);
      const latency = data.latency || {};
      const line = (label, key) => {
        const item = latency[key] || {};
        return h('tr', {}, h('td', {}, label), h('td', { class: 'num' }, ms(item.median)), h('td', { class: 'num' }, ms(item.p95)),
          h('td', { class: 'num' }, ms(item.max)));
      };
      fill(body,
        h('div', { class: 'grid' },
          fact('Dienst', 'läuft', 'Version ' + data.version + ' · gestartet ' + when(data.started_at)),
          fact('Chats', count(data.chats), count(data.chats_with_values) + ' mit Werten'),
          fact('Werte', count(data.values), some(types.length, 'Art', 'Arten')),
          fact('Gemerkte Entscheidungen', count((decisions.confirmed || 0) + (decisions.false_positive || 0)),
            count(decisions.confirmed || 0) + ' maskieren · ' + count(decisions.false_positive || 0) + ' Fehlalarm · '
            + count(decisions.chat || 0) + ' nur für einen Chat · ' + count(decisions.user || 0) + ' von Nutzern · '
            + count(decisions.team || 0) + ' für Teams · ' + some(decisions.columns || 0, 'Spaltenregel', 'Spaltenregeln')),
          fact('Offene Prüfungen', count((data.open_reviews || []).length), 'warten auf eine Entscheidung'),
          fact('Fehler, 24 Stunden', count(data.errors_24h), null, data.errors_24h > 0),
          fact('Abgewiesen, 24 Stunden', count(data.rejected_24h), 'Antworten mit Status 400 und höher'),
          fact('Anfragen, 24 Stunden', count(day.anonymize || 0), count(day.confidential || 0) + ' als streng vertraulich gesperrt')),
        h('div', { class: 'columns' },
          h('div', {},
            h('h2', {}, 'Dauer einer Anfrage, letzte 24 Stunden'),
            (latency.total || {}).count ? [h('div', { class: 'tablewrap' }, h('table', {},
              h('thead', {}, h('tr', {}, h('th', {}, 'Abschnitt'), h('th', { class: 'num' }, 'Median'), h('th', { class: 'num' }, '95 %'), h('th', { class: 'num' }, 'Längste'))),
              h('tbody', {}, line('Gesamt', 'total'), line('Warten auf die Sperre', 'lock_wait_ms'), line('Erkennung', 'detect_ms'), line('Decken', 'mask_ms')))),
            h('p', { class: 'dim' }, 'Aus ' + some(latency.total.count, 'Anfrage', 'Anfragen') + ' zum Decken.')]
              : h('div', { class: 'empty' }, 'In den letzten 24 Stunden gab es keine Anfrage.'),
            h('h2', {}, 'Zwischenspeicher'),
            h('dl', { class: 'facts' },
              h('dt', {}, 'Erkennung'), h('dd', {}, count(cache.detections) + ' Texte'),
              h('dt', {}, 'Deckung'), h('dd', {}, count(cache.masked) + ' Texte'),
              h('dt', {}, 'Belegt'), h('dd', {}, number.format(Object.values(cache.used_mb || {}).reduce((a, b) => a + b, 0))
                + ' von ' + count(cache.budget_mb) + ' MB'),
              h('dt', {}, 'Treffer'), h('dd', {}, count(cache.hits) + ' von ' + count(lookups)
                + (lookups ? ' (' + number.format(100 * cache.hits / lookups) + ' %)' : '')),
              h('dt', {}, 'Stand der Entscheidungen'), h('dd', {}, count(cache.decision_epoch)),
              h('dt', {}, 'Einträge im Protokoll'), h('dd', {}, count(data.events)))),
          h('div', {},
            h('h2', {}, 'Offene Prüfungen'),
            (data.open_reviews || []).length ? h('div', { class: 'tablewrap' }, h('table', {},
              h('thead', {}, h('tr', {}, h('th', {}, 'Chat'), h('th', { class: 'num' }, 'Funde'), h('th', {}, 'Zustand'))),
              h('tbody', {}, data.open_reviews.map((review) => h('tr', {}, h('td', { class: 'id' }, chatLink(review.session_id)),
                h('td', { class: 'num' }, count(review.findings)),
                h('td', {}, review.attended ? 'Dialog ist offen' : 'wartet auf eine Oberfläche'))))))
              : h('div', { class: 'empty' }, 'Keine Prüfung offen.'),
            h('h2', {}, 'Werte nach Art'),
            types.length ? h('div', { class: 'tablewrap' }, h('table', {},
              h('thead', {}, h('tr', {}, h('th', {}, 'Art'), h('th', { class: 'num' }, 'Werte'))),
              h('tbody', {}, types.map(([name, value]) => h('tr', {}, h('td', { class: 'mono' }, name), h('td', { class: 'num' }, count(value)))))))
              : h('div', { class: 'empty' }, 'Noch keine Werte gespeichert.'))),
        h('h2', {}, 'Letzte Fehler'),
        errors.node,
        h('p', {}, h('a', { href: '#/fehler' }, 'Alle Fehler und abgewiesenen Anfragen')));
      errors.set(data.last_errors || []);
    }

    const errors = eventTable({ emptyText: 'Kein Fehler im Protokoll.' });
    const load = async (background) => {
      try {
        const data = await api('overview', { background });
        if (token === shown) draw(data);
      } catch (error) {
        if (token === shown && !background) fill(body, failure(error, () => load(false)));
      }
    };
    every(10000, () => load(true));
    return load(false);
  }

  // A column head in two lines, with what it counts as a tooltip.
  function head(title, sub, explanation) {
    return h('th', { class: 'num', title: explanation }, title, sub ? h('div', { class: 'sub' }, sub) : null);
  }

  // A count in a table; nothing found is shown dimmed.
  function amount(value, title) {
    return h('td', Object.assign({ class: 'num' }, title ? { title } : {}), value ? count(value) : h('span', { class: 'dim' }, '0'));
  }

  function how(chat) {
    return Object.assign({ open: 0, auto: 0, known: 0, user: 0, fp_known: 0, fp_user: 0 }, chat.how || {});
  }

  function viewChats(root) {
    const token = shown;
    const search = h('input', { type: 'search', placeholder: 'Chat-ID enthält …', 'aria-label': 'Chat-ID' });
    const status = h('span', { class: 'dim' });
    const body = h('div');
    add(root, [h('h1', {}, 'Chats'), h('div', { class: 'filters' }, search, status), body]);

    function draw(data) {
      status.textContent = some(data.total, 'Chat', 'Chats') + (data.chats.length < data.total ? ', ' + count(data.chats.length) + ' gezeigt' : '');
      if (!data.chats.length) {
        fill(body, h('div', { class: 'empty' }, search.value.trim() ? 'Kein Chat mit dieser ID.' : 'Der Dienst kennt noch keinen Chat.'));
        return;
      }
      fill(body, h('div', { class: 'tablewrap' }, h('table', {},
        h('thead', {}, h('tr', {}, h('th', {}, 'Chat'), h('th', {}, 'Nutzer'),
          head('Funde', '', 'Alles, was in den Texten dieses Chats gefunden wurde, jeder Wert einmal: maskiert, Fehlalarm oder noch offen.'),
          head('Fehlalarm', 'früher', 'Nicht maskiert, weil eine frühere Entscheidung oder Spaltenregel (aus einem anderen Chat oder der Verwaltung) den Wert als Fehlalarm führt.'),
          head('Fehlalarm', 'manuell', 'In diesem Chat als Fehlalarm entschieden.'),
          head('Bestätigt', 'nicht interaktiv', 'Maskiert, ohne dass in diesem Chat jemand entschieden hat: durch eine frühere Entscheidung oder vorsorglich ohne Entscheidung.'),
          head('Bestätigt', 'durch Nutzer', 'In diesem Chat im Prüfdialog zum Maskieren bestätigt (gemerkt oder nur für diesen Chat).'),
          head('Deckungen', 'Stellen', 'Maskierte Stellen: so viele Platzhalter standen höchstens in einer Anfrage dieses Chats. Ein Wert, der zwölfmal vorkommt, zählt zwölfmal.'),
          h('th', {}, 'Letzte Aktivität'),
          h('th', {}, 'Prüfung'), h('th', { class: 'num' }, 'Fehler'), h('th', { class: 'num' }, 'Einträge'))),
        h('tbody', {}, data.chats.map((chat) => h('tr', { class: 'click' + (chat.errors ? ' bad' : ''),
          onclick: () => { window.location.hash = '#/chat/' + encodeURIComponent(chat.session_id); } },
        h('td', { class: 'id' }, chatLink(chat.session_id)),
        h('td', {}, chat.owner || h('span', { class: 'dim' }, '–')),
        h('td', { class: 'num' }, count(chat.findings)),
        amount(how(chat).fp_known), amount(how(chat).fp_user),
        amount(how(chat).known + how(chat).auto, how(chat).auto ? count(how(chat).auto) + ' davon ohne Entscheidung' : ''),
        amount(how(chat).user), amount(chat.placements),
        timeCell(chat.last_activity),
        h('td', {}, chat.review ? tag('offen, ' + some(chat.review.findings, 'Fund', 'Funde'), 'warn') : h('span', { class: 'dim' }, 'keine')),
        h('td', { class: 'num' }, chat.errors ? tag(count(chat.errors), 'bad') : '0'),
        h('td', { class: 'num' }, count(chat.events))))))));
    }

    const load = async (background) => {
      try {
        const data = await api('chats' + qs({ q: search.value.trim() }), { background });
        if (token === shown) draw(data);
      } catch (error) {
        if (token === shown && !background) fill(body, failure(error, () => load(false)));
      }
    };
    let typing = 0;
    search.addEventListener('input', () => {
      window.clearTimeout(typing);
      typing = window.setTimeout(() => load(false), 250);
    });
    every(10000, () => load(true));
    return load(false);
  }

  function viewChat(root, id) {
    const token = shown;
    const head = h('div');
    const values = h('div');
    const timeline = h('div');
    add(root, [h('p', {}, h('a', { href: '#/chats' }, '← Alle Chats')), h('h1', {}, 'Chat ', h('span', { class: 'mono' }, id)),
      head, h('h2', {}, 'Funde'), values, h('h2', {}, 'Verlauf'), timeline]);
    let revealed = false;

    function drawValues(chat) {
      // Findings with a placeholder are the chat's values; of those outside table columns only the first are listed.
      const grouped = chat.values.reduce((sum, value) => sum + (value.group && !value.unmasked ? value.count : 0), 0);
      const listed = chat.values.filter((value) => !value.group && value.token).length;
      const total = (chat.value_count === undefined ? listed : chat.value_count) - grouped;
      if (!chat.values.length) {
        fill(values, h('div', { class: 'empty' }, 'In diesem Chat wurde nichts gefunden (oder der Chat wurde gelöscht).'));
        return;
      }
      const counts = how(chat);
      const summary = [[counts.fp_known, 'Fehlalarm aus früheren Entscheidungen'], [counts.fp_user, 'Fehlalarm manuell'],
        [counts.known + counts.auto, 'bestätigt nicht interaktiv' + (counts.auto ? ' (' + count(counts.auto) + ' davon ohne Entscheidung)' : '')],
        [counts.user, 'bestätigt durch Nutzer'], [counts.open, 'offen']].filter((part) => part[0]);
      fill(values,
        h('div', { class: 'actions' },
          chat.revealed
            ? [h('button', { onclick: () => { revealed = false; load(false); } }, 'Echte Werte wieder verbergen'),
              h('span', { class: 'notice' }, 'Echte Werte sind sichtbar. Das Anzeigen steht im Protokoll.')]
            : [h('button', { onclick: reveal }, 'Echte Werte anzeigen'),
              h('span', { class: 'dim' }, 'Verborgen. Das Anzeigen wird im Protokoll vermerkt.')]),
        summary.length ? h('p', { class: 'dim' }, summary.map((part) => count(part[0]) + ' ' + part[1]).join(' · ')) : null,
        h('div', { class: 'tablewrap' }, h('table', {},
          h('thead', {}, h('tr', {}, h('th', {}, 'Platzhalter'), h('th', {}, 'Art'), h('th', {}, 'Schreibweisen'), h('th', {}, 'Zustand'),
            h('th', {}, 'Bewertung'), h('th', {}, 'Einstufung'))),
          h('tbody', {}, chat.values.map((value) => value.group ? h('tr', {},
            h('td', { class: 'nowrap' }, value.unmasked ? count(value.count) + ' Funde ohne Platzhalter' : count(value.count) + (value.column ? ' Werte aus Spalte „' + value.column + '“' : ' Werte aus Tabellenspalten')),
            h('td', { class: 'mono' }, value.entity_type),
            h('td', { class: 'wide' }, value.examples && value.examples.length
              ? 'z. B. ' + value.examples.join(', ') + (value.count > value.examples.length ? ' …' : '')
              : h('span', { class: 'dim' }, value.unmasked ? 'verborgen' : 'von einer Spaltenregel entschieden, verborgen')),
            h('td', {}, state(value)),
            h('td', {}, (RATING[value.rating] || value.rating) + (value.unmasked ? '' : ' (Spaltenregel)')),
            h('td', {}, SETTLED[value.how] || '')) : h('tr', {},
            h('td', { class: 'mono nowrap' }, value.token || h('span', { class: 'dim' }, 'keiner')),
            h('td', { class: 'mono' }, value.entity_type),
            h('td', { class: 'wide' }, value.surfaces
              ? value.surfaces.map((surface) => h('div', {}, surface.token ? h('span', { class: 'mono dim' }, surface.token + ' ') : null, surface.text))
              : h('span', { class: 'dim' }, count(value.spellings) + (value.spellings === 1 ? ' Schreibweise' : ' Schreibweisen') + ', verborgen')),
            h('td', {}, state(value)),
            h('td', {}, value.rating === 'open' ? tag(RATING.open, 'warn') : (RATING[value.rating] || value.rating)),
            h('td', {}, SETTLED[value.how] || ''))))),
        listed < total ? h('div', { class: 'dim' }, 'Gezeigt sind die ersten ' + count(listed) + ' einzelnen Werte mit Platzhalter, unentschiedene zuerst; der Chat hält '
          + count(total) + ' einzelne Werte außerhalb von Tabellenspalten.') : null));
    }

    // Masked, left as it is, or still waiting for a decision without a placeholder.
    function state(value) {
      if (value.masked) return tag('wird gedeckt', 'good');
      return value.rating === 'open' ? tag('nicht gedeckt, offen', 'warn') : tag('freigegeben');
    }

    function draw(chat) {
      const errorsNote = chat.review
        ? tag('Prüfung offen: ' + some(chat.review.findings, 'Fund', 'Funde') + ', ' + (chat.review.attended ? 'Dialog ist offen' : 'wartet auf eine Oberfläche'), 'warn')
        : h('span', { class: 'dim' }, 'Keine Prüfung offen.');
      fill(head, h('div', { class: 'actions' },
        h('span', {}, some(chat.finding_count === undefined ? chat.values.length : chat.finding_count, 'Fund', 'Funde') + ' · '
          + some(chat.placements || 0, 'maskierte Stelle', 'maskierte Stellen') + ' · ' + some(chat.events, 'Eintrag', 'Einträge') + ' im Protokoll · '),
        chat.decisions ? h('a', { href: '#/entscheidungen' + qs({ chat: id }) }, some(chat.decisions, 'Entscheidung', 'Entscheidungen') + ' nur für diesen Chat') : h('span', { class: 'dim' }, 'keine eigenen Entscheidungen'),
        errorsNote,
        h('button', { class: 'danger', onclick: remove }, 'Chat löschen')));
      drawValues(chat);
    }

    async function reveal() {
      try {
        const chat = await api('chat/reveal', { method: 'POST', body: { id } });
        if (token !== shown) return;
        revealed = true;
        draw(chat);
      } catch (error) {
        if (token === shown) fill(values, failure(error, () => load(false)));
      }
    }

    async function remove() {
      const sure = await ask('Chat löschen?', ['Funde, Werte, Schreibweisen und die Entscheidungen, die nur für diesen Chat gelten, werden gelöscht. '
        + 'Platzhalter dieses Chats lassen sich danach nicht mehr zurückübersetzen.',
      'Die Einträge im Protokoll bleiben bis zum nächsten Aufräumen stehen.'], 'Chat löschen');
      if (!sure) return;
      try {
        await api('chat/delete', { method: 'POST', body: { id } });
        window.location.hash = '#/chats';
      } catch (error) {
        if (token === shown) fill(head, failure(error, () => load(false)));
      }
    }

    async function load(background) {
      // While the real values are on screen, the refresh must not fetch them again and again.
      if (background && revealed) return;
      try {
        const chat = await api('chat' + qs({ id }), { background });
        if (token === shown) draw(chat);
      } catch (error) {
        if (token !== shown || background) return;
        fill(head, failure(error, error.status === 404 ? null : () => load(false)));
        fill(values);
      }
    }

    every(10000, () => load(true));
    eventList(timeline, { chat: id }, { showChat: false, emptyText: 'Zu diesem Chat steht nichts im Protokoll.' });
    return load(false);
  }

  function viewErrors(root) {
    add(root, [h('h1', {}, 'Fehler und abgewiesene Anfragen'),
      h('p', { class: 'dim' }, 'Fehler sind Anfragen, bei denen der Dienst selbst gescheitert ist (mit Ablaufverfolgung). '
        + 'Abgewiesen heißt: der Dienst hat mit Status 400 oder höher geantwortet, etwa bei falschem Zugangsschlüssel. '
        + 'Das Feld „Vorgang“ findet einen Eintrag über seine Nummer; eine Zeile anklicken zeigt alles dazu.')]);
    const list = h('div');
    add(root, list);
    return eventList(list, {}, { problems: true, interval: 10000, emptyText: 'Keine Fehler und keine abgewiesenen Anfragen.' });
  }

  async function viewRequest(root, query) {
    const token = shown;
    const body = h('div', {}, h('p', { class: 'dim' }, 'Sucht …'));
    add(root, [h('h1', {}, 'Suche nach ', h('span', { class: 'mono' }, query)), body]);
    try {
      const data = await api('find' + qs({ q: query }));
      if (token !== shown) return;
      if (!data.events.length && data.chats.length === 1) {
        window.location.replace('#/chat/' + encodeURIComponent(data.chats[0].session_id));
        return;
      }
      const table = eventTable({ openAll: data.events.length <= 20, emptyText: 'Kein Vorgang beginnt mit „' + data.query + '“. '
        + 'Das Protokoll reicht so weit zurück wie die Aufbewahrung (30 Tage).' });
      table.set(data.events);
      fill(body, h('h2', {}, 'Vorgänge'), table.node,
        data.events.some((event) => event.kind === 'error' && !event.session_id)
          ? h('p', { class: 'dim' }, 'Gescheiterte Anfragen stehen ohne Chat im Protokoll. „Was davor und danach geschah“ zeigt die Einträge um diesen Zeitpunkt.') : null,
        data.chats.length ? [h('h2', {}, 'Chats mit dieser ID'), h('ul', {}, data.chats.map((chat) => h('li', {}, chatLink(chat.session_id),
          ' · ' + some(chat.findings, 'Fund', 'Funde') + ' · ' + when(chat.last_activity))))] : null);
    } catch (error) {
      if (token === shown) fill(body, failure(error));
    }
  }

  function viewDecisions(root, params) {
    const token = shown;
    const onlyChat = params.get('chat') || '';
    const scope = h('select', { 'aria-label': 'Geltung' }, h('option', { value: '' }, 'Alle'), h('option', { value: 'global' }, 'Für alle'),
      h('option', { value: 'teams' }, 'Für ein Team'), h('option', { value: 'users' }, 'Für einen Nutzer'),
      h('option', { value: 'chats' }, 'Nur für einen Chat'));
    const type = h('select', { 'aria-label': 'Art' }, h('option', { value: '' }, 'Alle Arten'));
    const text = h('input', { type: 'search', placeholder: 'Text enthält …', 'aria-label': 'Text' });
    const status = h('span', { class: 'dim' });
    const body = h('div');
    const columns = h('div');
    const problem = h('div');
    let revealed = false;
    let typesKnown = '';
    add(root, [h('h1', {}, 'Entscheidungen'),
      onlyChat ? h('p', {}, 'Nur Entscheidungen für den Chat ', chatLink(onlyChat), ' · ', h('a', { href: '#/entscheidungen' }, 'alle zeigen')) : null,
      h('div', { class: 'filters' }, onlyChat ? null : scope, type, text,
        h('button', { onclick: () => { revealed = !revealed; load(); } }, 'Texte anzeigen oder verbergen'), status),
      problem, body, columns]);

    const filters = () => ({ scope: onlyChat || scope.value, entity_type: type.value, q: text.value.trim() });

    function draw(data) {
      const list = data.decisions;
      if ((data.types || []).join() !== typesKnown) {
        typesKnown = (data.types || []).join();
        const chosen = type.value;
        fill(type, h('option', { value: '' }, 'Alle Arten'), data.types.map((name) => h('option', { value: name, selected: name === chosen }, name)));
      }
      status.textContent = some(list.length, 'Entscheidung', 'Entscheidungen') + (data.revealed ? ' · Texte sichtbar, im Protokoll vermerkt' : ' · Texte verborgen');
      if (!list.length) {
        fill(body, h('div', { class: 'empty' }, 'Keine Entscheidung passt zu diesem Filter.'));
        return;
      }
      fill(body, h('div', { class: 'tablewrap' }, h('table', {},
        h('thead', {}, h('tr', {}, h('th', {}, 'Art'), h('th', {}, 'Text'), h('th', {}, 'Entscheidung'), h('th', {}, 'Gilt'),
          h('th', {}, 'Seit'), h('th', {}, 'Ändern'))),
        h('tbody', {}, list.map((entry) => {
          const mask = entry.decision !== 'false_positive';
          const lifted = entry.decision === 'blocked';
          const fixed = entry.scope === 'user' || entry.scope === 'team' || lifted;   // only to delete
          const holds = entry.scope === 'global' ? 'für alle' : entry.scope === 'team' ? 'für Team ' + entry.name
            : entry.scope === 'user' ? 'für Nutzer ' + entry.name : ['nur in ', chatLink(entry.session_id)];
          return h('tr', {},
            h('td', { class: 'mono' }, entry.entity_type),
            h('td', { class: 'wide' }, entry.text === null ? h('span', { class: 'dim' }, 'verborgen') : entry.text),
            h('td', {}, lifted ? tag('Regel aufgehoben') : mask ? tag('maskieren', 'good') : tag('Fehlalarm')),
            h('td', { class: 'id' }, holds, HOW[entry.origin] && !lifted ? h('div', { class: 'dim' }, HOW[entry.origin]) : null),
            timeCell(entry.created_at),
            h('td', { class: 'nowrap' },
              mask && !fixed ? h('button', { class: 'small', onclick: () => change(entry, 'false_positive') }, 'Zu Fehlalarm') : null,
              !mask && !fixed ? h('button', { class: 'small', onclick: () => change(entry, 'confirmed') }, 'Zu maskieren') : null,
              mask && entry.scope === 'chat' ? [' ', h('button', { class: 'small', onclick: () => change(entry, 'confirmed') }, 'Für alle maskieren')] : null,
              ' ', h('button', { class: 'small danger', onclick: () => remove(entry) },
                lifted ? 'Wieder zulassen' : entry.origin === 'rule' ? 'Aufheben' : 'Löschen')));
        })))));
    }

    function what(entry) {
      return entry.entity_type + (entry.text === null ? ' (Text verborgen)' : ' „' + entry.text + '“');
    }

    async function act(path, payload) {
      fill(problem);
      try {
        await api(path, { method: 'POST', body: payload });
      } catch (error) {
        if (token === shown) fill(problem, failure(error));
      }
      if (token === shown) await load();
    }

    async function change(entry, decision) {
      const lines = [what(entry) + ' wird ab jetzt in allen Chats ' + (decision === 'confirmed' ? 'maskiert, ohne Nachfrage.' : 'nicht mehr maskiert.')];
      if (entry.scope === 'chat') lines.push('Die Entscheidung, die nur für diesen Chat galt, wird dabei durch die allgemeine ersetzt.');
      if (await ask('Entscheidung ändern?', lines, decision === 'confirmed' ? 'Maskieren' : 'Als Fehlalarm merken')) {
        await act('decisions/change', { id: entry.id, decision });
      }
    }

    async function remove(entry) {
      if (entry.decision === 'blocked') {
        if (await ask('Regel wieder zulassen?', ['Die Aufhebung für ' + what(entry) + ' wird gelöscht. Reichen die Stimmen der Nutzer, entsteht die Regel sofort wieder.'],
          'Wieder zulassen')) await act('decisions/delete', { id: entry.id });
        return;
      }
      if (entry.origin === 'rule') {
        if (await ask('Abgeleitete Regel aufheben?', ['Die Regel für ' + what(entry) + ' wird aufgehoben und entsteht aus denselben oder weiteren Stimmen nicht wieder.',
          'Die Entscheidungen der einzelnen Nutzer bleiben für sie selbst bestehen.'], 'Aufheben')) await act('decisions/delete', { id: entry.id });
        return;
      }
      const lines = ['Die Entscheidung für ' + what(entry) + ' wird gelöscht. Beim nächsten Vorkommen wird wieder gefragt.'];
      if (entry.scope === 'chat') lines.push('Gibt es für denselben Wert auch eine Entscheidung für alle, wird sie mit gelöscht.');
      if (entry.scope === 'user') lines.push('Das ist die Stimme eines Nutzers: Eine daraus abgeleitete Regel für ein Team oder für alle kann damit entfallen.');
      if (await ask('Entscheidung löschen?', lines, 'Löschen')) await act('decisions/delete', { id: entry.id });
    }

    function drawColumns(rules) {
      if (onlyChat) rules = rules.filter((rule) => rule.scope_id === onlyChat);
      if (!rules.length) return fill(columns);
      fill(columns, h('h2', {}, 'Spaltenregeln'),
        h('p', { class: 'dim' }, 'Eine Regel gilt für eine ganze Tabellenspalte, wiedererkannt an ihrer Überschrift und den Überschriften ihrer Tabelle. Für die einzelnen Werte gibt es keine Entscheidungen.'),
        h('div', { class: 'tablewrap' }, h('table', {},
          h('thead', {}, h('tr', {}, h('th', {}, 'Art'), h('th', {}, 'Spalte'), h('th', {}, 'Zuerst gesehen in'), h('th', {}, 'Entscheidung'),
            h('th', {}, 'Gilt'), h('th', {}, 'Seit'), h('th', {}, 'Ändern'))),
          h('tbody', {}, rules.map((rule) => h('tr', {},
            h('td', { class: 'mono' }, rule.entity_type),
            h('td', {}, rule.label),
            h('td', { class: 'dim' }, rule.source || '–'),
            h('td', {}, rule.decision === 'false_positive' ? tag('Fehlalarm') : tag('maskieren', 'good')),
            h('td', { class: 'id' }, rule.level === 'global' ? 'für alle' : rule.level === 'user' ? 'für Nutzer ' + (rule.name || rule.scope_id)
              : ['nur in ', chatLink(rule.scope_id)], HOW[rule.origin] ? h('div', { class: 'dim' }, HOW[rule.origin]) : null),
            timeCell(rule.created_at),
            h('td', { class: 'nowrap' },
              rule.level !== 'global' ? h('button', { class: 'small', onclick: () => widen(rule) }, 'Für alle') : null, ' ',
              h('button', { class: 'small danger', onclick: () => dropRule(rule) }, 'Löschen'))))))));
    }

    async function widen(rule) {
      const how = rule.decision === 'false_positive' ? 'nie maskiert' : 'ohne Nachfrage maskiert';
      if (await ask('Spaltenregel für alle setzen?', ['Die Spalte „' + rule.label + '“ (' + rule.entity_type + ') wird ab jetzt bei allen Nutzern ' + how
        + ', in jeder Tabelle mit denselben Überschriften.'], 'Für alle setzen')) await act('column-rules/widen', { id: rule.id });
    }

    async function dropRule(rule) {
      if (await ask('Spaltenregel löschen?', ['Die Regel für die Spalte „' + rule.label + '“ wird gelöscht. Beim nächsten Mal wird wieder nach der Spalte gefragt.',
        'Werte, die schon in Chats stehen, bleiben, wie sie sind.'], 'Löschen')) await act('column-rules/delete', { id: rule.id });
    }

    async function load() {
      try {
        const data = revealed ? await api('decisions/reveal', { method: 'POST', body: filters() }) : await api('decisions' + qs(filters()));
        if (token === shown) draw(data);
        const rules = await api('column-rules');
        if (token === shown) drawColumns(rules.rules || []);
      } catch (error) {
        if (token === shown) fill(body, failure(error, load));
      }
    }

    let typing = 0;
    [scope, type].forEach((input) => input.addEventListener('change', load));
    text.addEventListener('input', () => {
      window.clearTimeout(typing);
      typing = window.setTimeout(load, 300);
    });
    return load();
  }

  // ---- which kinds of values are found and protected ----------------------------------

  function viewTypes(root) {
    const token = shown;
    const problem = h('div');
    const body = h('div');
    add(root, [h('h1', {}, 'Arten'),
      h('p', {}, 'Hier legen Sie fest, welche Arten von Werten der Dienst findet und schützt. Eine Änderung gilt sofort für alle neuen Anfragen.'),
      h('p', { class: 'dim' }, 'Schon geschützte Werte bleiben gespeichert. Wird eine Art wieder eingeschaltet, werden ihre Werte wieder geschützt.'),
      problem, body]);

    function draw(data) {
      const states = data.states || {};
      fill(body, h('div', { class: 'tablewrap' }, h('table', {},
        h('thead', {}, h('tr', {}, h('th', {}, 'Art'), h('th', {}, 'Einstellung'), h('th', {}, 'Bedeutung'))),
        h('tbody', {}, (data.types || []).map((entry) => {
          const choice = h('select', { 'aria-label': 'Einstellung für ' + (TYPE_NAME[entry.entity_type] || entry.entity_type),
            onchange: () => change(entry, choice.value, choice, states) },
          entry.allowed.map((state) => h('option', { value: state, selected: state === entry.state }, STATE_NAME[state] || state)));
          return h('tr', { class: entry.state === 'off' ? 'warn' : '' },
            h('td', {}, TYPE_NAME[entry.entity_type] || entry.entity_type),
            h('td', {}, choice),
            h('td', { class: entry.state === 'on' ? 'dim' : '' }, (STATE_HINT[entry.state] || '')
              + (entry.state === 'columns' && COLUMN_EXAMPLE[entry.entity_type] ? ', etwa »' + COLUMN_EXAMPLE[entry.entity_type] + '«' : '')));
        })))));
    }

    async function change(entry, state, choice, states) {
      const name = TYPE_NAME[entry.entity_type] || entry.entity_type;
      if (state === 'off' || (state === 'columns' && entry.state === 'on')) {
        const off = Object.entries(states).filter(([type, now]) => (type === entry.entity_type ? state : now) === 'off').length;
        const total = Object.keys(states).length;
        const lines = state === 'off'
          ? ['»' + name + '« wird dann nicht mehr erkannt und nicht mehr geschützt. Werte dieser Art gehen ungeschützt an Cloud-Modelle.',
            'Danach sind ' + off + ' von ' + total + ' Arten aus.']
          : ['»' + name + '« wird dann nur noch in Tabellenspalten geschützt. Im übrigen Text gehen Werte dieser Art ungeschützt an Cloud-Modelle.'];
        if (!(await ask(state === 'off' ? '»' + name + '« ausschalten?' : '»' + name + '« nur in Tabellenspalten?', lines,
          state === 'off' ? 'Ausschalten' : 'Nur in Tabellenspalten'))) {
          choice.value = entry.state;
          return;
        }
      }
      fill(problem);
      try {
        const data = await api('types/change', { method: 'POST', body: { entity_type: entry.entity_type, state } });
        if (token === shown) draw(data);
      } catch (error) {
        if (token === shown) {
          choice.value = entry.state;
          fill(problem, failure(error));
        }
      }
    }

    const load = async () => {
      try {
        const data = await api('types');
        if (token === shown) draw(data);
      } catch (error) {
        if (token === shown) fill(body, failure(error, load));
      }
    };
    return load();
  }

  function viewDiary(root, params) {
    add(root, h('h1', {}, 'Protokoll'));
    const list = h('div');
    add(root, list);
    return eventList(list, {}, { preset: { start: params.get('start') || '', end: params.get('end') || '', request_id: params.get('vorgang') || '' },
      emptyText: 'Kein Eintrag passt zu diesem Filter.' });
  }

  // ---- frame ------------------------------------------------------------------------

  const PAGES = [['uebersicht', 'Übersicht'], ['chats', 'Chats'], ['fehler', 'Fehler'], ['entscheidungen', 'Entscheidungen'], ['arten', 'Arten'], ['protokoll', 'Protokoll']];
  let main = null;
  let links = {};

  function frame() {
    const find = h('input', { type: 'search', placeholder: 'Vorgang oder Chat-ID', 'aria-label': 'Vorgang oder Chat-ID suchen' });
    links = {};
    main = h('main');
    fill(app,
      h('header', { class: 'top' }, h('strong', {}, 'PII-Vault'),
        h('nav', {}, PAGES.map(([key, label]) => (links[key] = h('a', { href: '#/' + key }, label)))),
        h('form', { onsubmit: (event) => {
          event.preventDefault();
          if (!find.value.trim()) return;
          window.location.hash = '#/vorgang/' + encodeURIComponent(find.value.trim());
          find.value = '';
        } }, find, h('button', {}, 'Suchen'), h('button', { type: 'button', onclick: logout }, 'Abmelden'))),
      main);
  }

  function route() {
    if (!main) return;
    leave();
    const hash = window.location.hash.replace(/^#\/?/, '');
    const [path, search] = hash.split('?');
    const [page, ...rest] = path.split('/');
    let argument = rest.join('/');
    try { argument = decodeURIComponent(argument); } catch (error) { /* shown as typed */ }
    const params = new URLSearchParams(search || '');
    const active = { chat: 'chats', vorgang: 'fehler' }[page] || page || 'uebersicht';
    for (const [key, link] of Object.entries(links)) link.classList.toggle('on', key === active);
    fill(main);
    window.scrollTo(0, 0);
    if (page === 'chats') viewChats(main);
    else if (page === 'chat' && argument) viewChat(main, argument);
    else if (page === 'fehler') viewErrors(main);
    else if (page === 'vorgang' && argument) viewRequest(main, argument);
    else if (page === 'entscheidungen') viewDecisions(main, params);
    else if (page === 'protokoll') viewDiary(main, params);
    else if (page === 'arten') viewTypes(main);
    else viewOverview(main);
  }

  async function logout() {
    try { await api('logout', { method: 'POST', body: {} }); } catch (error) { /* the login follows either way */ }
    showLogin('Abgemeldet.');
  }

  function showLogin(note) {
    leave();
    main = null;
    const password = h('input', { type: 'password', name: 'password', autocomplete: 'current-password', required: true, autofocus: true });
    const message = h('p', { class: note ? 'dim' : 'hidden', role: 'status' }, note || '');
    const button = h('button', { class: 'primary' }, 'Anmelden');
    const form = h('form', { onsubmit: async (event) => {
      event.preventDefault();
      button.disabled = true;
      message.className = 'dim';
      message.textContent = 'Prüft …';
      try {
        await api('login', { method: 'POST', body: { password: password.value } });
        start();
      } catch (error) {
        button.disabled = false;
        password.value = '';
        password.focus();
        message.className = 'failure';
        message.textContent = error.status === 429 && error.data.retry_after
          ? error.message + ' Neuer Versuch in ' + ms(error.data.retry_after * 1000) + '.' : error.message;
      }
    } }, h('label', { class: 'stack' }, 'Passwort', password), button);
    fill(app, h('main', { class: 'narrow' }, h('h1', {}, 'PII-Vault'), h('p', { class: 'dim' }, 'Anmeldung zur Weboberfläche.'), form, message));
    password.focus();
  }

  async function start() {
    let state;
    try {
      state = await api('session');
    } catch (error) {
      fill(app, h('main', { class: 'narrow' }, h('h1', {}, 'PII-Vault'), failure(error, start)));
      return;
    }
    if (state.setup) {
      window.location.reload();
      return;
    }
    if (!state.authenticated) {
      showLogin('');
      return;
    }
    frame();
    route();
  }

  window.addEventListener('hashchange', route);
  start();
}());
