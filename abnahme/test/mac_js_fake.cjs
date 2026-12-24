// mac.js against a stand-in of Apple Mail and Calendar as macOS 27 scripts them for Brain Setup
// (mac-test, beta 119): »delete« of a mailbox fails with -10000, »delete« of a message changes
// nothing, a calendar goes only by Cal.calendars.byName(name). Called by test_mail_kalender.py:
//   node mac_js_fake.cjs <mac.js> <testdaten.json> <scenario>
// Prints one JSON line: the answers of mac.js and what the stand-in saw.
const fs = require('fs')
const vm = require('vm')

const [macJs, dataFile, scenario] = process.argv.slice(2)
const data = JSON.parse(fs.readFileSync(dataFile, 'utf8'))
const seen = { imports: 0, mailboxDeletes: 0, calendarDeletes: 0, windowsClosed: 0, quits: 0 }

function aeError() { return new Error('Fehler in der AppleEvent-Routine.') }

function message(subject, read) {
  const m = { box: null, read: !!read }
  m.subject = () => subject
  Object.defineProperty(m, 'readStatus', {
    get: () => () => m.read,
    set: (v) => { m.read = !!v },
  })
  return m
}

function mailbox(name, parent) {
  const b = { name: () => name, account: () => null, items: [], subs: [], parent: parent || null }
  b.messages = () => b.items.slice()
  b.mailboxes = () => b.subs.slice()
  return b
}

const top = []
function add(name, subjects) {
  const b = mailbox(name)
  for (const s of subjects || []) { const m = message(s, true); m.box = b; b.items.push(m) }
  top.push(b)
  return b
}

const Mail = {
  running: () => true,
  // one window that closes, one behind a sheet that refuses
  windows: () => [{ close: () => { seen.windowsClosed++ } }, { close: () => { throw aeError() } }],
  quit: () => { seen.quits++ },
  mailboxes: () => top.slice(),
  make: ({ withProperties }) => { add(withProperties.name) },
  delete: (x) => {
    if (x && x.subs) { seen.mailboxDeletes++; throw aeError() }
    // a message: no error, nothing happens
  },
  move: (m, { to }) => {
    m.box.items.splice(m.box.items.indexOf(m), 1)
    m.box = to
    to.items.push(m)
  },
  importMailMailbox: () => {
    seen.imports++
    let parent = top.filter((b) => b.name() === 'Importiert')[0]
    if (!parent) parent = add('Importiert')
    const n = parent.subs.length
    const imp = mailbox(n ? 'ABN-Import ' + (n + 1) : 'ABN-Import', parent)
    for (const x of data.mails) { const m = message(x.betreff, true); m.box = imp; imp.items.push(m) }
    parent.subs.push(imp)
  },
}

const calendars = []
function calendar(name) {
  const c = { name: () => name, list: [] }
  c.events = () => c.list.slice()
  c.events.push = (ev) => c.list.push(ev)
  return c
}
const calendarList = {
  whose: ({ name }) => () => calendars.filter((c) => c.name() === name),
  byName: (name) => ({ byName: name }),
  push: (c) => calendars.push(calendar(c.props.name)),
}
const Cal = {
  calendars: calendarList,
  make: ({ withProperties }) => calendars.push(calendar(withProperties.name)),
  Calendar: (props) => ({ props }),
  Event: (props) => ({ summary: () => props.summary, props }),
  delete: (x) => {
    if (x && x.byName) {
      seen.calendarDeletes++
      const i = calendars.findIndex((c) => c.name() === x.byName)
      if (i >= 0) calendars.splice(i, 1)
      return
    }
    throw aeError() // an element from whose()
  },
}

const context = {
  ObjC: { import: () => {} },
  $: {
    NSString: { stringWithContentsOfFileEncodingError: (p) => ({ isNil: () => false, js: fs.readFileSync(p, 'utf8') }) },
    NSUTF8StringEncoding: 4,
  },
  Path: (p) => p,
  delay: () => {},
  Application: (name) => (name === 'Mail' ? Mail : Cal),
  JSON,
}
vm.createContext(context)
vm.runInContext(fs.readFileSync(macJs, 'utf8'), context)
const run = (action) => JSON.parse(context.run([action, dataFile, '/tmp/ABN-Import.mbox']))

const out = {}
if (scenario === 'leftovers') {
  // what beta 117 left on mac-test: the folder with two of the mails, a probe mailbox with two,
  // the empty import, and a probe calendar
  const subjects = data.mails.map((x) => x.betreff)
  add('Brain-Abnahme', subjects.slice(0, 2))
  add('Brain-Abnahme-Probe', subjects.slice(2))
  const parent = add('Importiert')
  parent.subs.push(mailbox('ABN-Import', parent))
}
out.anlegen = run('anlegen')
out.entfernen = run('entfernen')
out.nochmal = run('anlegen')
out.wieder_entfernen = run('entfernen')
out.seen = seen
out.ablage = (top.filter((b) => b.name() === 'Brain-Abnahme-Ablage')[0] || { items: [] }).items.length
out.kalender = calendars.length
console.log(JSON.stringify(out))
