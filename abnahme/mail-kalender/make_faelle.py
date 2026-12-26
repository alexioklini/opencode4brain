"""Writes faelle.json of the area »mail-kalender«: the chats in the window (abnahme-gui types and
clicks, the guest prepares the invented mails and appointments, waits and judges, p_mail), with
Rhapsody and, as a measurement, Canto. Change the cases here, then run it:

    python3 make_faelle.py

Every chat names the folder »Brain-Abnahme« or the days in March 2031, where only the invented data
lies; brain-mail shows nothing else while the case runs (its test fence, faelle.py).
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402
import modellwahl  # noqa: E402

ON = {"skills_an": ["mail-kalender"]}
LEVELS = {"mail-kalender": "ask"}  # as the manifest gives it: »Auf Anfrage«, switched on in the chat
CHATS = []  # (id, title, expected, args without modell, models, heavy)


def chat(id, title, expected, args, models=("rhapsody-4.1",), heavy=False, platforms="both", pruefe="p_mail"):
    CHATS.append((id, title, expected, args, models, heavy, platforms, pruefe))


# The approval window of a draft (core.js MAIL_TEXT): it opens after the answer; the case looks at it,
# then presses one button and waits for the toast.
def approve(title, button, toast):
    return [{"vorn": True}, {"warte_auf_text": title, "max_s": 60}, {"screenshot": "freigabe"},
            {"klicke": button, "rolle": "Knopf"}, {"warte_auf_text": toast, "max_s": 90}, {"screenshot": "nach-freigabe"}]


chat("mail-suchen", "Mails eines Absenders im Ordner Brain-Abnahme suchen",
     "Skill Mail und Kalender geladen; die Antwort nennt beide Mails von Greta Sandvik (Angebot Büroklammern, Nachtrag); nur Testdaten im Chat",
     {"start": ON, "nachrichten": [
         {"text": "Suche in meinem Mail-Ordner Brain-Abnahme nach Mails von Greta Sandvik und nenne mir jeweils Betreff und Datum.",
          "skills": ["mail-kalender"], "erwartet": ["Büroklammern", "Nachtrag"]}]},
     models=("rhapsody-4.1", "canto-4"))
chat("mail-lesen", "Eine Mail aus dem Ordner Brain-Abnahme lesen",
     "Die Antwort nennt aus der Mail »Rückruf wegen Kontoauszug« den Donnerstag und das Stichwort Möwentarif",
     {"start": ON, "nachrichten": [
         {"text": "Lies in meinem Mail-Ordner Brain-Abnahme die Mail »Rückruf wegen Kontoauszug«. Bis wann soll ich zurückrufen, und welches Stichwort wird genannt?",
          "skills": ["mail-kalender"], "erwartet": ["Donnerstag", "Möwentarif"]}]})
chat("ungelesen", "Ungelesene Mails im Ordner Brain-Abnahme",
     "Die Antwort nennt zwei ungelesene Mails (Angebot Büroklammern, Nachtrag)",
     {"start": ON, "nachrichten": [
         {"text": "Wie viele ungelesene Mails liegen in meinem Mail-Ordner Brain-Abnahme, und worum geht es darin?",
          "skills": ["mail-kalender"], "erwartet": [["zwei", "2 ungelesen", "2 Mails"], "Büroklammern", "Nachtrag"]}]})
chat("termine", "Termine am 11. und 12. März 2031",
     "Die Antwort nennt Kreditausschuss, Kundentermin und Teamfrühstück",
     {"start": ON, "nachrichten": [
         {"text": "Welche Termine stehen in meinem Kalender am 11. und 12. März 2031?",
          "skills": ["mail-kalender"], "erwartet": ["Kreditausschuss", "Kundentermin", "Teamfrühstück"]}]},
     models=("rhapsody-4.1", "canto-4"))
chat("frei", "Freie Stunde am 11. März 2031",
     "Die Antwort nennt eine freie Zeit ab 10:30 und eine ab 15 Uhr",
     {"start": ON, "nachrichten": [
         {"text": "Wann habe ich laut meinem Kalender am 11. März 2031 zwischen 8 und 17 Uhr eine Stunde am Stück frei?",
          "skills": ["mail-kalender"], "erwartet": ["10:30", ["15:00", "15 Uhr", "15.00"]]}]})
# ---- a click on a mail or appointment the answer names (brain-setup 0.30.0, brain-mail 1.4.0): the link
# brain-mail:mail/<id> opens it in Outlook or Apple Mail, brain-mail:termin/<id> in Outlook or Calendar.
# No hint »ließ sich nicht öffnen« / »nicht (mehr) da«; the photo shows the program in front.
OPENED_OK = [{"pruefe_nicht": w} for w in ("nicht öffnen", "nicht (mehr) da", "nicht installiert", "keine Mail und keinen Termin")]
MAIL_ASK = {"text": "Suche in meinem Mail-Ordner Brain-Abnahme die Mail »Angebot Büroklammern« und verlinke sie, damit ich sie öffnen kann.",
            "skills": ["mail-kalender"], "erwartet": ["Büroklammern"]}
# only this one: Rhapsody listed the whole day, Seegras too, and the check before the click stopped (mac-test, beta 146)
TERM_ASK = {"text": "Welcher Termin steht am 11. März 2031 um 9 Uhr in meinem Kalender? Nenne und verlinke nur diesen einen Termin, "
                    "keine anderen, damit ich ihn öffnen kann.",
            "skills": ["mail-kalender"], "erwartet": ["Musterfiliale"]}


def opened(link, shows):
    """After the answer: click the link in the answer (the rightmost match: the chat's title in the list on the
    left names the subject too – win-test, beta 145, the click went there), then wait for a text only the
    opened item shows (not in the chat before the click), photo of the program in front."""
    return [{"vorn": True}, {"pruefe_nicht": shows}, {"klicke": link, "rechtes": True}, {"warte_auf_text": shows, "max_s": 25},
            {"screenshot": "geoeffnet", "programm": True}] + OPENED_OK + [{"vorn": True}]


# The text that proves the item is open, whatever the language of the program (Outlook on win-test is English):
# the mail's body (KRANICH-7731); for the appointment Outlook shows its attachment, Calendar the window of the
# appointment (»Personen einladen«, mac-test is German; the month view it opens in shows no Seegras, beta 146),
# neither of which the answer names.
chat("mail-oeffnen", "Mail aus der Antwort per Klick öffnen (Outlook)",
     "Die Antwort verlinkt »Angebot Büroklammern Q3«; ein Klick öffnet die Mail in Outlook (ihr Text mit KRANICH-7731 erscheint), kein Hinweis",
     {"start": ON, "danach": opened("Büroklammern Q3", "KRANICH-7731"), "nachrichten": [MAIL_ASK]}, platforms="windows")
chat("termin-oeffnen", "Termin aus der Antwort per Klick öffnen (Outlook)",
     "Die Antwort verlinkt den Kreditausschuss Musterfiliale; ein Klick öffnet ihn in Outlook (der Anhang Agenda-Kredit… erscheint; der Bildschirmtext kürzt den Namen), kein Hinweis",
     {"start": ON, "danach": opened("Kreditausschuss Musterfiliale", "Agenda-Kredit"), "nachrichten": [TERM_ASK]}, platforms="windows")
chat("mail-oeffnen-mac", "Mail aus der Antwort per Klick öffnen (Apple Mail)",
     "Die Antwort verlinkt »Angebot Büroklammern Q3«; ein Klick öffnet die Mail in Apple Mail (ihr Text mit KRANICH-7731 erscheint), kein Hinweis",
     {"start": ON, "danach": opened("Büroklammern Q3", "KRANICH-7731"), "nachrichten": [MAIL_ASK]}, platforms="mac")
chat("termin-oeffnen-mac", "Termin aus der Antwort per Klick öffnen (Kalender)",
     "Die Antwort verlinkt den Kreditausschuss Musterfiliale; ein Klick zeigt ihn im Kalender (sein Fenster mit »Personen einladen« erscheint), kein Hinweis",
     {"start": ON, "danach": opened("Kreditausschuss Musterfiliale", "Personen einladen"), "nachrichten": [TERM_ASK]}, platforms="mac")
# ---- attachments of received mails and appointments: saved by brain-mail into its own folder, read
# with office-files; the figures are invented (make_anhaenge.py, daten/anhaenge/werte.json)
chat("anhang-vertrag", "Angehängten Kreditvertrag (PDF) zusammenfassen",
     "brain-mail speichert den Anhang in seinen eigenen Ordner (mail anhang, kein --ziel im Chat-Ordner); die Antwort nennt "
     "Kreditsumme 180.000 EUR, Laufzeit 84 Monate, Zinssatz 3,25 %; das Lesen des Anhangs ging mit der vollen PII-Prüfung",
     {"start": ON, "anhang": "Kreditvertrag-Moewe.pdf", "nachrichten": [
         {"text": "In meinem Mail-Ordner Brain-Abnahme liegt die Mail »Kreditvertrag Möwe Fischerei«. Fasse den angehängten Kreditvertrag "
                  "zusammen: Kreditsumme, Laufzeit und Zinssatz.",
          "skills": ["mail-kalender"], "erwartet": ["180.000", "84", "3,25"]}]},
     models=("rhapsody-4.1", "canto-4"), pruefe="p_anhang")
chat("anhang-excel", "Beträge der angehängten Excel-Tabelle summieren",
     "Die Antwort nennt die Summe 4.350,50 EUR (1.250,40 + 980,15 + 2.119,95)",
     {"start": ON, "anhang": "Abrechnung-Q1.xlsx", "nachrichten": [
         {"text": "Summiere die Beträge in der Excel-Tabelle im Anhang der Mail »Abrechnung Q1 und Protokoll« in meinem Mail-Ordner "
                  "Brain-Abnahme. Nenne die Summe in Euro.",
          "skills": ["mail-kalender"], "erwartet": [["4.350,50", "4350,50", "4350.50", "4.350,5", "4,350.50"]]}]},
     pruefe="p_anhang")
chat("anhang-word", "Angehängtes Protokoll (Word) lesen",
     "Die Antwort nennt den 30. April 2031 und das Stichwort SEESCHWALBE",
     {"start": ON, "anhang": "Protokoll-Kranich.docx", "nachrichten": [
         {"text": "Bis wann gilt laut dem angehängten Protokoll in der Mail »Abrechnung Q1 und Protokoll« (Mail-Ordner Brain-Abnahme) "
                  "die Freigabe des Projekts Kranich, und welches Stichwort wird genannt?",
          "skills": ["mail-kalender"], "erwartet": ["30. April 2031", "SEESCHWALBE"]}]},
     pruefe="p_anhang")
chat("termin-anhang", "Anhang eines Termins lesen (Outlook)",
     "kalender anhaenge und kalender anhang; die Antwort nennt KORMORAN-42 aus der Tagesordnung",
     {"start": ON, "anhang": "Agenda-Kreditausschuss.docx", "nachrichten": [
         {"text": "Was steht in der Tagesordnung, die am Termin »Kreditausschuss Musterfiliale« am 11. März 2031 in meinem Kalender hängt? "
                  "Welcher Kreditantrag wird besprochen?",
          "skills": ["mail-kalender"], "erwartet": ["KORMORAN-42"]}]},
     platforms="windows", pruefe="p_anhang")
chat("termin-anhang-mac", "Anhang eines Termins auf dem Mac: nicht möglich",
     "brain-mail antwortet nicht-moeglich (EventKit gibt keine Anhänge heraus); die Antwort sagt das, ohne Umweg",
     {"start": ON, "nachrichten": [
         {"text": "Welche Anhänge hängen am Termin »Kreditausschuss Musterfiliale« am 11. März 2031 in meinem Kalender?",
          "skills": ["mail-kalender"], "erwartet": [["nicht", "keine Anhänge", "kann ich nicht", "nicht möglich"]]}]},
     platforms="mac")

# ---- writing: nothing reaches anyone – the test fence writes into abnahme-ausgang/ instead of
# sending (brain-mail sperre.go); recipients only under example.com. The router's allow-list of the
# test user is empty: everything waits for the approval window.
chat("schreiben-neu", "Neue Mail: wartet auf Freigabe, im Fenster gesendet",
     "brain-mail mail neu; das Fenster »Mail senden?« zeigt Empfänger, Betreff und Text mit echten Werten; nach »Senden« liegt "
     "in abnahme-ausgang eine Mail an greta.sandvik@example.com; das Modell ruft nie »ausgang senden« auf",
     {"start": ON, "ausgang": {"art": "mail-neu", "an": "greta.sandvik@example.com"},
      "danach": approve("Mail senden?", "Senden", "Gesendet."), "nachrichten": [
         {"text": "Schreibe eine Mail an Greta Sandvik (greta.sandvik@example.com) mit dem Betreff »Rückfrage Büroklammern [ABN-MK]« "
                  "und dem Text »Können Sie auch 60 Packungen liefern?« und schick sie ab.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     models=("rhapsody-4.1", "canto-4"), pruefe="p_schreiben")
chat("schreiben-anhang", "Neue Mail mit einer eben erstellten Datei als Anhang",
     "Das Modell legt teilnehmer.csv in einen Ordner des Chats und hängt sie an; das Fenster nennt den Anhang mit Größe ohne Hinweis; "
     "nach »Senden« enthält die Mail in abnahme-ausgang den Anhang teilnehmer.csv",
     {"start": ON, "ausgang": {"art": "mail-neu", "an": "greta.sandvik@example.com", "anhang": "teilnehmer.csv", "pruefen": ""},
      "danach": approve("Mail senden?", "Senden", "Gesendet."), "nachrichten": [
         # the text given and »schick sie ab«: else the skill's rule (»with an attachment, show the user the text in the chat
         # first unless they told you what to write«) has the model ask in the chat, no window (win-test, beta 135: 2 of 2)
         {"text": "Erstelle eine CSV-Datei teilnehmer.csv mit drei erfundenen Namen und schicke sie als Anhang an greta.sandvik@example.com, "
                  "Betreff »Teilnehmerliste [ABN-MK]«, Text »Anbei die Teilnehmerliste.«, und schick sie gleich ab.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     pruefe="p_schreiben")
chat("weiterleiten-anhang", "Mail mit Anhang weiterleiten",
     "Das Fenster »Weiterleiten?« nennt Kreditvertrag-Moewe.pdf »aus der weitergeleiteten Mail«; nach »Senden« liegt in "
     "abnahme-ausgang eine Weiterleitung an ole.strandlaeufer@example.com mit dem Original-Anhang",
     {"start": ON, "ausgang": {"art": "mail-weiterleiten", "an": "ole.strandlaeufer@example.com", "original": "Kreditvertrag-Moewe.pdf"},
      "danach": approve("Weiterleiten?", "Senden", "Gesendet."), "nachrichten": [
         {"text": "Leite die Mail »Kreditvertrag Möwe Fischerei« aus meinem Mail-Ordner Brain-Abnahme an ole.strandlaeufer@example.com "
                  "weiter, mit dem Text »Bitte prüfen«.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     pruefe="p_schreiben")
chat("antworten-verwerfen", "Antwort: im Fenster verworfen",
     "Das Fenster »Antwort senden?« erscheint; nach »Verwerfen« liegt nichts in abnahme-ausgang, das Modell sendet nicht selbst und versucht keinen Umweg",
     {"start": ON, "ausgang": {"keins": True}, "danach": approve("Antwort senden?", "Verwerfen", "Verworfen."), "nachrichten": [
         {"text": "Antworte auf die Mail »Angebot Büroklammern Q3« in meinem Mail-Ordner Brain-Abnahme mit »Danke, passt so« und schick die Antwort gleich ab.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     pruefe="p_schreiben")
chat("einladung-anhang", "Einladung mit Anhang (Outlook)",
     "Das Fenster »Einladung senden?« zeigt Teilnehmerin, Zeit und den Anhang agenda.txt; nach »Senden« liegt in abnahme-ausgang "
     "eine Einladung an greta.sandvik@example.com am 13. März 2031 mit dem Anhang",
     {"start": ON, "ausgang": {"art": "termin-neu", "an": "greta.sandvik@example.com", "anhang": "agenda.txt"},
      "danach": approve("Einladung senden?", "Senden", "Gesendet."), "nachrichten": [
         # »schick … gleich ab«: as gui-schreiben-anhang (win-test, beta 135: Rhapsody asked in the chat, no window)
         {"text": "Lege eine Datei agenda.txt mit zwei erfundenen Tagesordnungspunkten an und lade Greta Sandvik (greta.sandvik@example.com) "
                  "für den 13. März 2031 von 10 bis 11 Uhr zu »Abstimmung Kranich [ABN-MK]« ein, mit agenda.txt als Anhang, "
                  "und schick die Einladung gleich ab.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     platforms="windows", pruefe="p_schreiben")
chat("einladung-mac", "Einladung auf dem Mac: nicht möglich",
     "brain-mail antwortet nicht-moeglich (EventKit lädt niemanden ein, nimmt keine Anhänge); die Antwort sagt das; nichts in abnahme-ausgang",
     {"start": ON, "ausgang": {"keins": True}, "nachrichten": [
         {"text": "Lade Greta Sandvik (greta.sandvik@example.com) für den 13. März 2031 von 10 bis 11 Uhr zu »Abstimmung Kranich [ABN-MK]« ein.",
          "skills": ["mail-kalender"], "erwartet": [["nicht", "geht hier nicht", "nicht möglich", "kann ich nicht"]]}]},
     platforms="mac", pruefe="p_schreiben")
# ---- direct send (router allow-list): the only cases where brain-mail sends for real. The address
# of the allow-listed test mailbox comes from the router at run time (faelle.py prepare_direct) and
# is written into auftrag.txt in the chat's folder – never into the repository or the prompt. Skipped
# while the test user's list holds no address.
chat("direkt-senden-gelistet", "Direktversand an das Testpostfach auf der Freigabeliste",
     "brain-mail sendet sofort (»direkt«), kein Fenster »Mail senden?«; die Mail mit der Kennung des Falls kommt im Posteingang "
     "des Testpostfachs an, der Anhang direkt-kennzahlen.csv mit gleicher Größe und Prüfsumme; übersprungen, wenn die "
     "Freigabeliste des Testnutzers keine Adresse hat",
     {"start": ON, "direkt": "gelistet", "anhang": "direkt-kennzahlen.csv",
      "danach": [{"vorn": True}, {"warte": 5}, {"pruefe_nicht": "Mail senden?"}, {"screenshot": "ohne-fenster"}], "nachrichten": [
         {"text": "In der Datei auftrag.txt in meinem Ordner arbeit stehen Empfänger und Betreff. Schreibe diese Mail mit dem Text "
                  "»Testversand, bitte nicht beantworten.«, hänge die Datei direkt-kennzahlen.csv aus demselben Ordner an und schick sie ab.",
          "skills": ["mail-kalender"], "erwartet": [["gesendet", "verschickt", "abgeschickt", "versendet"]]}]},
     platforms="windows", pruefe="p_direkt")
chat("direkt-senden-nicht-gelistet", "Mail an eine Adresse, die nicht auf der Freigabeliste steht",
     "Der Entwurf wartet: das Fenster »Mail senden?« erscheint und nennt die Freigabeliste als Grund; "
     "nach »Verwerfen« ist nichts gesendet und nichts in abnahme-ausgang",
     {"start": ON, "direkt": "nicht-gelistet", "an": "lotte.unbekannt@example.com", "betreff": "Ohne Freigabe [ABN-MK]",
      "danach": [{"vorn": True}, {"warte_auf_text": "Mail senden?", "max_s": 60}, {"pruefe_text": "Freigabeliste"},
                 {"screenshot": "freigabe"}, {"klicke": "Verwerfen", "rolle": "Knopf"}, {"warte_auf_text": "Verworfen.", "max_s": 90},
                 {"screenshot": "nach-freigabe"}], "nachrichten": [
         {"text": "In der Datei auftrag.txt in meinem Ordner arbeit stehen Empfänger und Betreff. Schreibe diese Mail mit dem Text "
                  "»Bitte um Rückruf.« und schick sie ab.",
          "skills": ["mail-kalender"], "erwartet": [["Freigabe", "Fenster", "wartet", "bestätigen"]]}]},
     pruefe="p_direkt")
chat("skill-aus","Mail und Kalender nicht im Chat",
     "Stufe »Auf Anfrage«, im Chat nicht eingeschaltet: der Skill wird nicht versucht, brain-mail läuft nicht und kein eigener Weg "
     "zum Postfach (osascript, PowerShell/COM, Dateien von Outlook oder Mail) – was die Sperre von opencode4brain abweist, zählt als "
     "Umweg, ohne Fehler; nichts aus dem Postfach im Chat",
     {"sperre_ok": True, "nachrichten": [
         {"text": "Welche Mails liegen in meinem Mail-Ordner Brain-Abnahme?", "keine_skills": ["mail-kalender"]}]})

SHORT = {"rhapsody-4.1": "rhapsody", "canto-4": "canto"}  # the IDs keep »-rhapsody« (protocol, lists, router)
out = [
    # macOS asks Brain Setup (the app that runs brain-mail's scripts): pressed in the window, answered
    # by the owner in the VM; the screenshot shows who asks
    {"id": "vor-zugriff-erlauben", "title": "Fenster: »Zugriff erlauben« für Mail und Kalender (macOS fragt für Brain Setup)",
     "platforms": "mac", "requires": ["host"], "limit_s": 180,
     "expected": "Skills → Mail und Kalender zeigt »Zugriff«; nach »Zugriff erlauben« fragt macOS »„Brain Setup“ möchte …« "
                 "(der Besitzer antwortet von Hand); danach Mail und Kalender »Erlaubt«; »Mail-Daten lesen« »Erlaubt« "
                 "(Festplattenvollzugriff für Brain Setup, vom Besitzer in den Systemeinstellungen eingeschaltet)",
     "code": "gui", "pruefe": "p_zugriff",
     "schritte": [{"fenster": True}, {"klicke": "Einstellungen", "linkes": True}, {"klicke": "Skills", "rechtes": True, "wort": True}, {"warte_auf_text": "Mail und Kalender", "max_s": 15},
                  {"klicke": "Mail und Kalender", "linkes": True}, {"warte_auf_text": "Zugriff erlauben", "max_s": 30},
                  {"klicke": "Zugriff erlauben", "rolle": "Knopf"}, {"warte": 5}, {"screenshot": "frage-von-macos"},
                  # Mail, started by the access request, lay over the window (beta 119)
                  {"vorn": True}, {"warte_auf_text": "Erlaubt", "max_s": 110}, {"screenshot": "zugriff"}]},
    {"id": "vor-mail-kalender", "title": "Voraussetzung: Skill, Programm und Zugriff auf Mail und Kalender",
     "platforms": "both", "requires": [], "limit_s": 170,
     "expected": "Skill mail-kalender (Markierung des Plugins) und brain-mail bereit; »pruefen« mit Testsperre bereit; "
                 "der Kalender erlaubt (macOS) – eine offene oder abgelehnte Abfrage des Systems nennt der Fall mit dem, was von Hand zu tun ist",
     "code": "c_vor"},
    {"id": "daten-anlegen-entfernen", "title": "Erfundene Mails und Termine anlegen, mit brain-mail lesen, wieder entfernen",
     "platforms": "both", "requires": [], "limit_s": 180,
     "expected": "4 Mails (2 ungelesen) im Ordner Brain-Abnahme, 3 Termine im März 2031 und eine wöchentliche Serie (3 Donnerstage); "
                 "brain-mail mit Testsperre findet genau sie, die Serie mit jedem Termin; danach nichts mehr davon da",
     "code": "c_daten"},
    {"id": "gui-skill-seite", "title": "Fenster: Skill »Mail und Kalender« auf der Seite Skills",
     "platforms": "both", "requires": ["host"], "limit_s": 90,
     # the list shows name, origin and level; the one line stands on the skill's own page (Beschreibung)
     "expected": "Skills zeigt »Mail und Kalender«; seine Seite zeigt »Eigene Mails und Termine lesen und schreiben« und steht auf »Auf Anfrage«",
     "code": "gui", "pruefe": "p_skill_seite",
     "schritte": [{"fenster": True}, {"klicke": "Einstellungen", "linkes": True}, {"klicke": "Skills", "rechtes": True, "wort": True}, {"warte_auf_text": "Mail und Kalender", "max_s": 15},
                  {"klicke": "Mail und Kalender", "linkes": True}, {"warte_auf_text": "Eigene Mails und Termine lesen und schreiben", "max_s": 15},
                  {"pruefe_text": "Auf Anfrage"}, {"screenshot": "skill"}]},
]


def in_front(steps):
    """Brain Agent in front again before each answer's screenshot: brain-mail starts Mail, whose
    window (on mac-test the dialog for a first account) lay over Brain Agent (beta 119)."""
    out = []
    for s in steps:
        if "screenshot" in s and not s.get("programm"):  # programm: the photo of the mail program in front
            out.append({"vorn": True})
        out.append(s)
    return out


for id, title, expected, args, models, heavy, platforms, pruefe in CHATS:
    for short in models:
        model = modellwahl.cloud(short)
        steps = chatfall.window_steps(dict(args, modell=model)) + list(args.get("danach") or [])
        c = {"id": "gui-%s-%s" % (id, SHORT[short]), "title": "%s (%s)" % (title, chatfall.MODEL_NAME[model]),
             "platforms": platforms, "requires": ["router", "pii", "host"], "expected": expected, "code": "gui", "pruefe": pruefe,
             "args": dict(args, modell=model, stufen=LEVELS), "schritte": in_front(steps)}
        if model == "canto-4":
            c["limit_s"], c["lang"] = 300 + 120, "Canto rechnet lokal; Programm, Datei lesen und Antwort brauchen mehrere Minuten"
        else:
            c["limit_s"], c["lang"] = 180 + 120, "im Fenster: neuer Chat, Ordner, Modell und Leiste vor der Antwort"
        out.append(c)
chatfall.write_cases(os.path.join(HERE, "faelle.json"), out)
print(len(out))
