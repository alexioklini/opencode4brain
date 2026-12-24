// Invented test data of the acceptance area mail-kalender in Apple Mail and Calendar (JXA), in the
// signed-in session of the user. Mail: a mailbox »On My Mac« (in no account, so nothing goes to
// the owner's accounts), filled by importing an mbox the case wrote (Mail's own »import Mail
// mailbox«; Mail cannot make a received mail any other way) and moving the marked mails out of the
// import into it. Calendar: a calendar of its own with the appointments of 2031 and a weekly series
// (»serien«, one event with a recurrence rule, counted once in »termine«). Only that mailbox,
// the import, the parking mailbox »Brain-Abnahme-Ablage« and that calendar are touched; nothing
// else is read.
//
// Mail deletes no mailbox and no message for a script (mac-test, beta 119: »delete« of a mailbox
// fails with -10000 in every form, »delete« of a message changes nothing, »deleted status« breaks
// the connection) – moving a message between local mailboxes works. So nothing is ever deleted in
// Mail: »entfernen« moves the marked mails into the parking mailbox (outside the test fence, which
// shows brain-mail the mailbox »Brain-Abnahme« alone), and »anlegen« takes them back from there,
// one per subject, importing the mbox only for what is missing. Empty local mailboxes stay (the
// folder, the import, a probe's): they are named in »leer« of the answer. Calendars go with
// Cal.delete(Cal.calendars.byName(name)) (an element from whose() fails with -10000).
//
//   osascript -l JavaScript mac.js anlegen|entfernen|zaehlen <testdaten.json> [<ABN-Import.mbox>]
//
// Output: one JSON line, {"ok":true,"aktion":…,"ordner":true|false,"mails":n,"ungelesen":n,
// "kalender":true|false,"termine":n} or {"ok":false,"fehler":"…"}.
ObjC.import('Foundation')

const IMPORT = 'ABN-Import'
// where »entfernen« puts the marked mails (Mail deletes none for a script)
const ABLAGE = 'Brain-Abnahme-Ablage'
// local mailboxes of the tests that may stay behind empty (an import, a probe of beta 119)
const LEFT = /^(Brain-Abnahme(-Probe)?|ABN-Import( \d+)?|Importiert|Import( \d+)?)$/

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

// every local mailbox of the tests at any depth (the import lands in »Importiert/ABN-Import«)
function testBoxes(list, depth, out) {
  if (depth > 3) return out
  for (const b of list) {
    try {
      const name = b.name()
      if (isLocal(b) && (LEFT.test(name) || name.indexOf(IMPORT) === 0)) out.push(b)
      testBoxes(b.mailboxes(), depth + 1, out)
    } catch (e) {}
  }
  return out
}

function localMade(Mail, name) {
  let box = localBox(Mail, name)
  if (!box) {
    Mail.make({ new: 'mailbox', withProperties: { name: name } })
    box = localBox(Mail, name)
  }
  if (!box) throw new Error('Mail hat den Ordner ' + name + ' nicht angelegt')
  return box
}

// move the marked mails of »from« to »to« and wait until »from« shows them gone
function moveMarked(Mail, from, to, mark) {
  const list = marked(from, mark)
  for (const m of list) Mail.move(m, { to: to })
  for (let i = 0; i < 20 && list.length && marked(from, mark).length > 0; i++) delay(0.5)
  return list.length
}

function emptyBoxes(Mail) {
  return testBoxes(Mail.mailboxes(), 0, []).filter((b) => {
    try { return b.messages().length === 0 } catch (e) { return false }
  }).map((b) => b.name())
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
  return { ordner: !!box, mails: mails, ungelesen: unread, kalender: !!cal, termine: events, leer: emptyBoxes(Mail) }
}

function removeCalendar(Cal, name, mark) {
  if (!calendarOf(Cal, name)) return
  try {
    Cal.delete(Cal.calendars.byName(name))
  } catch (e) {}
  const cal = calendarOf(Cal, name)
  if (!cal) return
  // a calendar that cannot go: at least its marked appointments
  for (const ev of cal.events()) {
    try {
      if (String(ev.summary()).indexOf(mark) >= 0) Cal.delete(ev)
    } catch (e) {}
  }
}

// the marked mails out of every test mailbox (the folder, the import, a probe's) into the parking
// mailbox; no mailbox is deleted
function remove(data) {
  const Mail = Application('Mail')
  const boxes = testBoxes(Mail.mailboxes(), 0, []).filter((b) => b.name() !== ABLAGE)
  if (boxes.some((b) => marked(b, data.marke).length)) {
    const park = localMade(Mail, ABLAGE)
    for (const b of boxes) moveMarked(Mail, b, park, data.marke)
  }
  removeCalendar(Application('Calendar'), data.kalender, data.marke)
}

// Mail's window away again: it stayed behind Brain Agent, and the driver took its button »Antworten«
// for the one of a question in the chat (mac-test, Beta 291: three cases of tiefenrecherche)
function closeMail() {
  try {
    const Mail = Application('Mail')
    if (!Mail.running()) return
    for (const w of Mail.windows()) {
      try { w.close() } catch (e) {}
    }
    Mail.quit()
  } catch (e) {}
}

function create(data, mbox) {
  const Mail = Application('Mail')
  const box = localMade(Mail, data.ordner)
  // first the parked ones: one per subject back into the folder
  const want = data.mails.map((x) => x.betreff)
  const park = localBox(Mail, ABLAGE)
  let back = 0
  if (park) {
    const have = {}
    for (const m of marked(park, data.marke)) {
      const subject = String(m.subject())
      if (want.indexOf(subject) >= 0 && !have[subject]) {
        have[subject] = true
        Mail.move(m, { to: box })
        back++
      }
    }
  }
  for (let i = 0; i < 20 && back && marked(box, data.marke).length < back; i++) delay(0.5)
  const missing = () => {
    const got = marked(box, data.marke).map((m) => String(m.subject()))
    return want.filter((x) => got.indexOf(x) < 0)
  }
  if (missing().length) {
    try {
      Mail.importMailMailbox({ at: Path(mbox) })
    } catch (e) {
      throw new Error('Mail übernimmt die Testmails nicht (import Mail mailbox): ' + e)
    }
    // the newest import box with all marked mails (Mail may name it »ABN-Import 2«)
    let imp = null
    for (let i = 0; i < 60 && !imp; i++) {
      for (const b of testBoxes(Mail.mailboxes(), 0, [])) {
        if (b.name().indexOf(IMPORT) === 0 && marked(b, data.marke).length >= data.mails.length) imp = b
      }
      if (!imp) delay(1)
    }
    if (!imp) throw new Error('Mail hat die Testmails nicht übernommen (kein Ordner ' + IMPORT + ')')
    const need = missing()
    const extra = []
    for (const m of marked(imp, data.marke)) {
      const subject = String(m.subject())
      const i = need.indexOf(subject)
      if (i >= 0) {
        need.splice(i, 1)
        Mail.move(m, { to: box })
      } else {
        extra.push(m)
      }
    }
    if (extra.length) {
      const parkNow = localMade(Mail, ABLAGE)
      for (const m of extra) Mail.move(m, { to: parkNow })
    }
  }
  for (let i = 0; i < 20 && missing().length; i++) delay(0.5)
  for (const m of marked(box, data.marke)) {
    const subject = String(m.subject())
    const spec = data.mails.filter((x) => x.betreff === subject)[0]
    if (spec) m.readStatus = !spec.ungelesen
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
      const left = count(data)
      closeMail()
      return JSON.stringify(Object.assign({ ok: true, aktion: action }, left))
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
