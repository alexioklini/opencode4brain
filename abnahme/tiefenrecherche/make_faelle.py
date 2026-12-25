"""Writes faelle.json of the area »tiefenrecherche« (docs/plan-tiefenrecherche-gremium.md, Beta 281):
the skills tiefenrecherche and gremium on request, the cost card (question »Tiefenrecherche« /
»Expertengremium«), the hidden helpers »rechercheur« and »gremium-<model>« with their »Budget: … €«,
the views (brain-ansicht) and the button »Unter-Agenten« in the chat's title bar. Every chat case
is a window chat in the folder <abn>/tiefenrecherche/arbeit with the invented files of daten/
(quartalsbericht.pdf, bericht.docx, notiz.md); the questions say »nur aus den Unterlagen im Ordner,
ohne Web«. Change the cases here, then run it:

    python3 make_faelle.py
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402
import modellwahl  # noqa: E402

# The cost card is a question of the chat (the window's form card): the option is ticked, then
# »Antworten«. It comes after the model planned the Teilfragen and ran tiefe.py kosten (up to 2 min);
# it is answered before the turn is waited for (the guest stops a question open longer than 30 s).
# Waited for is the card's button »Überspringen«, not its options: the model writes »Abbrechen« and
# »Kompakt« in its thoughts before the card is there (win-test 291: clicked in the text, no option ticked).
# the option is the last match: the model may repeat it in the question (mac-test 282: »Kosten: Starten: etwa …«)
# »Starten« alone also hit the option Abbrechen's description »Kein Gremium starten« (mac/win-test 282):
# the label with its separator; the window shows »•« (both VMs)
OPTION = {"Starten": {"klicke": "Starten •", "oder": ["Starten ·", "Starten -"]}}


def card(text, option):
    return [{"warte_auf_text": text, "max_s": 150}, {"screenshot": "kostenkarte"},
            dict({"klicke": option, "letztes": True, "max_s": 10}, **OPTION.get(option, {})), {"warte": 1}, {"klicke": "Antworten", "max_s": 10}]


TIEFE = "Was sagen quartalsbericht.pdf und bericht.docx zu Umsatz, Zinsergebnis und Ausblick? Nur aus den Unterlagen im Ordner, ohne Web."
GREMIUM = ("Soll die Bank laut bericht.docx und quartalsbericht.pdf das Neukundengeschäft 2027 ausbauen? "
           "Kernpunkte: Ausbau ja/nein, Risiko vertretbar. Nur aus den Unterlagen im Ordner, ohne Web.")
KOMPAKT = card("Überspringen", "Kompakt")
# the view in the answer: its title bar and sections (tiefe.py view_recherche / view_gremium)
# the view lies above the visible end of the chat; a click into the answer takes the focus from the
# input field (mac: Home/PageDown went there), then scrolle_zu (mac/win-test 282)
# the model may go on writing after its answer (it mends its view): the page moves then, and the click met the
# link »bericht.docx« instead, Word opened and kept the file (win-test, Beta 304)
IDLE = {"warte_bis_weg": "Arbeitet", "max_s": 120}
# only where to click: win-test's text recognition left the heading »Quellen« out for 20 s (Beta 304, 305); the
# answer's last line is the offer »Auf Wunsch …« (skill)
VIEW_TIEFE = [IDLE, {"klicke": "Quellen", "letztes": True, "wort": True, "oder": ["Auf Wunsch"], "max_s": 20}, {"warte": 1}, {"scrolle_zu": "Kurzfassung", "max_s": 20},
              {"screenshot": "ansicht-oben"}, {"scrolle_zu": "Teilfragen", "max_s": 20}, {"screenshot": "teilfragen"},
              {"scrolle_zu": "Quellen", "max_s": 20}]
# »Empfehlung« is also in the text between; »Einzelmeinungen« is only in the view
# a click into a sentence »Belege« underlined opens its popover over the view (»Stärkster Einwand«, win-test, Beta 308):
# that one last, first the plain lines of the sources
VIEW_GREMIUM = [IDLE, {"klicke": "Quellen", "letztes": True, "wort": True, "oder": ["Auf Wunsch", "Bericht an den Vorstand", "Stärkster Einwand"], "max_s": 20}, {"warte": 1}, {"scrolle_zu": "Empfehlung", "max_s": 20},
                {"screenshot": "ansicht-oben"}, {"scrolle_zu": "Einzelmeinungen", "max_s": 20}, {"screenshot": "ansicht-unten"}]


def own_message(command):
    """The person's own message at the top of the chat, then the chat left and opened again: it shows what
    was typed, never the marker for the model (win-test, Beta 307: »<!-- opencode4brain: tiefe -->«). The
    way there is optional (text recognition), the marker is not."""
    look = [{"scrolle_zu": command, "max_s": 25, "optional": True}, {"pruefe_nicht": "opencode4brain"}]
    return look + [{"screenshot": "eigene-nachricht"}, {"klicke": "Neuer Chat", "linkes": True}, {"warte": 5},
                   {"klicke": "arbeit", "linkes": True, "wort": True, "max_s": 10}, {"warte": 5},
                   {"klicke": "Quellen", "letztes": True, "wort": True, "oder": ["Stärkster Einwand", "Auf Wunsch"], "max_s": 10, "optional": True}] + look + [{"screenshot": "eigene-nachricht-wieder-offen"}]


# the button in the title bar shows once the chat has had an Unter-Agent (setup/ui/unteragenten.js)
BUTTON = [{"warte_auf_text": "Unter-Agenten", "max_s": 30}]
# as the manifest has them: »Auf Anfrage« (ask) – the window's /tiefenrecherche and /gremium switch the
# skill on for the chat and start the plugin's command (chatview.js CV_COMMANDS, src/tiefe.js permit)
LEVELS = {"stufen": {"tiefenrecherche": "ask", "gremium": "ask"}}
LONG = "Kostenkarte, Rechercheur bzw. Gremium und Ansicht: 3–6 Minuten"

CASES = [{"id": "vor-tiefe", "title": "Voraussetzung: Skills Tiefenrecherche und Expertengremium, Rechercheur, Gremium, Befehle",
          "platforms": "both", "requires": [], "limit_s": 60,
          "modell_fest": "prüft die eingerichteten Experten und die Kostenkarte für einen Chat mit Rhapsody; fragt kein Modell",
          "expected": "Skills tiefenrecherche (mit scripts/tiefe.py) und gremium im Ordner skills der Konfiguration, nicht aus; Agenten rechercheur.md und "
                      "mindestens zwei gremium-*.md außer dem Chatmodell, Befehle tiefenrecherche.md und gremium.md, alle mit »<!-- opencode4brain: tiefe -->«; "
                      "die Modelle der Experten in opencode.json, kein Modell »epos-5.3-moa«; tiefe.py nennt Kompakt, Ausführlich und »Starten« mit »Budget:«",
          "code": "c_vor"}]


def case(id, title, expected, pruefe, messages, after=(), limit=420, lang=LONG, requires=("router", "pii", "host"), komplex=False, **more):
    """A window chat: the messages (text, steps before waiting for the answer), then `after`."""
    model = modellwahl.cloud(modellwahl.KOMPLEX, komplex)
    title += " (%s)" % chatfall.MODEL_NAME[model]
    args = dict({"modell": model, "nachrichten": [{"text": t} for t, _ in messages]}, **LEVELS)
    steps = chatfall.window_steps(args)
    for n, (_, before) in enumerate(messages, 1):
        at = next(i for i, s in enumerate(steps) if s.get("warte_antwort") == n)
        steps[at:at] = list(before)
    steps += list(after) + [{"screenshot": "ende"}]
    c = {"id": id, "title": title, "platforms": "both", "requires": list(requires), "limit_s": limit, "expected": expected,
         "code": "gui", "pruefe": pruefe, "args": args, "schritte": steps}
    if lang:
        c["lang"] = lang
    if komplex:
        c["komplex"] = True
    c.update(more)
    CASES.append(c)


case("tiefe-kompakt", "Tiefenrecherche Kompakt: Kostenkarte, Rechercheur mit Budget, Ansicht und Quellen",
     "»/tiefenrecherche …« mit Rhapsody: Kostenkarte »Tiefenrecherche« mit »Umfang wählen«, Kompakt, Ausführlich, Abbrechen; nach »Kompakt« ein bis vier Unter-Agenten gleichzeitig "
     "»rechercheur« (Auftrag beginnt mit »Budget: x,xx €«), unter seinem Ergebnis »[Kosten des Unter-Agenten: …]«; .opencode/work/tiefe/ergebnis.json; "
     "die Antwort zeigt die Ansicht (Teilfragen, Kurzfassung, Quellen) und endet mit »Quellen«; Knopf »Unter-Agenten« in der Titelleiste",
     "p_kompakt", [("/tiefenrecherche " + TIEFE, KOMPAKT)],
     after=VIEW_TIEFE + BUTTON + own_message("/tiefenrecherche"), limit=500, komplex=True)
case("tiefe-abbrechen", "Tiefenrecherche: »Abbrechen« auf der Kostenkarte startet nichts",
     "Kostenkarte »Tiefenrecherche«, »Abbrechen«: kein Unter-Agent »rechercheur«, keine ergebnis.json, die Antwort ist eine kurze Zeile",
     "p_abbrechen", [("/tiefenrecherche " + TIEFE, card("Überspringen", "Abbrechen"))],
     limit=240, lang="Kostenkarte: 1–3 Minuten")
case("gremium", "Expertengremium: Kostenkarte, Experten parallel, Synthese als Ansicht",
     "»/gremium …« mit Rhapsody: Kostenkarte »Expertengremium« mit »Starten …« und »Abbrechen«; nach »Starten« mindestens zwei Unter-Agenten gremium-* "
     "in einem Schritt (je Auftrag erste Zeile »Budget: …«), keiner mit dem Chatmodell (kein gremium-rhapsody-4.1), jeder mit seinem Modell; "
     ".opencode/work/tiefe/gremium.json; Ansicht mit Empfehlung, Einig, Strittig, Einzelmeinungen",
     "p_gremium", [("/gremium " + GREMIUM, card("Überspringen", "Starten"))],
     after=VIEW_GREMIUM + BUTTON + own_message("/gremium"), limit=500, komplex=True,
     # the plugin's panel is Rhapsody, Epos and Saga (src/tiefe.js TIEF_EXPERTS) without the chat's model:
     # a chat with Lyric would ask Rhapsody as an expert, in its expensive hours too
     nur_rhapsody="im Gremium berät Rhapsody als Experte mit, sobald der Chat ein anderes Modell hat")
case("unteragenten-fenster", "Fenster: »Unter-Agenten« in der Titelleiste – Liste, »fertig«, »Beendete entfernen«",
     "Nach einer Tiefenrecherche (Kompakt): Knopf »Unter-Agenten«, die Liste nennt »Rechercheur« mit »fertig« und Dauer; »Beendete entfernen (n)« – danach "
     "»Dieser Chat hat keine Unter-Agenten.«, die Sitzung des Rechercheurs ist weg, die Antwort im Chat bleibt",
     "p_fenster", [("/tiefenrecherche " + TIEFE, KOMPAKT)],
     after=[IDLE] + BUTTON + [{"klicke": "Unter-Agenten", "max_s": 20}, {"warte_auf_text": "Rechercheur", "max_s": 20}, {"pruefe_text": "fertig", "max_s": 10},
                     {"screenshot": "liste"}, {"klicke": "Beendete entfernen", "max_s": 10},
                     {"warte_auf_text": "keine Unter-Agenten", "max_s": 20}, {"screenshot": "leer"}, {"taste": "escape"}, {"warte": 1},
                     # the answer still stands: its »Quellen«, or its last line (the short bold heading is what win-test's
                     # text recognition leaves out, picture of Beta 305)
                     {"pruefe_text": "Quellen", "oder": ["Auf Wunsch"], "max_s": 10}])

# not in the short list: a chat with Lyric, which copies the page tiefe.py printed and gets a bracket wrong
# now and then (win-test, Beta 304: 2 of 4); then the chat is left and opened again by its folder in the list
case("tiefe-ansicht", "Tiefenrecherche: die Ansicht steht auch bei falscher Klammer da, ohne Nachbesserung, auch nach dem Wiederöffnen",
     "Die Rohantwort liegt bei den Beweisen; die App zeigt die Ansicht mit allen Texten und Zahlen der Rohantwort, das Modell schreibt sie nicht noch einmal; "
     "nach »Neuer Chat« und zurück steht sie noch da",
     "p_ansicht", [("/tiefenrecherche " + TIEFE, KOMPAKT)],
     after=VIEW_TIEFE + [{"klicke": "Neuer Chat", "linkes": True}, {"warte": 5}, {"screenshot": "anderer-chat"},
                         {"klicke": "arbeit", "linkes": True, "wort": True, "max_s": 10}, {"warte": 5}, {"screenshot": "wieder-offen"}] + VIEW_TIEFE[1:5],
     limit=480)

if __name__ == "__main__":
    chatfall.write_cases(os.path.join(HERE, "faelle.json"), CASES)
    print("%d Fälle" % len(CASES))
