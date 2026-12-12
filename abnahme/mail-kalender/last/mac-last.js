// Load data for the brain-mail measurement in Apple Mail and Calendar (JXA), run by an instance of
// Brain Setup (messen.py mac …, faelle.via_brain_setup), so macOS's access is Brain Setup's, as for
// brain-mail. Touches only: the local mailbox »Brain-Last« (On My Mac, in no account), Mail's import
// of »Brain-Last-Import.mbox« (lands in »Importiert/Brain-Last-Import«) and the calendar »Brain-Last«.
// Nothing else is read; no message text leaves Mail (counts only).
//
//   status                     counts of the mailbox, the import box and the calendar
//   import <folder.mbox>       Mail imports the mbox (Mail works on it in the background)
//   kennung                    Mail's number of one message of »Brain-Last« (messen.py --lesen-id)
//   verschieben                all messages of the import box into »Brain-Last« (one Apple event)
//   kalender <termine.tsv>     the appointments and series into the calendar »Brain-Last« (EventKit:
//                              one save per event, committed in blocks – no dialog as an .ics import
//                              has, and far fewer Apple events than Calendar's AppleScript)
//
// Names never match the acceptance's (mac.js: »Brain-Abnahme«, »ABN-Import…«, »Brain-Abnahme-Ablage«).
ObjC.import('Foundation')
ObjC.import('EventKit')

const BOX = 'Brain-Last'
const IMPORT = 'Brain-Last-Import'
const CAL = 'Brain-Last'

function isLocal(box) {
  try {
    const a = box.account()
    return a === null || a === undefined
  } catch (e) {
    return true
  }
}

function find(list, test, depth) {
  if (depth > 3) return null
  for (const b of list) {
    try {
      if (test(b)) return b
      const hit = find(b.mailboxes(), test, depth + 1)
      if (hit) return hit
    } catch (e) {}
  }
  return null
}

function topLocal(Mail, name) {
  for (const b of Mail.mailboxes()) {
    try {
      if (b.name() === name && isLocal(b)) return b
    } catch (e) {}
  }
  return null
}

function importBox(Mail) {
  return find(Mail.mailboxes(), (b) => isLocal(b) && b.name().indexOf(IMPORT) === 0, 0)
}

function store() {
  const s = $.EKEventStore.alloc.init
  const st = Number($.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent))
  if (st !== 3) throw new Error('Kalender nicht erlaubt (Status ' + st + ')')
  return s
}

function calendar(s) {
  const cals = s.calendarsForEntityType($.EKEntityTypeEvent)
  for (let i = 0; i < cals.count; i++) {
    const c = cals.objectAtIndex(i)
    if (c.title.js === CAL) return c
  }
  return null
}

function eventCount(s, cal) {
  if (!cal) return 0
  const from = $.NSDate.dateWithTimeIntervalSince1970(new Date(2026, 5, 1).getTime() / 1000)
  const to = $.NSDate.dateWithTimeIntervalSince1970(new Date(2027, 6, 1).getTime() / 1000)
  const pred = s.predicateForEventsWithStartDateEndDateCalendars(from, to, $([cal]))
  return s.eventsMatchingPredicate(pred).count
}

function status() {
  const Mail = Application('Mail')
  const box = topLocal(Mail, BOX)
  const imp = importBox(Mail)
  const s = store()
  const cal = calendar(s)
  return { ordner: !!box, mails: box ? box.messages.length : 0, import: imp ? imp.name() : null,
    import_mails: imp ? imp.messages.length : 0, kalender: !!cal, termine_vorkommen: eventCount(s, cal) }
}

function at(text) {
  const [d, t] = text.split('T')
  const [y, mo, da] = d.split('-').map(Number)
  const [h, mi, se] = t.split(':').map(Number)
  return $.NSDate.dateWithTimeIntervalSince1970(new Date(y, mo - 1, da, h, mi, se || 0).getTime() / 1000)
}

function unesc(s) {
  return s.replace(/\\n/g, '\n').replace(/\\\\/g, '\\')
}

