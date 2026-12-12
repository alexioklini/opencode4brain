// Invented test data of the acceptance area mail-kalender in Apple Mail and Calendar (JXA), in the
// signed-in session of the user. Mail: a mailbox »On My Mac« (in no account, so nothing goes to
// the owner's accounts), filled by importing an mbox the case wrote (Mail's own »import Mail
// mailbox«; Mail cannot make a received mail any other way) and moving the marked mails out of the
// import into it. Calendar: a calendar of its own with the appointments of 2031 and a weekly series
// (»serien«, one event with a recurrence rule, counted once in »termine«). Only that mailbox,
// the import and that calendar are touched; nothing else is read.
//
//   osascript -l JavaScript mac.js anlegen|entfernen|zaehlen <testdaten.json> [<ABN-Import.mbox>]
//
// Output: one JSON line, {"ok":true,"aktion":…,"ordner":true|false,"mails":n,"ungelesen":n,
// "kalender":true|false,"termine":n} or {"ok":false,"fehler":"…"}.
ObjC.import('Foundation')

const IMPORT = 'ABN-Import'

function readText(path) {
  const s = $.NSString.stringWithContentsOfFileEncodingError(path, $.NSUTF8StringEncoding, null)
  if (s.isNil()) throw new Error('Testdaten nicht lesbar: ' + path)
  return s.js
}

function isLocal(box) {
  try {
    const a = box.account()
    return a === null || a === undefined
  } catch (e) {
    return true
  }
}

// the top-level mailbox »On My Mac« of that name
function localBox(Mail, name) {
  for (const b of Mail.mailboxes()) {
    try {
      if (b.name() === name && isLocal(b)) return b
    } catch (e) {}
  }
  return null
}

// a local mailbox of that name at any depth (the import lands in »Import/<name>«)
function findBox(list, name, depth) {
  if (depth > 3) return null
  for (const b of list) {
    try {
      if (b.name() === name) return b
      const inner = findBox(b.mailboxes(), name, depth + 1)
      if (inner) return inner
    } catch (e) {}
  }
  return null
}

function marked(box, mark) {
  return box.messages().filter((m) => {
    try { return String(m.subject()).indexOf(mark) >= 0 } catch (e) { return false }
  })
}

function calendarOf(Cal, name) {
  const list = Cal.calendars.whose({ name: name })()
  return list.length ? list[0] : null
}

function at(text) {
  const [d, hm] = text.split('T')
  const [y, mo, da] = d.split('-').map(Number)
  const [h, mi] = hm.split(':').map(Number)
  return new Date(y, mo - 1, da, h, mi, 0)
}

function count(data) {
  const Mail = Application('Mail')
  const Cal = Application('Calendar')
  const box = localBox(Mail, data.ordner)
  let mails = 0, unread = 0
  if (box) {
    for (const m of marked(box, data.marke)) { mails++; if (!m.readStatus()) unread++ }
  }
  const cal = calendarOf(Cal, data.kalender)
  let events = 0
  if (cal) events = cal.events().filter((e) => String(e.summary()).indexOf(data.marke) >= 0).length
  return { ordner: !!box, mails: mails, ungelesen: unread, kalender: !!cal, termine: events }
}

function remove(data) {
  const Mail = Application('Mail')
  const imp = findBox(Mail.mailboxes(), IMPORT, 0)
  if (imp && isLocal(imp)) Mail.delete(imp)
  // the folder »Import« Mail made for it, when nothing else is in it
  for (const b of Mail.mailboxes()) {
    try {
      if (/^Import( \d+)?$/.test(b.name()) && isLocal(b) && b.messages().length === 0 && b.mailboxes().length === 0) Mail.delete(b)
    } catch (e) {}
  }
  const box = localBox(Mail, data.ordner)
  if (box) Mail.delete(box)
  const Cal = Application('Calendar')
  const cal = calendarOf(Cal, data.kalender)
  if (cal) {
    try {
      Cal.delete(cal)
    } catch (e) {
      // a calendar that cannot go: at least its marked appointments
      for (const ev of cal.events()) {
        if (String(ev.summary()).indexOf(data.marke) >= 0) Cal.delete(ev)
      }
    }
  }
}

