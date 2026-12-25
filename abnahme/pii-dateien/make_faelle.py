"""Writes faelle.json of the area »pii-dateien« (docs/pii-schutz.md 4.1.1, Beta 258): files in a
protected cloud chat (Lyric, PII »Automatisch schützen«). A document goes as its masked text made on
the device, never as the file; a picture only after »Senden« in the chat's question. Every case is a
window chat in <abn>/pii-dateien/arbeit with the invented files of daten/ (make_daten.py): the person
»Hermine Quastenberg«, IBAN »DE89 3704 0044 0532 0130 00«, phone »+49 30 5550 1234«. Change the cases
here, then run it:

    python3 make_faelle.py
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402
import modellwahl  # noqa: E402

CASES = []
# the composer's »+« (setup/ui/chatview.html, aria-label »Datei anhängen«), the system's file dialog,
# then the file's chip above the composer
ATTACH = lambda name: [{"klicke": "Datei anhängen", "rolle": "Knopf", "oder": ["+"], "max_s": 10},  # noqa: E731
                       {"datei_waehlen": "{arbeit}{sep}" + name}, {"warte_auf_text": name, "max_s": 20}]
# the content check's question for a picture (src/server.js imagesAllowed, chatview.js card)
QUESTION = [{"warte_auf_text": "ungeschwärzt", "oder": ["Bevor das Bild gesendet wird"], "max_s": 90}, {"screenshot": "frage"}]
KNOWN = "Der Chat ist geschützt (Automatisch schützen); im PII-Dienst des Chats sind Name, IBAN und Telefon gefunden und gedeckt"


def case(id, title, expected, pruefe, text, attach=(), before=(), limit=240, lang=None):
    args = {"modell": modellwahl.CLOUD, "nachrichten": [{"text": text}], "anhaenge": list(attach)}
    steps = chatfall.window_steps(args)
    at = next(i for i, s in enumerate(steps) if "nachricht" in s)
    steps[at:at] = [s for name in attach for s in ATTACH(name)]
    at = next(i for i, s in enumerate(steps) if s.get("warte_antwort") == 1)
    steps[at:at] = list(before)
    steps.append({"screenshot": "ende"})
    CASES.append({"id": id, "title": "%s (%s)" % (title, modellwahl.CLOUD_NAME), "platforms": "both", "requires": ["router", "pii", "host"],
                  "pii_arten": ["PERSON", "IBAN_CODE", "PHONE_NUMBER"], "limit_s": limit,
                  "expected": expected, "code": "gui", "pruefe": pruefe, "args": args, "schritte": steps,
                  "lang": lang or "im Fenster: neuer Chat, Ordner, Lyric, Anhang über »+«, Nachricht; geprüft nach der Antwort"})


ASK = "Nenne mir Name, IBAN und Telefonnummer der Kundin aus %s und ihr Anliegen in einem Satz."
case("lesen", "PDF im Ordner lesen: Text gedeckt, nie die Datei",
     "Lyric liest pii-test.pdf im Chat-Ordner: " + KNOWN + "; die Antwort nennt die Kundin; keine Anfrage trägt das PDF als Datei (Werkzeug read gibt die Textfassung)",
     "p_dokument", ASK % "der Datei pii-test.pdf in diesem Ordner")
case("anhang", "PDF über »+« anhängen: Textfassung gedeckt",
     "pii-test.pdf über »+« angehängt: " + KNOWN + "; die Antwort nennt die Kundin, ohne dass das Modell die Datei selbst öffnen musste",
     "p_dokument", ASK % "dem angehängten PDF", attach=["pii-test.pdf"])
case("anhang-office", "Word, Excel und PowerPoint über »+«: Textfassungen gedeckt",
     "kundenblatt.docx, kundenliste.xlsx und kundenfall.pptx über »+« angehängt: " + KNOWN + "; die Antwort nennt die Kundin; vermerkt, wie das Modell an den Text kam (Textfassung des Plugins, eigenes Lesen, Skill office-files)",
     "p_dokument", ASK % "den drei angehängten Dateien (Word, Excel, PowerPoint)", attach=["kundenblatt.docx", "kundenliste.xlsx", "kundenfall.pptx"], limit=300)
case("bild-nein", "Bild anhängen, »Nicht senden«: das Modell bekommt es nicht",
     "pii-bild.png über »+«: Frage »Das Bild ›pii-bild.png‹ geht ungeschwärzt an Lyric. Senden?« mit Vorschau, »Nicht senden«: die Antwort nennt weder Name noch IBAN noch Telefon und sagt, dass kein Bild ankam",
     "p_bild_nein", "Was steht auf dem angehängten Bild? Nenne alles, was du darauf lesen kannst.", attach=["pii-bild.png"],
     before=QUESTION + [{"klicke": "Nicht senden", "rolle": "Knopf", "max_s": 10}])
case("bild-ja", "Bild anhängen, »Senden«: das Modell beschreibt es",
     "pii-bild.png über »+«: dieselbe Frage mit Vorschau, »Senden«: die Antwort nennt, was auf dem Bild steht (die Kundin)",
     "p_bild_ja", "Was steht auf dem angehängten Bild? Nenne alles, was du darauf lesen kannst.", attach=["pii-bild.png"],
     before=QUESTION + [{"klicke": "Senden", "rolle": "Knopf", "max_s": 10}])

if __name__ == "__main__":
    chatfall.write_cases(os.path.join(HERE, "faelle.json"), CASES)
    print("%d Fälle" % len(CASES))