function makeCalendar(s) {
  let cal = calendar(s)
  if (cal) return cal
  cal = $.EKCalendar.calendarForEntityTypeEventStore($.EKEntityTypeEvent, s)
  cal.title = CAL
  let src = null
  const sources = s.sources
  for (let i = 0; i < sources.count; i++) {
    if (Number(sources.objectAtIndex(i).sourceType) === 0) src = sources.objectAtIndex(i) // EKSourceTypeLocal
  }
  if (!src) src = s.defaultCalendarForNewEvents.source
  cal.source = src
  const err = Ref()
  if (!s.saveCalendarCommitError(cal, true, err)) throw new Error('Kalender nicht angelegt: ' + ObjC.unwrap(err[0]))
  return calendar(s)
}

function fillCalendar(file) {
  const s = store()
  const cal = makeCalendar(s)
  if (eventCount(s, cal) > 0) return { ok: true, uebersprungen: 'Kalender hat schon Termine', termine_vorkommen: eventCount(s, cal) }
  const text = $.NSString.stringWithContentsOfFileEncodingError(file, $.NSUTF8StringEncoding, null).js
  const freq = { tag: 0, woche: 1, monat: 2, jahr: 3 }
  let made = 0
  const t0 = Date.now()
  for (const line of text.split('\n')) {
    if (!line) continue
    // art, nr, beginn, ende, ganztags, betreff, ort, frequenz, intervall, anzahl
    const p = line.split('\t')
    const e = $.EKEvent.eventWithEventStore(s)
    e.calendar = cal
    e.title = unesc(p[5])
    e.location = unesc(p[6])
    e.startDate = at(p[2])
    e.endDate = at(p[3])
    if (p[4] === '1') e.allDay = true
    if (p[0] === 'S') {
      const n = Number(p[9])
      const end = n > 0 ? $.EKRecurrenceEnd.recurrenceEndWithOccurrenceCount(n) : $()
      e.addRecurrenceRule($.EKRecurrenceRule.alloc.initRecurrenceWithFrequencyIntervalEnd(freq[p[7]], Math.max(1, Number(p[8])), end))
    }
    const err = Ref()
    if (!s.saveEventSpanCommitError(e, 0, false, err)) throw new Error('Termin ' + p[1] + ' nicht gespeichert')
    made++
    if (made % 250 === 0) s.commit(null)
  }
  s.commit(null)
  return { ok: true, angelegt: made, s: Math.round((Date.now() - t0) / 1000), termine_vorkommen: eventCount(s, cal) }
}

function run(argv) {
  try {
    const action = argv[0]
    if (action === 'status') return JSON.stringify(Object.assign({ ok: true }, status()))
    if (action === 'import') {
      const Mail = Application('Mail')
      if (importBox(Mail)) return JSON.stringify(Object.assign({ ok: true, hinweis: 'Import schon da' }, status()))
      Mail.importMailMailbox({ at: Path(argv[1]) })
      return JSON.stringify(Object.assign({ ok: true }, status()))
    }
    if (action === 'verschieben') {
      const Mail = Application('Mail')
      const imp = importBox(Mail)
      if (!imp) throw new Error('kein Import ' + IMPORT)
      let box = topLocal(Mail, BOX)
      if (!box) {
        Mail.make({ new: 'mailbox', withProperties: { name: BOX } })
        box = topLocal(Mail, BOX)
      }
      const t0 = Date.now()
      try {
        Mail.move(imp.messages, { to: box })
      } catch (e) {
        return JSON.stringify(Object.assign({ ok: false, fehler: String(e), s: Math.round((Date.now() - t0) / 1000) }, status()))
      }
      return JSON.stringify(Object.assign({ ok: true, s: Math.round((Date.now() - t0) / 1000) }, status()))
    }
    if (action === 'kennung') {
      // Mail's number of one message of »Brain-Last« (for »mail lesen« when no search gets through)
      const box = topLocal(Application('Mail'), BOX)
      if (!box) throw new Error('kein Postfach ' + BOX)
      return JSON.stringify({ ok: true, id: box.messages[0].id() })
    }
    if (action === 'kalender') return JSON.stringify(fillCalendar(argv[1]))
    throw new Error('status, import, verschieben oder kalender')
  } catch (e) {
    return JSON.stringify({ ok: false, fehler: String(e) })
  }
}