function create(data, mbox) {
  const Mail = Application('Mail')
  let box = localBox(Mail, data.ordner)
  if (!box) {
    Mail.make({ new: 'mailbox', withProperties: { name: data.ordner } })
    box = localBox(Mail, data.ordner)
  }
  if (!box) throw new Error('Mail hat den Ordner ' + data.ordner + ' nicht angelegt')
  try {
    Mail.importMailMailbox({ at: Path(mbox) })
  } catch (e) {
    throw new Error('Mail übernimmt die Testmails nicht (import Mail mailbox): ' + e)
  }
  let imp = null
  for (let i = 0; i < 60; i++) {
    imp = findBox(Mail.mailboxes(), IMPORT, 0)
    if (imp && marked(imp, data.marke).length >= data.mails.length) break
    delay(1)
  }
  if (!imp) throw new Error('Mail hat die Testmails nicht übernommen (kein Ordner ' + IMPORT + ')')
  for (const m of marked(imp, data.marke)) Mail.move(m, { to: box })
  for (let i = 0; i < 20 && marked(box, data.marke).length < data.mails.length; i++) delay(0.5)
  for (const m of marked(box, data.marke)) {
    const subject = String(m.subject())
    const spec = data.mails.filter((x) => x.betreff === subject)[0]
    if (spec) m.readStatus = !spec.ungelesen
  }
  Mail.delete(imp)
  for (const b of Mail.mailboxes()) {
    try {
      if (/^Import( \d+)?$/.test(b.name()) && isLocal(b) && b.messages().length === 0 && b.mailboxes().length === 0) Mail.delete(b)
    } catch (e) {}
  }

  const Cal = Application('Calendar')
  let cal = calendarOf(Cal, data.kalender)
  if (!cal) {
    try {
      Cal.make({ new: 'calendar', withProperties: { name: data.kalender } })
    } catch (e) {
      Cal.calendars.push(Cal.Calendar({ name: data.kalender }))
    }
    cal = calendarOf(Cal, data.kalender)
  }
  if (!cal) throw new Error('Kalender hat den Kalender ' + data.kalender + ' nicht angelegt')
  for (const t of data.termine) {
    cal.events.push(Cal.Event({ summary: t.betreff, startDate: at(t.beginn), endDate: at(t.ende), location: t.ort }))
  }
  // a weekly series: one event with an RFC 5545 rule, counted once – brain-mail (EventKit) lists
  // each occurrence
  for (const s of data.serien || []) {
    cal.events.push(Cal.Event({ summary: s.betreff, startDate: at(s.beginn), endDate: at(s.ende), location: s.ort,
      recurrence: 'FREQ=WEEKLY;INTERVAL=1;COUNT=' + Number(s.woechentlich) }))
  }
}

function run(argv) {
  const action = argv[0]
  let data
  try {
    data = JSON.parse(readText(argv[1]))
    if (!data.marke || !data.ordner || !data.kalender) throw new Error('Testdaten ohne Marke, Ordner oder Kalender')
    if (action === 'zaehlen') return JSON.stringify(Object.assign({ ok: true, aktion: action }, count(data)))
    if (action === 'entfernen') {
      remove(data)
      return JSON.stringify(Object.assign({ ok: true, aktion: action }, count(data)))
    }
    if (action !== 'anlegen') throw new Error('anlegen, entfernen oder zaehlen')
    remove(data) // a run that broke off left something: start clean
    create(data, argv[2])
    return JSON.stringify(Object.assign({ ok: true, aktion: action }, count(data)))
  } catch (e) {
    if (data && action === 'anlegen') {
      try { remove(data) } catch (x) {}
    }
    return JSON.stringify({ ok: false, fehler: String(e) })
  }
}
