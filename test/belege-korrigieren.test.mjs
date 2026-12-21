// »Korrigieren lassen« in the Belege popover (setup/ui/belege.js): the message it sends into the chat.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import vm from "node:vm"

const src = fs.readFileSync(new URL("../setup/ui/belege.js", import.meta.url), "utf8")
const lib = vm.runInNewContext(src + "\n({ belFixText, belFixFindings })", { window: { addEventListener() {} }, document: {} })

const A1 = { kind: "pruefung", messageID: "msg_1", status: "fertig", aussagen: [
  { text: "Der Gewinn lag bei 1,2 Mio. Euro.", status: "ohne", datei: "/w/alt.docx", stelle: "Absatz 2" },
] }
const A2 = { kind: "pruefung", messageID: "msg_2", status: "fertig", aussagen: [
  { text: "Der Umsatz stieg auf 4,53 Mio. Euro.", status: "widerspruch", quote: { text: "Der Umsatz stieg auf 4,35 Mio. Euro.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 2 } },
  { text: "Verantwortlich ist Lukas Maier.", status: "belegt", quote: { text: "Verantwortlich ist Lukas Maier.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 3 } },
  { text: "Der Bestand wuchs um 12 %.", status: "ohne", datei: "/work/Bericht.docx", stelle: "Abschnitt »Ergebnis«, Absatz 3" },
  { text: "Die Quote liegt bei 7 %.", status: "offen" },
], dateien: [{ file: "/work/planung.xlsx", status: "fertig", befunde: [] }] }

test("Korrigieren: the last answer – findings with status, quote, file and place; the rules; only that answer", () => {
  const text = lib.belFixText([A1, A2], "antwort")
  // the findings: Widerspruch with the source's words, file and page; ohne Beleg with file and place
  assert.match(text, /^Bitte korrigiere die folgenden Stellen deiner letzten Antwort\./)
  assert.match(text, /1\. Widerspruch: »Der Umsatz stieg auf 4,53 Mio\. Euro\.« – in deiner Antwort\n {3}Die Quelle sagt: »Der Umsatz stieg auf 4,35 Mio\. Euro\.« \(\/work\/bericht\.pdf, S\. 2\)/)
  assert.match(text, /2\. Ohne Beleg: »Der Bestand wuchs um 12 %\.« – in der Datei \/work\/Bericht\.docx, Stelle: Abschnitt »Ergebnis«, Absatz 3/)
  // belegt and not checked are no findings; the earlier answer is not part of it
  assert.doesNotMatch(text, /Lukas Maier|7 %|1,2 Mio/)
  // the rules
  assert.match(text, /Widerspruch: Übernimm den Wert aus der genannten Quelle\./)
  assert.match(text, /Ohne Beleg: Prüfe die Aussage selbst an den Quellen dieses Chats\..*Entferne sie nur, wenn sie weder in den Quellen steht/)
  assert.match(text, /Erfinde nie eine Quelle, eine Zahl/)
  assert.match(text, /Ändere nur diese Stellen/)
  assert.match(text, /Überschreibe nie das Original\. Schreibe eine korrigierte Kopie »<Name> \(korrigiert\)\.<Endung>« in denselben Ordner/)
  assert.match(text, /## Änderungen/)
  assert.match(text, /rechne nach/)
  assert.match(text, /Umfang: nur die letzte Antwort und ihre Dateien\./)
  assert.match(text, /Betroffene Dateien:\n- \/work\/Bericht\.docx\n- \/work\/planung\.xlsx/)
  // no internals
  assert.doesNotMatch(text, /Clef|Router|RPC|stuetzt|aussagen/i)
})

test("Korrigieren: all files of the chat – every answer's findings and files", () => {
  const text = lib.belFixText([A1, A2], "chat")
  assert.match(text, /^Bitte korrigiere die folgenden Stellen in diesem Chat\./)
  assert.match(text, /1\. Ohne Beleg: »Der Gewinn lag bei 1,2 Mio\. Euro\.« – in der Datei \/w\/alt\.docx, Stelle: Absatz 2/)
  assert.match(text, /2\. Widerspruch: »Der Umsatz stieg auf 4,53/)
  assert.match(text, /Umfang: alle Dateien dieses Chats/)
  assert.match(text, /- \/w\/alt\.docx\n- \/work\/Bericht\.docx\n- \/work\/planung\.xlsx/)
})

test("Korrigieren: nothing to correct → no message; findings only from a check that ran; long lists cut", () => {
  assert.equal(lib.belFixText([{ ...A2, aussagen: A2.aussagen.filter((a) => a.status === "belegt") }], "antwort"), "")
  assert.equal(lib.belFixText([], "antwort"), "")
  assert.equal(lib.belFixFindings({ ...A2, status: "nicht-geprueft" }).length, 0)
  assert.equal(lib.belFixFindings(A2).length, 2)
  const many = { ...A2, aussagen: Array.from({ length: 45 }, (_, i) => ({ text: "Wert " + i + " ist " + "x".repeat(600), status: "ohne" })) }
  const text = lib.belFixText([many], "antwort")
  assert.match(text, /40\. Ohne Beleg/)
  assert.doesNotMatch(text, /41\. Ohne Beleg/)
  assert.match(text, /… und 5 weitere Stellen derselben Art\./)
  assert.ok(!text.includes("x".repeat(500)), "each sentence cut")
})
