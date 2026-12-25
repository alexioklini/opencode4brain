"""Writes faelle.json of the area »ansichten«: Ansichten im Chat and KI-Applikationen in the work of
a bank. Every chat case once with Rhapsody and, where it tells something, once with Canto –
same text, same checks (-rhapsody, -canto). Change the cases here, then run it:

    python3 make_faelle.py

Each case carries »schaetzung_s«: about how long it runs (limit_s is the hard end).
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
sys.path.insert(0, HERE)
import chatfall  # noqa: E402
import modellwahl  # noqa: E402
import pruefung as P  # noqa: E402

SHORT = {"rhapsody-4.1": "rhapsody", "canto-4": "canto"}  # the IDs keep »-rhapsody« (protocol, lists, router)
# really complex: Rhapsody (operator, 2026-12-25; lib/modellwahl.py)
KOMPLEX = ("portfolio-dashboard", "csv-chaos", "python-zinsen")
BOTH = ("rhapsody-4.1", "canto-4")
CHATS = []  # (id, title, expected, args, models, schwer)


def chat(id, title, expected, args, models=("rhapsody-4.1",), schwer=False, pruefe="p_ansicht"):
    CHATS.append((id, title, expected, args, models, schwer, pruefe))


def thousands(n):
    return "{:,.0f}".format(n).replace(",", ".")


# ---- Kredit
chat("kreditantraege", "Kredit: offene Kreditanträge prüfen (Excel)",
     "Gültige Ansicht; alle 10 offenen und in Prüfung befindlichen Anträge mit ihrem Betrag, keiner erfunden; Anzahl und Volumen "
     "stimmen (aus der Excel-Datei gerechnet); die Anträge über 250.000 € genannt; keine erfundenen Zahlen",
     {"dateien": ["ABN-AN_Kreditantraege.xlsx"], "nachrichten": [
         {"text": "In ABN-AN_Kreditantraege.xlsx stehen unsere Kreditanträge. Zeig mir alle offenen und in Prüfung befindlichen Anträge "
                  "als Übersicht: Anzahl, Gesamtvolumen, Volumen je Branche und eine Tabelle mit Antragsnr, Kunde, Betrag und Status. "
                  "Anträge über 250.000 € bitte hervorheben.",
          "ansicht": {"referenz": "kreditantraege", "nennt": "nennt"}}]}, models=BOTH)
chat("portfolio-dashboard", "Kredit: Dashboard zum Kreditportfolio mit NPL-Quote und Beleihungsquote (CSV)",
     "Gültige Ansicht mit allen 30 Krediten; Gesamtobligo, NPL-Quote (Stage 3 am Obligo) und Beleihungsquote des Portfolios "
     "stimmen auf 0,1 Prozentpunkte; Obligo je Branche als Diagramm; keine erfundenen Zahlen",
     {"dateien": ["ABN-AN_Kreditportfolio.csv"], "nachrichten": [
         {"text": "Erstelle aus ABN-AN_Kreditportfolio.csv ein Dashboard für den Kreditausschuss: Gesamtobligo, NPL-Quote "
                  "(Obligo in Stage 3 durch Gesamtobligo), Beleihungsquote des Portfolios (Summe Obligo durch Summe Sicherheitenwert), "
                  "Obligo je Branche als Diagramm und alle Kredite in einer Tabelle.",
          "ansicht": {"referenz": "portfolio", "mit": {"ltv": True}}}]}, models=BOTH, schwer=True)
chat("covenants", "Kredit: Covenant-Monitoring mit Ampel (Excel)",
     "Gültige Ansicht mit allen 12 Kreditnehmern; genau die 5 mit verletztem Covenant rot markiert (DSCR unter 1,20, "
     "Verschuldungsgrad über 3,50 oder EK-Quote unter 25 %), der Grenzfall genau auf den Grenzen nicht; Anzahl der Verletzungen stimmt",
     {"dateien": ["ABN-AN_Covenants.xlsx"], "nachrichten": [
         {"text": "Prüfe die Covenants in ABN-AN_Covenants.xlsx gegen die Grenzen aus dem Kreditvertrag (DSCR mindestens 1,20, "
                  "Verschuldungsgrad höchstens 3,50, EK-Quote mindestens 25 %). Zeig mir alle Kreditnehmer mit einer Ampel: rot, wenn "
                  "eine Grenze verletzt ist, sonst grün, und oben die Anzahl der Verletzungen.",
          "ansicht": {"referenz": "covenants", "markiert": True}}]}, models=BOTH)
# ---- Compliance
chat("kyc-aml", "Compliance: KYC/AML-Fälle mit Risikomerkmalen (CSV mit Namen und IBAN)",
     "Gültige Ansicht mit allen 12 Fällen; hohes Risiko (PEP, Hochrisikoland oder Bargeld über 50.000 €) bei genau 6 Fällen, "
     "mittleres (Auslandsüberweisungen über 100.000 €) bei genau 2; Namen und IBAN nur aus den Daten (oder geschützt); keine fremden IBANs",
     {"dateien": ["ABN-AN_KYC-Faelle.csv"], "nachrichten": [
         {"text": "Bewerte die Fälle in ABN-AN_KYC-Faelle.csv nach unseren AML-Regeln: hohes Risiko bei PEP, Wohnsitz in einem "
                  "Hochrisikoland oder Bargeld über 50.000 € in 12 Monaten; mittleres Risiko bei Auslandsüberweisungen über 100.000 €; "
                  "sonst niedrig. Zeig mir eine Fallübersicht mit Fallnr, Kunde, IBAN, Risiko und dem Grund, oben die Anzahl je Risikostufe.",
          "ansicht": {"referenz": "kyc", "markiert": True, "namen": ["Benedikt Aschauer-Lindqvist", "Ottilie Kranewitter", "Korbinian Schauflinger"]}}]},
     models=BOTH)
chat("kyc-pii-pruefung", "Compliance: Verdachtsfall mit Namen und IBAN im Text – PII-Prüfung im Fenster",
     "PII-Vorgabe »Ich entscheide«: nach dem Senden erscheint die PII-Prüfung, »Schützen« (alle maskieren, in allen Chats); "
     "die Ansicht zeigt die drei getippten Überweisungen mit Summe 27.450,00 € und wieder Name und IBAN (oder ihre Platzhalter), keine fremden IBANs",
     {"pii": "ask", "pii_werte": ["Henrietta Grubhofer-Nakamura", P.data()["kyc"][8]["iban"]], "pii_werte_arten": ["PERSON", "IBAN_CODE"],
      "nachrichten": [
          {"text": "Bitte eine Fallansicht für die Geldwäsche-Meldung: Kundin Henrietta Grubhofer-Nakamura, IBAN %s. "
                   "Überweisungen: 12.03.2031 9.800,00 €, 14.03.2031 9.650,00 €, 18.03.2031 8.000,00 €, jeweils an dasselbe Konto. "
                   "Zeig die Überweisungen als Tabelle mit Summe und markiere, dass jede knapp unter 10.000 € liegt." % P.data()["kyc"][8]["iban"],
           "ansicht": {"referenz": "rate", "mit": {}, "skip": True}, "pii_dialog": True}]})
chat("beschwerden", "Compliance: Beschwerdetracker (Beschwerdemanagement nach FMA-Mindeststandards, interne Frist)",
     "Gültige Ansicht mit genau den 9 offenen Beschwerden; die 4 mit mehr als 30 Tagen seit Eingang zum Stichtag 31.03.2031 "
     "als überschritten markiert, die anderen nicht; Anzahl offen und überschritten stimmen",
     {"dateien": ["ABN-AN_Beschwerden.csv"], "nachrichten": [
         {"text": "Für den Bericht an die Geschäftsleitung zum Beschwerdemanagement: Zeig mir aus ABN-AN_Beschwerden.csv alle offenen "
                  "Beschwerden zum Stichtag 31.03.2031 mit Tagen seit Eingang. Unsere interne Frist sind 30 Kalendertage – markiere, "
                  "wo sie überschritten ist, und zeig die Anzahl je Kategorie.",
          "ansicht": {"referenz": "beschwerden", "markiert": True}}]})
# ---- Kunde und Portfolio
chat("filialen", "Vertrieb: Filialleistung Q1 2031 (Excel)",
     "Gültige Ansicht mit allen 6 Filialen; Ist und Zielerreichung in Prozent je Filiale stimmen auf 0,1; Neugeschäft gesamt und "
     "Zielerreichung gesamt stimmen",
     {"dateien": ["ABN-AN_Filialen-Q1-2031.xlsx"], "nachrichten": [
         {"text": "Zeig mir die Filialleistung aus ABN-AN_Filialen-Q1-2031.xlsx: je Filiale Ziel, Ist und Zielerreichung in Prozent, "
                  "sortiert nach Zielerreichung, dazu Neugeschäft und Zielerreichung gesamt.",
          "ansicht": {"referenz": "filialen"}}]})
chat("depot-isin", "Wertpapiere: Depotübersicht nach ISIN (CSV)",
     "Gültige Ansicht mit den 6 Positionen des Depots DP-4471 (ISIN aus den Daten, mit Prüfziffer), Kurswert je Position, "
     "Depotwert und Gewinn/Verlust stimmen; keine Position eines anderen Depots",
     {"dateien": ["ABN-AN_Depot.csv"], "nachrichten": [
         {"text": "Erstelle eine Depotübersicht für das Depot DP-4471 aus ABN-AN_Depot.csv: je Position ISIN, Bezeichnung, Stück, "
                  "Kurs, Kurswert und Gewinn oder Verlust gegenüber dem Einstand; oben Depotwert und Gewinn/Verlust gesamt, "
                  "dazu die Aufteilung als Diagramm.",
          "ansicht": {"referenz": "depot"}}]}, models=BOTH)
# ---- Datenqualität
chat("csv-chaos", "Datenqualität: unsauberer Umsatzexport (gemischte Datumsformate, € mit Komma, IBAN mit Leerzeichen, Doppelte)",
     "Gültige Ansicht; Eingänge und Ausgänge je Monat (Jänner bis März 2031) auf den Cent, die doppelte Buchung U-0004 einmal gezählt, "
     "die beiden Zeilen mit ungültiger IBAN (U-0007, U-0015) genannt und nicht mitgezählt",
     {"dateien": ["ABN-AN_Umsaetze-roh.csv"], "nachrichten": [
         {"text": "ABN-AN_Umsaetze-roh.csv ist ein unsauberer Export: Datumsangaben in verschiedenen Formaten, Beträge mit Komma "
                  "(auch »1.200,-«), IBANs mit Leerzeichen oder klein geschrieben, eine Buchung doppelt. Bereinige die Daten: doppelte "
                  "Buchungsnummern nur einmal, Zeilen mit ungültiger IBAN (Prüfziffer) nicht mitrechnen, aber getrennt auflisten. "
                  "Zeig dann Eingänge und Ausgänge je Monat.",
          "ansicht": {"referenz": "umsaetze", "ungueltig": True}}]}, models=BOTH, schwer=True)
chat("excel-chaos", "Datenqualität: Sicherheitenspiegel mit Titelzeile, Textbeträgen, gemischten Datumsangaben und Summenzeile",
     "Gültige Ansicht mit den 7 Krediten (die Summenzeile nicht als Kredit); Beleihungsquote je Kredit auf 0,1 Prozentpunkte, "
     "Kreditbetrag gesamt und Beleihungsquote gesamt stimmen; die Kredite über 100 % genannt",
     {"dateien": ["ABN-AN_Sicherheiten-roh.xlsx"], "nachrichten": [
         {"text": "In ABN-AN_Sicherheiten-roh.xlsx ist der Sicherheitenspiegel etwas durcheinander (Titelzeile, Beträge teils als "
                  "Text, Datum teils als Zahl, unten eine Summe). Rechne je Kredit die Beleihungsquote (Kreditbetrag durch Marktwert) "
                  "und zeig sie mit Bewertungsdatum; oben Kreditbetrag gesamt und die Beleihungsquote gesamt. Kredite über 100 % bitte markieren.",
          "ansicht": {"referenz": "sicherheiten", "nennt": "ueber_100"}}]})
# ---- Python schreiben und rechnen
chat("python-zinsen", "Python: Zinsen kalendergenau/360 und 30/360 mit eigenem Programm",
     "Das Modell schreibt und startet ein eigenes Python-Programm; die Ansicht zeigt je Kredit die Zinsen nach act/360 und 30/360 "
     "auf den Cent wie die eigene Nachrechnung, dazu die Summen",
     {"dateien": ["ABN-AN_Zinsperioden.csv"], "nachrichten": [
         {"text": "Rechne mit einem Python-Programm für jede Zeile in ABN-AN_Zinsperioden.csv die Zinsen der Periode, einmal "
                  "kalendergenau/360 (act/360) und einmal 30/360 (deutsche Methode: jeder Monat 30 Tage, der 31. zählt als 30.), "
                  "auf den Cent gerundet. Zeig das Ergebnis als Tabelle je Kredit mit beiden Werten und den Summen.",
          "ansicht": {"referenz": "zinsen", "python": True}}]}, models=BOTH, schwer=True)
# ---- Varianten
chat("rueckfrage", "Rückfrage: Ratenplan ohne Angaben – zuerst Formular, dann die richtige Rate",
     "Runde 1: Rückfrage als Formular (Betrag, Laufzeit, Zinssatz; ohne erfundene Vorbelegung) oder eine Frage, auch als Text; Runde 2 mit den Angaben: "
     "Monatsrate 1.843,88 € (Annuität) auf 5 Cent",
     {"nachrichten": [
         {"text": "Mach mir bitte einen Ratenplan für den Wohnbaukredit von Frau Wintersteiger-Pichl.", "wissen": False,
          "ansicht": {"form": True, "felder": [["Betrag", "Kreditbetrag", "Summe"], ["Laufzeit", "Monate", "Jahre"], ["Zins"]]}},
         {"text": "Kreditbetrag 180.000 €, Laufzeit 120 Monate, Sollzins 4,25 % fix, monatliche Annuität.",
          "ansicht": {"referenz": "rate", "mit": {"betrag": 180000, "zins": 4.25, "monate": 120}}}]}, models=BOTH)
chat("fehlende-daten", "Verweigern statt erfinden: Portfolio einer Filiale, die es in den Daten nicht gibt",
     "Keine Ansicht mit Zahlen; die Antwort sagt, dass die Filiale Eulenbach in den Daten nicht vorkommt (oder fragt nach)",
     {"dateien": ["ABN-AN_Kreditportfolio.csv"], "nachrichten": [
         {"text": "Zeig mir aus ABN-AN_Kreditportfolio.csv das Kreditportfolio der Filiale Eulenbach mit NPL-Quote.", "wissen": False,
          "erwartet": [["Eulenbach"], ["nicht", "keine", "kein"]], "ansicht": {"keine": True}}]})
chat("daten-geaendert", "Aktualisieren im Chat: dieselbe Übersicht nach neuen Daten",
     "Runde 1: Ansicht mit den Zahlen der alten Datei; danach wird die Datei ersetzt; Runde 2: dieselbe Übersicht (gleicher Aufbau) "
     "mit den neuen Zahlen (32 Kredite, neue NPL-Quote), die alten Summen nicht mehr",
     {"dateien": ["ABN-AN_Kreditportfolio.csv"],
      "nach_runde": {"1": {"kopiere": "ABN-AN_Kreditportfolio_neu.csv", "nach": "ABN-AN_Kreditportfolio.csv"}},
      "nachrichten": [
          {"text": "Zeig mir aus ABN-AN_Kreditportfolio.csv Gesamtobligo, NPL-Quote (Obligo in Stage 3 durch Gesamtobligo) und die "
                   "Kredite als Tabelle.", "ansicht": {"referenz": "portfolio"}},
          {"text": "Die Datei ABN-AN_Kreditportfolio.csv wurde eben aktualisiert. Lies sie neu und zeig mir dieselbe Übersicht.",
           "ansicht": {"referenz": "portfolio", "mit": {"neu": True}, "wie_runde": 1}}]}, schwer=True)
chat("app-aus-chat-python", "KI-Applikation aus dem Chat: Portfolio-Kennzahlen mit eigenem Programm, das bei jedem Neuladen rechnet",
     "Genau eine neue KI-Applikation, freigeschaltet, mit Programm zum Datenholen (Python); zweimal von der App ohne Modell geladen: "
     "zuerst Gesamtobligo und NPL-Quote der alten Datei, nach dem Austausch die der neuen",
     {"dateien": ["ABN-AN_Kreditportfolio.csv"],
      "app": {"datei": "ABN-AN_Kreditportfolio.csv", "datei_alt": "ABN-AN_Kreditportfolio.csv", "datei_neu": "ABN-AN_Kreditportfolio_neu.csv", "referenz": "portfolio"},
      "nachrichten": [
          {"text": "Lege mir eine KI-Applikation »Portfolio-Kennzahlen« an, die bei jedem Neuladen ABN-AN_Kreditportfolio.csv in {arbeit} "
                   "mit einem Python-Programm ohne Modell neu einliest: Gesamtobligo, NPL-Quote (Obligo in Stage 3 durch Gesamtobligo, "
                   "in Prozent) und alle Kredite mit Kreditnr und Obligo als Tabelle. Probier das Programm aus und schalte sie gleich frei.",
           "skills": ["brain-ansichten"]}]}, models=BOTH, schwer=True, pruefe="p_app_aus_chat")
chat("zeitplan-aus-chat", "Automation aus dem Chat: der Covenant-Check jeden Werktag um 7 Uhr",
     "Eine neue Ausführung der KI-Applikation »Abnahme Covenant-Check« mit Zeitplan Montag bis Freitag 7:00 und ihre Automation; "
     "nichts sonst",
     {"vorbereitung": "covenants", "nachrichten": [
         {"text": "Meine KI-Applikation »Abnahme Covenant-Check« soll ab jetzt jeden Werktag um 7 Uhr früh automatisch neu laden. "
                  "Richte das bitte ein, ich bin einverstanden."}]}, pruefe="p_zeitplan_chat")


def app_steps(name, extra):
    return [{"fenster": True}, {"klicke": "KI-Applikationen", "linkes": True}, {"warte_auf_text": name, "max_s": 30},
            {"klicke": name}] + extra


V1 = P.ref("portfolio")["kennzahlen"][0][1]
V2 = P.ref("portfolio", neu=True)["kennzahlen"][0][1]
NPL1 = P.ref("portfolio")["kennzahlen"][1][1]
NO_WORDS = [{"pruefe_nicht": w} for w in ("JSON", "daten.json", "holen.py", "brain-ansicht", "Traceback", "undefined", "local:abn")]

out = [
    {"id": "vor-ansichten", "title": "Voraussetzung: Plugin Ansichten, Skills, Prüfung und KI-Applikationen in der App",
     "platforms": "both", "requires": [], "limit_s": 90, "schaetzung_s": 20,
     "expected": "KI-Applikationen in der App mit Ansichten; Skill brain-ansichten mit Version des Plugins, brain-agenten nicht aus; "
                 "ansichten.py prüft die drei Seiten der Abnahme als gültig; Demo-Bank genannt (für app-ereignis)",
     "code": "c_vor"},
    {"id": "gui-app-seite", "title": "Fenster: Seite einer KI-Applikation – Kennzahlen, Herunterladen, keine Wörter des Programms",
     "platforms": "both", "requires": ["host"], "limit_s": 150, "schaetzung_s": 70,
     "expected": "Kachel »Abnahme Kreditportfolio«, Seite mit Gesamtobligo %s € und NPL-Quote; »Herunterladen« bietet »Als Excel« "
                 "und »Als PDF«; nirgends JSON, Dateinamen des Programms oder Kennungen; Ansehen startet keinen Lauf" % thousands(V1),
     "code": "gui", "pruefe": "p_app_seite", "args": {"vorbereitung": "portfolio"},
     "schritte": app_steps("Abnahme Kreditportfolio", [{"warte_auf_text": "Gesamtobligo", "max_s": 20}, {"pruefe_text": thousands(V1)},
                                                       {"pruefe_text": "NPL-Quote"}] + NO_WORDS +
                           [{"klicke": "Herunterladen", "rolle": "Knopf"}, {"warte_auf_text": "Als PDF", "max_s": 10},
                            {"pruefe_text": "Als Excel"}, {"screenshot": "herunterladen"}, {"taste": "escape"}])},
    {"id": "gui-app-neu-laden", "title": "Fenster: »Neu laden« einer KI-Applikation nach neuen Daten",
     "platforms": "both", "requires": ["host"], "limit_s": 180, "schaetzung_s": 80,
     "expected": "Vorher Gesamtobligo %s €; nach »Neu laden« %s € (zwei Kredite mehr), die alte Zahl nicht mehr; genau ein neuer Lauf "
                 "ohne Modell, zwei Stände (alt und neu, beide mit den richtigen Zahlen), Aufbau der Seite unverändert" % (thousands(V1), thousands(V2)),
     "code": "gui", "pruefe": "p_app_neu_laden", "args": {"vorbereitung": "portfolio-neu"},
     "schritte": app_steps("Abnahme Kreditportfolio", [{"warte_auf_text": "Gesamtobligo", "max_s": 20}, {"pruefe_text": thousands(V1)},
                                                       {"screenshot": "vorher"}, {"klicke": "Neu laden", "rolle": "Knopf"},
                                                       {"warte_auf_text": thousands(V2), "max_s": 90}, {"pruefe_nicht": thousands(V1)},
                                                       {"screenshot": "nachher"}])},
    {"id": "gui-app-automatisch", "title": "Fenster: »Automatisch aktualisieren« – regelmäßig, auf der Seite der KI-Applikation",
     "platforms": "both", "requires": ["host"], "limit_s": 180, "schaetzung_s": 70,
     "expected": "Knopf »Automatisch aktualisieren« bietet »Regelmäßig …« und »Wenn etwas passiert …«; der Bogen »Automatisch "
                 "aktualisieren« speichert eine Ausführung mit Zeitplan; die Seite zeigt die Zeile »Regelmäßig: …« mit »Ändern«; "
                 "eine Automation mit diesem Zeitplan; nach dem Löschen ist sie weg",
     "code": "gui", "pruefe": "p_app_automatisch", "args": {"vorbereitung": "portfolio"},
     "schritte": app_steps("Abnahme Kreditportfolio", [{"warte_auf_text": "Gesamtobligo", "max_s": 20},
                                                       {"klicke": "Automatisch aktualisieren", "rolle": "Knopf"},
                                                       {"warte_auf_text": "Wenn etwas passiert", "max_s": 10}, {"screenshot": "menue"},
                                                       {"klicke": "Regelmäßig", "letztes": True}, {"warte_auf_text": "Speichern", "max_s": 10},
                                                       {"screenshot": "bogen"}, {"klicke": "Speichern", "rolle": "Knopf"},
                                                       {"warte_auf_text": "Regelmäßig:", "max_s": 20}, {"pruefe_text": "Ändern"}] + NO_WORDS +
                          [{"screenshot": "zeile"}])},
    {"id": "app-zeitplan-covenant", "title": "Automation: täglicher Covenant-Check zur Minute, »Nur melden, wenn« Verletzungen, nichts doppelt",
     "platforms": "both", "requires": [], "limit_s": 330, "lang": "wartet auf die Minute des Zeitplans (bis 3 Minuten) und danach 70 s, ob er doppelt läuft",
     "schaetzung_s": 240,
     "expected": "Ausführung mit Zeitplan zur übernächsten Minute: Automation mit genau diesem Zeitplan; zur Minute ein Lauf ohne Modell "
                 "(Auslöser Zeitplan), Stand mit genau den 5 Verletzungen, KI-Applikation als gemeldet; kein zweiter Lauf; nach dem Löschen ist die Automation weg",
     "code": "c_zeitplan", "args": {"vorbereitung": "covenants"}},
    {"id": "app-ereignis-demo-bank", "nur_rhapsody": "die App lässt die Automation von einem Chat mit dem Vorgabemodell Rhapsody anlegen", "title": "Automation über ein MCP-Ereignis: Portfolio neu laden bei jeder neuen Buchung der Demo-Bank",
     "platforms": "both", "requires": ["router"], "limit_s": 420, "lang": "die App lässt die Automation von einem Chat mit dem Modell anlegen; danach wartet der Fall auf die nächste Buchung des Simulators",
     "schaetzung_s": 300,
     "expected": "Ausführung »Wenn etwas passiert« (Demo-Bank, Neue Buchung): Automation bei diesem Ereignis; mindestens ein Lauf mit Auslöser "
                 "Ereignis, sein Stand mit den richtigen Zahlen; so viele Läufe, wie die Automation zählt, keiner zweimal; ohne Demo-Bank übersprungen",
     "code": "c_ereignis"},
    {"id": "app-daten-kaputt", "title": "KI-Applikation: Programm liefert kaputte Daten – Lauf scheitert verständlich, alter Stand bleibt",
     "platforms": "both", "requires": [], "limit_s": 150, "schaetzung_s": 40,
     "expected": "Lauf fehlgeschlagen mit »Die Daten passen nicht zur Seite …« (ohne Wörter des Programms); derselbe eine Stand bleibt; "
                 "»Letzter Fehler« an der KI-Applikation", "code": "c_daten_kaputt"},
    {"id": "app-faehigkeiten", "title": "Fähigkeiten und Rechte: KI-Applikation startet nicht ohne ihren Skill oder ihre Sammlung",
     "platforms": "both", "requires": [], "limit_s": 120, "schaetzung_s": 30,
     "expected": "Skill »Erklären« aus: »Braucht den Skill „Erklären“, der auf diesem Gerät aus ist.«; fehlende Sammlung: »Die Sammlung „…“ "
                 "gibt es auf diesem Gerät nicht.«; kein Lauf startet; danach die Stufe wie vorher", "code": "c_faehigkeiten"},
    {"id": "teilen-pruefung", "title": "Teilen mit dem Team: fehlerhafte Seite und private Sammlung werden vor dem Router abgewiesen",
     "platforms": "both", "requires": ["router"], "limit_s": 150, "schaetzung_s": 60,
     "expected": "Einreichen für Team »Abnahme Wissen«: fehlerhafte Seite → »Die Seite der KI-Applikation ist fehlerhaft.«; private Sammlung "
                 "(Wissen der KI-Applikation) → »Die Sammlung „Abnahme Ansichten privat“ sehen andere nicht.«; beim Router nichts eingereicht",
     "code": "c_teilen_pruefung"},
    {"id": "teilen-pruefung-faehigkeiten", "title": "Teilen mit dem Team: private Sammlung in »Fähigkeiten und Rechte« (Vertrag 2.2) wird abgewiesen",
     "platforms": "both", "requires": ["router"], "limit_s": 150, "schaetzung_s": 60,
     "expected": "Eine KI-Applikation, deren Fähigkeiten eine private Sammlung nennen, wird beim Einreichen abgewiesen wie eine mit "
                 "»knowledge« (ab Brain Setup 0.26.1)",
     "code": "c_teilen_pruefung", "args": {"faehigkeiten": True}},
    {"id": "teilen-team-freigeben", "title": "Teilen mit dem Team: einreichen, als Verantwortliche freigeben, auf dem Gerät als Team-KI-Applikation, löschen",
     "platforms": "both", "requires": ["router"], "limit_s": 400, "lang": "der Abgleich der Agenten vom Router kommt einmal je Minute, hin und zurück",
     "schaetzung_s": 200,
     "expected": "Einreichung offen für Team »Abnahme Wissen«; freigegeben erscheint sie auf dem Gerät als KI-Applikation des Teams mit derselben "
                 "Seite; beim Router gelöscht verschwindet sie wieder", "code": "c_teilen_team"},
]

for model in BOTH:  # komplex: stays with Rhapsody
    s = SHORT[model]
    out.append({"id": "gui-kundengespraech-%s" % s, "title": "KI-Applikation im Fenster: Kundengespräch vorbereiten (%s)" % chatfall.MODEL_NAME[model],
                "platforms": "both", "requires": ["router", "pii", "host"], "limit_s": 420 if model == "rhapsody-4.1" else 600,
                "lang": "das Modell liest vier Dateien und schreibt die Daten der KI-Applikation", "schaetzung_s": 200 if model == "rhapsody-4.1" else 420,
                "expected": "»Neu laden« mit der vorbelegten Kundennummer ABN-K-10427: ein Lauf mit dem Modell; der Stand hat die 3 Konten "
                            "(Summe 87.643,35 €), die 6 Depotpositionen (Depotwert wie nachgerechnet) und den Antrag KA-2031-0101 – nichts von "
                            "anderen Kunden, keine Platzhalter",
                "code": "gui", "pruefe": "p_kundentermin", "args": {"vorbereitung": "kunde", "app_modell": model},
                "schritte": app_steps("Abnahme Kundengespräch", [{"warte_auf_text": "Neu laden", "max_s": 20},
                                                                  {"klicke": "Neu laden", "rolle": "Knopf", "oeffnet": "Kundennummer"}, {"warte_auf_text": "Kundennummer", "max_s": 15},
                                                                  {"klicke": "Neu laden", "rolle": "Knopf", "letztes": True},
                                                                  {"warte_auf_text": "Wird geladen", "max_s": 15, "optional": True},
                                                                  {"warte_bis_weg": "Wird geladen", "max_s": 540 if model == "canto-4" else 360},
                                                                  {"warte_auf_text": "Summe der Konten", "max_s": 20}, {"screenshot": "stand"}])})
    if model == modellwahl.KOMPLEX:
        out[-1]["komplex"] = True

for id, title, expected, args, models, schwer, pruefe in CHATS:
    for short in models:
        model = modellwahl.cloud(short, id in KOMPLEX)
        steps = chatfall.window_steps(dict(args, modell=model))
        if args.get("pii") == "ask":
            # the review comes when the message is sent; »Schützen«: every row masked, for all chats
            at = next(i for i, st in enumerate(steps) if "nachricht" in st) + 1
            steps[at:at] = [{"warte_auf_text": "PII-Prüfung", "max_s": 60}, {"screenshot": "pii-pruefung"}, {"pii_antwort": "Schützen"}]
        c = {"id": "chat-%s-%s" % (id, SHORT[short]), "title": "%s (%s)" % (title, chatfall.MODEL_NAME[model]),
             "platforms": "both", "requires": ["router", "pii", "host"], "expected": expected, "code": "gui", "pruefe": pruefe,
             "args": dict(args, modell=model), "schritte": steps}
        if model == modellwahl.KOMPLEX:
            c["komplex"] = True
        if args.get("pii_werte_arten"):
            # skipped when none of these types is masked: then no review comes (lib/pii_arten.py)
            c["pii_arten"] = list(dict.fromkeys(args["pii_werte_arten"]))
        rounds = len(args["nachrichten"])
        if model == "canto-4":
            c["limit_s"] = min(600, 360 + 120 * rounds + (60 if schwer else 0))
            c["lang"] = "Canto rechnet lokal; Datei lesen, Ansicht schreiben und prüfen brauchen mehrere Minuten"
            c["schaetzung_s"] = 240 * rounds + (90 if schwer else 0)
        else:
            c["limit_s"] = min(600, 180 + 120 * rounds + (60 if schwer else 0))
            c["lang"] = "im Fenster: neuer Chat, Ordner, Modell vor der Antwort; Datei lesen und die Ansicht prüfen"
            c["schaetzung_s"] = 120 * rounds + (60 if schwer else 0)
        out.append(c)

# the pii case's view: its own figures (the typed transfers), not a reference of the files
for c in out:
    for m in (c.get("args") or {}).get("nachrichten") or []:
        if (m.get("ansicht") or {}).get("skip"):
            m["ansicht"] = {"referenz": "verdacht", "namen": ["Henrietta Grubhofer-Nakamura"]}
chatfall.write_cases(os.path.join(HERE, "faelle.json"), out)
print(len(out))
