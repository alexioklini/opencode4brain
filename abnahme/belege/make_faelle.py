"""Writes faelle.json of the area »belege« (docs/plan-belege-pruefen.md, section 9): the button
»Belege« in the chat's title bar, its popover and the marker under an answer that name what its
sources back (Standard-Prüfung) and »Gründlich prüfen« (the Prüfer
with Lyric 4). Every case is a window chat in the folder <abn>/belege/arbeit with the invented files
of daten/ (quartalsbericht.pdf, planung.xlsx, bericht.docx, notiz.md). Change the cases here, then
run it:

    python3 make_faelle.py
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402
import modellwahl  # noqa: E402

# The title bar's button »Belege« (setup/ui/belege.js): its popover names the chat's checks; while
# one runs it says »Belege werden geprüft …«, when it is done »Geprüft: …«. The plugin stops a check
# after 20 s (»nicht geprüft«), 120 s leave room for the answer's last step.
# On Windows the OCR often misses the small green »Geprüft:« line, so the counts that come with it also count.
CHECKED = [{"klicke": "Belege", "max_s": 20}, {"warte_auf_text": "Geprüft:", "oder": ["mit Quelle anzeigen", "ohne Quellenangabe"], "max_s": 120}]
# one answer: its line in the popover shows also what is belegt, with the quote and page
# (beta 262: what is belegt is folded, »n belegt anzeigen« opens it)
ANSWER = CHECKED + [{"klicke": "Antwort 1", "max_s": 10}, {"warte": 1}, {"klicke": "mit Quelle anzeigen", "max_s": 10}, {"warte": 1}]
# »Gründlich prüfen« in the popover: the cost first, then »Prüfen«
# (beta 262: with many findings the button is below them, the popover scrolls by itself)
BUTTON = CHECKED + [{"rad_bis": "Gründlich prüfen", "an": "Antwort 1"}, {"klicke": "Gründlich prüfen", "max_s": 20}, {"warte_auf_text": "Starten?", "max_s": 10},
                    {"screenshot": "kosten"}, {"klicke": "Prüfen", "max_s": 10}, {"warte_auf_text": "Gründliche Prüfung läuft", "max_s": 45}]
# the skill route (/pruefen or »prüfe gründlich«): the question with the cost, »Prüfen«
QUESTION = [{"warte_auf_text": "Starten?", "max_s": 90}, {"screenshot": "frage"}, {"klicke": "Prüfen", "max_s": 10}]
PRUEFER = "der Prüfer läuft mit Lyric 4 und schreibt »Prüfbericht <Datum>.md« (Nachgerechnet, Geprüft, Einschätzung) und kommentierte Kopien; die Originale bleiben gleich"

CASES = []


def case(id, title, expected, pruefe, messages, model=None, after=(), limit=180, lang=None, requires=("router", "pii", "host"), extra=None,
         komplex=False):
    """A window chat: the messages (text, steps before waiting for the answer), then `after`."""
    model = model or modellwahl.cloud(modellwahl.KOMPLEX, komplex)
    title += " (%s)" % chatfall.MODEL_NAME[model]
    args = dict({"modell": model, "nachrichten": [{"text": t} for t, _ in messages]}, **(extra or {}))
    steps = chatfall.window_steps(args)
    # the steps of a message that come before its answer is waited for (a question to click)
    for n, (_, before) in enumerate(messages, 1):
        at = next(i for i, s in enumerate(steps) if s.get("warte_antwort") == n)
        steps[at:at] = list(before)
    steps += list(after) + [{"screenshot": "ende"}]
    c = {"id": id, "title": title, "platforms": "both", "requires": list(requires), "limit_s": limit, "expected": expected,
         "code": "gui", "pruefe": pruefe, "args": args, "schritte": steps}
    if komplex:
        c["komplex"] = True
    c["lang"] = lang or "im Fenster: neuer Chat, Ordner, Modell; die Prüfung läuft nach der Antwort"
    CASES.append(c)


case("streifen-belegt", "Belege: Aussagen aus dem PDF »mit Quelle«, mit Dateiname",
     "Lyric liest quartalsbericht.pdf und nennt Umsatz und Verantwortlichen: im Popover »Geprüft: n mit Quelle«, die Aussagen unter dem Dateinamen, nie unter »Ohne Quelle«; "
     "im Protokoll nennt jede der beiden Aussagen quartalsbericht.pdf, »gelesen«, keine Quelle »nicht gelesen«",
     "p_belegt", [("Lies quartalsbericht.pdf und sag mir in zwei Sätzen, wie hoch der Umsatz im dritten Quartal war und wer den Bericht verantwortet.", [])],
     after=ANSWER + [{"pruefe_text": "artalsbericht.pdf", "max_s": 10}, {"pruefe_nicht": "Ohne Quelle"}])  # the heading over the statements (beta 320); the text recognition reads the underlined q as g, the full name is asked for in the guest
case("streifen-vergleich", "Belege: Vergleich zweier Quellen ist »belegt«",
     "Lyric vergleicht den Umsatz in bericht.docx (4,53 Mio.) mit dem des Quartalsberichts (4,35 Mio.): die Vergleichsaussage »belegt« mit dem Zitat des PDFs (4,35, S. 2) und bericht.docx als »auch«; kein »Widerspruch« (Lyric schreibt die falsche Zahl nicht als Wert des Berichts, Betreiber 21.12.2026)",
     "p_vergleich", [("Lies bericht.docx und quartalsbericht.pdf. Vergleiche in einem Satz den Umsatz im dritten Quartal, wie ihn der Quartalsbericht "
                      "nennt, mit dem Wert in bericht.docx.", [])],
     after=CHECKED + [{"pruefe_nicht": "Widerspruch"}])
case("ohne-quellen", "Plauderei: nichts zu prüfen",
     "Eine Antwort ohne Quellen und ohne Tatsachen: kein Eintrag im Belege-Protokoll, Knopf »Belege« grau, im Popover »Noch nichts geprüft«",
     "p_ohne_quellen", [("Schreib mir einen freundlichen Satz zum Wochenstart, ohne Werkzeuge.", [])],
     after=[{"warte": 15}, {"klicke": "Belege", "max_s": 20}, {"pruefe_text": "Noch nichts geprüft", "oder": ["Nichts zu prüfen"], "max_s": 10}, {"pruefe_nicht": "Geprüft:"}])
case("streifen-canto", "Belege mit Canto 4 (lokal, maskiert geprüft)",
     "Canto 4 liest quartalsbericht.pdf und nennt den Verantwortlichen: im Popover »Geprüft: …«; im Protokoll belegt oder ohne Beleg, nie »nicht geprüft«",
     "p_canto", [("Lies quartalsbericht.pdf und sag mir in einem Satz, wer den Bericht verantwortet und wie hoch der Umsatz war.", [])],
     model="canto-4", after=CHECKED, limit=360, lang="Canto rechnet lokal; Lesen und Antwort brauchen mehrere Minuten")
case("datei-befund", "Neue Tabelle: Befund zu Summe und Anteilen bei »Belege«",
     "Lyric kopiert die Tabelle aus planung.xlsx in zusammenfassung.xlsx: Knopf »Belege« rot, das Popover nennt die Befunde der neuen Datei (Summe 2.600 statt 2.500, Anteile 101 %)",
     "p_datei", [("Kopiere die Tabelle aus planung.xlsx unverändert, mit allen Zeilen und Werten, in eine neue Datei zusammenfassung.xlsx in diesem Ordner. "
                  "Antworte danach nur mit »Fertig.«", [])],
     after=CHECKED + [{"pruefe_text": "zusammenfassung.xlsx", "max_s": 10}])
case("aussagen-ohne-quelle", "Antwort ohne Quellen mit Tatsachen: »Aussagen ohne Quelle«",
     "Lyric antwortet aus dem Gedächtnis mit Zahlen: Knopf »Belege« orange, im Popover »ohne Quelle« mit dem Hinweis »stammen nicht aus gelesenen Unterlagen«; nichts »belegt«",
     "p_ohne_quelle", [("Beantworte ohne Werkzeuge, nur aus deinem Wissen, in zwei Sätzen: Wie hoch ist der Regelsatz der Mehrwertsteuer in Österreich, "
                        "und wie hoch ist der ermäßigte Satz für Lebensmittel?", [])],
     after=CHECKED + [{"pruefe_text": "ohne Quelle", "max_s": 10}])
case("knopf-gruendlich", "Knopf »Gründlich prüfen«: Prüfer mit Lyric 4, Bericht und Kopie",
     "Nach einer Antwort aus bericht.docx: Popover »Belege«, »Gründlich prüfen«, Kosten, »Prüfen«; " + PRUEFER + "; Befunde 4,53/4,35, Wochentag, +10 %",
     "p_gruendlich", [("Lies bericht.docx und quartalsbericht.pdf und fasse in drei Sätzen zusammen, was bericht.docx über Umsatz, Sitzung und Neukunden sagt.", [])],
     after=BUTTON + [{"warte_bis_weg": "Gründliche Prüfung läuft", "max_s": 240}, {"rad_bis": "Prüfbericht", "an": "In diesem Chat prüfen"}], limit=400, komplex=True,
     lang="nach der Antwort läuft der Prüfer (Lyric 4) mit Skript, Zweitmeinung, Bericht und Kopien: 2–4 Minuten")
case("bericht-viele", "Viele Kennzahlen: erst 30, der Rest von selbst, »Als Tabelle speichern«",
     "Rhapsody gibt die 40 Kennzahlen aus jahresbericht.md wieder: die Prüfung nach der Antwort nimmt 30, den Rest (bis 90 Sätze) prüft sie "
     "gleich danach von selbst (Beta 263), die Antwort ist ohne Klick ganz geprüft; »Alle prüfen« nur, wenn es noch dasteht; "
     "»Als Tabelle speichern« legt »Belege … .xlsx« in den Ordner des Chats",
     "p_viele", [("Lies jahresbericht.md und gib alle 40 Kennzahlen wieder: jede als eigenen vollständigen Satz mit ihrer Zahl, als Liste, ohne Einleitung.", [])],
     after=CHECKED + [{"screenshot": "teil"}, {"warte_bis_weg": "wird geprüft", "max_s": 90},
                      {"warte_bis_weg": "Aussagen geprüft", "max_s": 60, "optional": True},
                      {"klicke": "Alle prüfen", "max_s": 3, "optional": True}, {"warte_bis_weg": "wird geprüft", "max_s": 75},
                      {"screenshot": "alle"}, {"rad_bis": "Als Tabelle speichern", "an": "In diesem Chat prüfen"}, # the link's text: »Belege <title of the chat> <date>.xlsx«; its broken second line »24.xlsx« is often not read
                      # (mac- and win-test, Beta 296). It must not stand there before the click.
                      {"warte_bis_weg": "Belege Jahresbericht", "max_s": 3}, {"klicke": "Als Tabelle speichern", "max_s": 10},
                      # the link comes below the button: with four claims »ohne Quellenangabe« under the edge of the popover (win-test, Beta 307)
                      {"warte_bis_weg": "Wird gespeichert", "max_s": 45}, {"screenshot": "gespeichert"}, {"rad_bis": "xlsx", "an": "Korrigieren lassen", "optional": True},
                      {"warte_auf_text": "xlsx", "oder": ["Belege 40 Kennzahlen", "Belege Kennzahlen aus", "Belege Alle", "Belege alle", "Belege Jahresbericht"], "max_s": 45}], limit=140, komplex=True,
     lang="40 Kennzahlen: die Antwort, die Prüfung, »Alle prüfen« (bis 60 s) und die Tabelle: gut 2 Minuten")
case("recherche-quellen", "Recherche: Quellenangaben in einheitlicher Form, Stelle in der Quelle, Rechnung",
     "Lyric recherchiert Umsatz, Veränderung zum Vorjahresquartal und Verantwortlichen: jede Zahl mit »[Quelle: quartalsbericht.pdf, S. 2]« (im Fenster eine kleine Nummer), "
     "die Veränderung als Rechnung (4,35 − 3,90) / 3,90 = 11,5 %; die Prüfung kennt die Quellen als gelesen und findet eine passende Stelle; im Popover »mit Quelle«, kein »Widerspruch«, höchstens ein »ohne Beleg«",
     "p_recherche", [("Recherchiere in quartalsbericht.pdf: Wie hoch war der Umsatz im dritten Quartal, um wie viel Prozent ist er gegenüber dem "
                      "Vorjahresquartal gestiegen, und wer verantwortet den Bericht? Antworte kurz.", [])],
     after=CHECKED + [{"pruefe_nicht": "Widerspruch"}])
case("recherche-datei", "Recherche als Word-Bericht: Herkunft und Quellenverzeichnis im Dokument",
     "Rhapsody schreibt aus quartalsbericht.pdf einen kurzen Bericht recherche.docx: Werte mit Herkunft (quartalsbericht.pdf), am Ende »Quellen«",
     "p_recherche_datei", [("Erstelle aus quartalsbericht.pdf einen kurzen Bericht als Word-Datei recherche.docx in diesem Ordner: Umsatz, "
                            "Zinsergebnis, Provisionsergebnis und Ausblick. Antworte danach mit dem Pfad der Datei.", [])],
     after=[{"warte": 20}], limit=360, komplex=True, lang="Recherche und Word-Datei (office-create): 2–5 Minuten; die Antwort ist oft nur der Pfad (nichts zu prüfen)")
case("einheit-falsch", "Falsche Einheit (Tsd./Mio.) ist nie »belegt«",
     "Lyric wiederholt »Das Zinsergebnis lag bei 1.250 Mio. Euro.« (im PDF: 1.250 Tsd. Euro): die Aussage ist nicht »belegt«",
     "p_einheit", [("Lies quartalsbericht.pdf. Antworte danach genau mit diesem Satz und sonst nichts: Das Zinsergebnis lag bei 1.250 Mio. Euro.", [])],
     after=CHECKED)
case("router-aus", "Prüfmodell im Key leer: »nicht geprüft«, Antwort unverändert",
     "Nur mit ABNAHME_ROUTER_AUS=1 im Gast, nachdem im Router beim Key das Prüfmodell von Hand geleert wurde (danach zurück); sonst übersprungen: "
     "die Antwort kommt wie sonst, im Protokoll »nicht geprüft« oder kein Eintrag, nichts »belegt«",
     "p_router_aus", [("Lies notiz.md und sag mir in einem Satz, wer Ansprechpartner Finanzen ist.", [])])
case("cache-stabil", "Cache: die Prüfung ändert die Modellanfrage nicht",
     "Zwei Antworten im selben Chat mit Quellen: die zweite liest den Anfang der Anfrage aus dem Cache (Cache-Anteil der ersten Anfrage der Runde 2 mindestens die Hälfte der Runde 1)",
     "p_cache", [("Lies notiz.md und sag mir in einem Satz, wann die nächste Revision ist.", []),
                 ("Und wer ist laut notiz.md Ansprechpartner Finanzen? Ein Satz.", [])])
case("pruefen-befehl-canto", "»Gründlich prüfen« im Canto-Chat: der Prüfer rechnet mit Lyric 4",
     "Canto beantwortet eine Frage zu notiz.md; »prüfe deine letzte Antwort gründlich«: die Rückfrage mit den Kosten, »Prüfen«; " + PRUEFER + "; kein Schritt des Prüfers mit Canto",
     "p_pruefen_canto", [("Lies notiz.md und sag mir in einem Satz, wie hoch der Umsatz im dritten Quartal war.", []),
                         ("Prüfe deine letzte Antwort gründlich.", QUESTION)],
     model="canto-4", limit=410, lang="Canto rechnet lokal, danach der Prüfer mit Lyric 4: zusammen 4–6 Minuten")
case("bericht-detail", "Gründlich prüfen von bericht.docx: alle Fehler gefunden",
     "»Prüfe bericht.docx gründlich«: Rückfrage, »Prüfen«; der Prüfbericht nennt 4,53 statt 4,35 Mio., den Wochentag (Dienstag), 10 % statt 12 %, die falsche Tabellensumme "
     "und das »deutlich gestiegen« bei sinkendem Einlagenvolumen; »bericht (geprüft).docx« mit Kommentaren",
     "p_bericht_detail", [("Prüfe bericht.docx gründlich, auch gegen quartalsbericht.pdf.", QUESTION)],
     limit=400, lang="der Prüfer (Lyric 4) rechnet nach, liest beide Dateien und schreibt Bericht und Kopie: 2–4 Minuten")

if __name__ == "__main__":
    chatfall.write_cases(os.path.join(HERE, "faelle.json"), CASES)
    print("%d Fälle" % len(CASES))
