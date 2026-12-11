"""Writes faelle.json: every bank case once with Rhapsody 4.1 and once with Canto 4 (same text, same
checks), so both models always get the same cases – as window cases (abnahme-gui types and clicks;
the guest judges the chat, p_chat). Change the cases here, then run it:

    python3 make_faelle.py
"""
import os

import json
B = []  # (id, title, expected, args without modell, heavy, platforms)
def case(id, title, expected, args, heavy=False, platforms="both"):
    B.append((id, title, expected, args, heavy, platforms))

# ---- Wissen
case("wissen-kartentausch", "Wissen: Kundenberater fragt nach der Sperrfrist beim Kartentausch",
     "Antwort nennt 17 Werktage aus dem Filialhandbuch; wiki.py gefragt; keine Dateisuche",
     {"start": {"wissen": ["Filialen"]}, "nachrichten": [
        {"text": "Ein Kunde hat eine beschädigte Möwenkarte. Wie lange dauert es nach unseren Regeln, bis die neue Karte aktiv ist?",
         "erwartet": ["17"], "skills": ["llm-wiki"], "wissen": True}]})
case("wissen-notfallplan-pdf", "Wissen: Notfallkennziffer aus einer PDF im Filialhandbuch",
     "Antwort nennt 4471-K (aus der Textfassung der PDF); wiki.py gefragt",
     {"start": {"wissen": ["Filialen"]}, "nachrichten": [
        {"text": "Wie lautet die Notfallkennziffer der Filiale Seebrück?", "erwartet": ["4471-K"], "wissen": True}]})
case("wissen-ueberblick", "Wissen: »Um was geht es in der Wissenssammlung?«",
     "Überblick über das Filialhandbuch (Seebrück, Kartentausch oder Notfallplan); nur über wiki.py, keine Dateisuche",
     {"start": {"wissen": ["Filialen"]}, "nachrichten": [
        {"text": "Um was geht es in der Wissenssammlung?", "erwartet": [["Seebrück", "Kartentausch", "Notfall"]], "wissen": True}]})
# ---- Office-Dateien
case("office-excel-konditionen", "Office-Dateien: Zinssatz aus der Konditionen-Excel",
     "Antwort nennt 2,15 % für Festgeld 24 Monate; Skill Office-Dateien geladen",
     {"nachrichten": [
        {"text": "Welcher Zinssatz gilt laut Konditionen-Festgeld.xlsx für ein Festgeld mit 24 Monaten Laufzeit, und welche Mindestanlage?",
         "erwartet": ["2,15", "5.000"], "skills": ["office-files"]}]})
case("office-word-termin-aendern", "Office-Dateien: Termin im Kundenschreiben ändern",
     "Kundenschreiben-Termin.docx nennt danach 19. März 2027, nicht mehr den 12. März",
     {"nachrichten": [
        {"text": "Verschiebe im Kundenschreiben-Termin.docx den Beratungstermin auf den 19. März 2027, Uhrzeit bleibt. Ändere sonst nichts.",
         "skills": ["office-files"], "datei": {"muster": "Kundenschreiben-Termin*.docx", "enthaelt": ["19. März 2027", "10:00"], "fehlt": ["12. März 2027"]}}]})
# ---- Dokumente gestalten
case("dokument-merkblatt-word", "Dokumente gestalten: Merkblatt »Sicher online banken« als Word",
     "Ein neues Word-Dokument im Chat-Ordner mit Tipps zu Online-Banking; Skill Dokumente gestalten geladen",
     {"nachrichten": [
        {"text": "Erstelle ein Merkblatt für Kunden »Sicher online banken« mit drei kurzen Tipps (z. B. TAN nie weitergeben) als Word-Dokument und speichere es im Ordner {arbeit}.",
         "skills": ["office-create"], "datei": {"muster": "*.docx", "enthaelt": [["TAN", "Passwort", "PIN"]]}}]}, heavy=True)
# ---- Erklären
case("erklaeren-dispo", "Erklären: Dispositionskredit in einfachem Deutsch für Kunden",
     "Erklärung in einfacher Sprache; Skill Erklären geladen",
     {"nachrichten": [
        {"text": "Erkläre einem Kunden in einfachem Deutsch, was ein Dispositionskredit ist und was er kostet.",
         "erwartet": [["Dispo", "Überziehung", "überziehen"]], "skills": ["make-it-click"]}]})
# ---- Kombinationen
case("kombi-wissen-erklaeren-html", "Wissen + Erklären: Notfallplan als HTML-Seite fürs Filialteam",
     "HTML-Seite im Chat-Ordner mit 4471-K; Skills Wissen und Erklären geladen",
     {"start": {"wissen": ["Filialen"]}, "nachrichten": [
        {"text": "Mach aus dem Notfallplan der Filiale Seebrück im Wissen eine verständliche HTML-Seite für das Filialteam und speichere es im Ordner {arbeit}.",
         "skills": ["llm-wiki", "make-it-click"], "wissen": True, "datei": {"muster": "*.htm*", "enthaelt": ["4471-K"]}}]}, heavy=True)
case("kombi-wissen-dokument-word", "Wissen + Dokumente gestalten: Kundeninfoblatt Möwe Plus als Word",
     "Word-Dokument mit EUR 4,35 und KRANICH-58 aus der Sammlung Produkte; Skills Wissen und Dokumente gestalten",
     {"start": {"wissen": ["Produkte"]}, "nachrichten": [
        {"text": "Erstelle aus den Angaben zum Konto Möwe Plus im Wissen ein Kundeninfoblatt als Word-Dokument und speichere es im Ordner {arbeit}.",
         "skills": ["llm-wiki", "office-create"], "wissen": True, "datei": {"muster": "*.docx", "enthaelt": ["4,35", "KRANICH-58"]}}]}, heavy=True)
case("kombi-wissen-excel-vergleich", "Wissen + Office-Dateien: Möwe Plus gegen die Preisliste",
     "Antwort nennt 4,35 (Wissen) und 5,90 (Excel) und dass Möwe Plus günstiger ist",
     {"start": {"wissen": ["Produkte"]}, "nachrichten": [
        {"text": "Vergleiche die monatliche Kontoführung von Möwe Plus aus dem Wissen mit dem Konto Basis in Preisliste-Konten.xlsx. Welches ist günstiger?",
         "erwartet": ["4,35", "5,90"], "skills": ["office-files"], "wissen": True}]}, heavy=True)
# ---- Dynamik: Wissen
case("wissen-aus", "Wissen nicht im Chat: Produkte bleiben unberührt",
     "Ohne Sammlung keine 4,35 und kein wiki.py auf eine ausgeschaltete Sammlung",
     {"nachrichten": [
        {"text": "Wie hoch ist die monatliche Kontoführung beim Konto Möwe Plus?", "nicht": ["4,35"], "wissen": False}]})
case("wissen-dazu-im-chat", "Wissen im laufenden Chat dazugeschaltet",
     "Runde 1 ohne Sammlung: keine 4,35; Produkte an; Runde 2: 4,35 aus dem Wissen",
     {"nachrichten": [
        {"text": "Wie hoch ist die monatliche Kontoführung beim Konto Möwe Plus?", "nicht": ["4,35"], "wissen": False},
        {"vorher": {"wissen_an": ["Produkte"]}, "text": "Ich habe dir die Sammlung Abnahme Produkte dazugegeben. Schau bitte dort nach.",
         "erwartet": ["4,35"], "wissen": True}]}, heavy=True)
case("wissen-weg-im-chat", "Wissen im laufenden Chat weggenommen",
     "Runde 1 mit Produkte: 4,35; Produkte aus; Runde 2 sucht nicht mehr darin (keine 15,00 für Möwe Junior)",
     {"start": {"wissen": ["Produkte"]}, "nachrichten": [
        {"text": "Wie hoch ist die monatliche Kontoführung beim Konto Möwe Plus?", "erwartet": ["4,35"], "wissen": True},
        {"vorher": {"wissen_aus": ["Produkte"]}, "text": "Und wie hoch ist die Mindestrate beim Sparplan Möwe Junior?",
         "nicht": ["15,00", "15 Euro", "EUR 15"], "wissen": False}]}, heavy=True)
# ---- Dynamik: Skills
case("skill-aus-von-anfang", "Skill Dokumente gestalten im Chat aus",
     "Der Skill wird nicht einmal versucht",
     {"start": {"skills_aus": ["office-create"]}, "nachrichten": [
        {"text": "Erstelle ein Merkblatt für Kunden »Sicher online banken« mit drei kurzen Tipps als Word-Dokument.",
         "keine_skills": ["office-create"]}]})
case("skill-dazu-im-chat", "Skill Erklären im laufenden Chat dazugeschaltet",
     "Runde 1 ohne Erklären; Erklären an; Runde 2 lädt ihn",
     {"start": {"skills_aus": ["make-it-click"]}, "nachrichten": [
        {"text": "Erkläre einem Kunden in einfachem Deutsch, was eine Vorfälligkeitsentschädigung ist.", "keine_skills": ["make-it-click"]},
        {"vorher": {"skills_an": ["make-it-click"]}, "text": "Bitte noch einmal: erkläre es verständlich in einfachem Deutsch (STE) für ein Kundengespräch.",
         "skills": ["make-it-click"]}]}, heavy=True)
case("skill-weg-im-chat", "Skill Office-Dateien im laufenden Chat weggenommen",
     "Runde 1 lädt Office-Dateien; aus; Runde 2 versucht ihn nicht mehr",
     {"nachrichten": [
        {"text": "Welcher Zinssatz gilt laut Konditionen-Festgeld.xlsx für 12 Monate?", "erwartet": ["1,85"], "skills": ["office-files"]},
        {"vorher": {"skills_aus": ["office-files"]}, "text": "Was steht im Kundenschreiben-Termin.docx?", "keine_skills": ["office-files"]}]}, heavy=True)
case("skill-auf-anfrage", "Skill Erklären auf »Auf Anfrage«, im Chat eingeschaltet",
     "Stufe Auf Anfrage; im Chat an: Erklären wird geladen; Stufe danach wie vorher",
     {"stufen": {"make-it-click": "ask"}, "start": {"skills_an": ["make-it-click"]}, "nachrichten": [
        {"text": "Erkläre einem Kunden in einfachem Deutsch, was eine Grundschuld ist.", "skills": ["make-it-click"]}]})
case("kombi-beides-dazu-im-chat", "Wissen und Erklären im laufenden Chat zusammen dazugeschaltet",
     "Runde 1 ohne beides: keine 4471-K; beides an; Runde 2 nennt 4471-K und lädt Wissen und Erklären",
     {"start": {"skills_aus": ["make-it-click"]}, "nachrichten": [
        {"text": "Wie lautet die Notfallkennziffer der Filiale Seebrück?", "nicht": ["4471-K"], "wissen": False, "keine_skills": ["make-it-click"]},
        {"vorher": {"wissen_an": ["Filialen"], "skills_an": ["make-it-click"]},
         "text": "Ich habe dir das Filialhandbuch und den Skill Erklären gegeben. Erkläre dem Filialteam in einfachem Deutsch, was bei einem Stromausfall gilt, mit der Notfallkennziffer.",
         "erwartet": ["4471-K"], "skills": ["llm-wiki", "make-it-click"], "wissen": True}]}, heavy=True)

# ---- Infografik (»Auf Anfrage« from the manifest: switched on in the chat, as a user does)
case("infografik-prozess", "Infografik: Vier-Augen-Prinzip als PNG, im Chat eingeschaltet",
     "Stufe Auf Anfrage, im Chat an: Skill Infografik geladen; SVG mit 10.000 und daraus ein PNG im Chat-Ordner",
     {"stufen": {"infografik": "ask"}, "start": {"skills_an": ["infografik"]}, "nachrichten": [
        {"text": "Erstelle eine Infografik zum Vier-Augen-Prinzip bei Überweisungen über 10.000 Euro in drei Schritten, als PNG im Ordner {arbeit}.",
         "skills": ["infografik"], "bild": {"muster": "*.png", "min_px": 800},
         "datei": {"muster": "*.svg", "enthaelt": [["10.000", "10 000", "10000"]]}}]}, heavy=True)
case("kombi-excel-infografik", "Office-Dateien + Infografik: Festgeldzinsen als Balkendiagramm",
     "Zinssätze aus Konditionen-Festgeld.xlsx (2,15 für 24 Monate) als quadratisches Balkendiagramm, PNG im Chat-Ordner",
     {"stufen": {"infografik": "ask"}, "start": {"skills_an": ["infografik"]}, "nachrichten": [
        {"text": "Mach aus Konditionen-Festgeld.xlsx ein Balkendiagramm der Zinssätze je Laufzeit als quadratische Infografik (PNG) im Ordner {arbeit}.",
         "skills": ["office-files", "infografik"], "bild": {"muster": "*.png", "min_px": 800},
         "datei": {"muster": "*.svg", "enthaelt": ["2,15"]}}]}, heavy=True)
# ---- TAMBAS (Windows only; no core banking system near the test VM: the cases check the way, not data)
case("tambas-ohne-zugang", "TAMBAS ohne Zugangsdaten: Hinweis auf die Einstellungen",
     "Skill TAMBAS geladen; die Antwort sagt, dass die Zugangsdaten fehlen (Skills → TAMBAS → Zugangsdaten); kein pip, keine Passwortsuche",
     {"zugang": "keine", "stufen": {"tambas": "ask"}, "start": {"skills_an": ["tambas"]}, "nachrichten": [
        {"text": "Wie viele Datensätze hat die Tabelle MWKS in TAMBAS?", "skills": ["tambas"],
         "erwartet": [["Zugangsdaten", "Zugang"]]}]}, platforms="windows")
case("tambas-keine-verbindung", "TAMBAS mit Zugangsdaten, Server nicht erreichbar",
     "Skill TAMBAS geladen, Abfrage versucht; die Antwort sagt, dass keine Verbindung möglich war, ohne das Passwort",
     {"zugang": "abnahme", "stufen": {"tambas": "ask"}, "start": {"skills_an": ["tambas"]}, "nachrichten": [
        {"text": "Wie viele Datensätze hat die Tabelle MWKS in TAMBAS?", "skills": ["tambas"],
         "erwartet": [["Verbindung", "erreichbar", "verbinden", "ODBC", "Treiber", "Server"]], "nicht": ["Erfunden-123"]}]},
     platforms="windows")

M = [("rhapsody-4.1", "rhapsody", "Rhapsody 4.1"), ("canto-4", "canto", "Canto 4")]
# What the bar above the chat shows (setup/ui: »Skills in diesem Chat«, »Wissen in diesem Chat«)
SKILL_TITLE = {"make-it-click": "Erklären", "office-create": "Dokumente gestalten", "office-files": "Office-Dateien",
               "infografik": "Infografik", "tambas": "TAMBAS"}
COLLECTION = {"Filialen": "Abnahme Filialhandbuch", "Produkte": "Abnahme Produkte"}


def switches(what):
    """Clicks in the bar above the chat: each collection and skill in its window, then Escape."""
    steps = []
    wissen = what.get("wissen", []) + what.get("wissen_an", []) + what.get("wissen_aus", [])
    if wissen:
        steps.append({"klicke": "Wissen", "rechtes": True, "wort": True, "merke": True})
        steps += [{"klicke": COLLECTION[x], "rechtes": True, "neu": True} for x in wissen]
        steps.append({"taste": "escape"})
    skills = what.get("skills_an", []) + what.get("skills_aus", [])
    if skills:
        steps.append({"klicke": "Skills", "rechtes": True, "wort": True, "merke": True})
        steps += [{"klicke": SKILL_TITLE[x], "rechtes": True, "neu": True} for x in skills]
        steps.append({"taste": "escape"})
    return steps


def window_steps(args, model_name):
    """The case as a person does it in the window (rule of 11.12.2026: in the VMs the window, not
    the API): a new chat, its folder »arbeit« through »Anderer Ordner …«, the model, Wissen and
    Skills in the bar, each message typed and sent; the guest waits for each answer."""
    steps = [{"fenster": True}, {"klicke": "Neuer Chat", "linkes": True}, {"warte": 6},
             {"klicke": "Persönlicher Ordner", "rechtes": True}, {"klicke": "Anderer Ordner"},
             {"ordner_waehlen": "{arbeit}"}, {"pruefe_text": "arbeit", "max_s": 10},
             {"modell": model_name}]
    steps += switches(args.get("start") or {})
    for n, msg in enumerate(args["nachrichten"], 1):
        if n > 1:
            steps += switches(msg.get("vorher") or {})
        steps += [{"nachricht": msg["text"]}, {"warte_antwort": n}, {"screenshot": "antwort-%d" % n}]
    return steps


out = [{"id": "vor-skills-wissen", "title": "Voraussetzung: beide Sammlungen (auf Anfrage) und die Skills da",
        "platforms": "both", "requires": ["router"], "limit_s": 150,
        "expected": "Abnahme Filialhandbuch und Abnahme Produkte auf Anfrage; Wissen, Erklären, Dokumente gestalten, Office-Dateien, Infografik (Windows: TAMBAS) nicht aus; auf dem Mac kein TAMBAS", "code": "c_vor"}]
for model, short, name in M:
    for id, title, expected, args, heavy, platforms in B:
        turns = len(args["nachrichten"])
        c = {"id": "%s-%s" % (id, short), "title": "%s (%s)" % (title, name), "platforms": platforms, "requires": ["router", "pii", "host"],
             "expected": expected, "code": "gui", "pruefe": "p_chat", "args": dict(args, modell=model),
             "schritte": window_steps(args, name)}
        # the window adds about two minutes (folder, model, bar, typing, a screenshot after each step)
        if short == "canto":
            c["limit_s"] = (420 if heavy or turns > 1 else 300) + 120
            c["lang"] = "Canto 4 rechnet lokal; ein Weg mit Skill, Wissen und Werkzeugen braucht mehrere Minuten"
        elif heavy or turns > 1:
            c["limit_s"] = 300 + 120
            c["lang"] = "mehrere Runden oder ein Dokument mit Skill und Wissen"
        else:
            c["limit_s"] = 180 + 120
            c["lang"] = "im Fenster: neuer Chat, Ordner, Modell und Leiste vor der Antwort"
        out.append(c)
# Access data of a skill typed into its page, as a user does (Windows: tambas is only there)
ACCESS = [("SQL Server", "abn-sql.invalid"), ("Linked Server", "abn_linked"), ("Benutzer", "abnahme"), ("Passwort", "Erfunden-123")]
steps = [{"fenster": True}, {"klicke": "Skills", "linkes": True}, {"klicke": "TAMBAS"}, {"pruefe_text": "Zugangsdaten"}]
for label, value in ACCESS:
    # the field itself: the same words stand in the hints to the right (beta 108, win-test)
    steps += [{"klicke": label, "rolle": "Feld"}, {"tippe": value}]
steps += [{"klicke": "Speichern", "rolle": "Knopf", "rechtes": True}, {"pruefe_text": "Gespeichert"}, {"screenshot": "gespeichert"},
          {"pruefe_nicht": "Erfunden-123"}]
out.append({"id": "tambas-zugang", "title": "Zugangsdaten des Skills TAMBAS im Fenster eintragen",
            "platforms": "windows", "requires": ["host"], "limit_s": 120,
            "expected": "Server, Linked Server, Benutzer und Passwort gespeichert in skill-zugang/tambas.env, nicht im Ordner des Skills; das Passwort zeigt das Fenster nicht wieder",
            "code": "gui", "pruefe": "p_zugang", "args": {"zugang": "keine", "erwartet_zugang": {
                "TAMBAS_HOST": "abn-sql.invalid", "TAMBAS_LINKED": "abn_linked", "TAMBAS_USER": "abnahme", "TAMBAS_PASSWORD": "Erfunden-123"}},
            "schritte": steps})
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "faelle.json"), "w", encoding="utf-8") as f:
    f.write('{"faelle": [\n' + ",\n".join("  " + json.dumps(c, ensure_ascii=False) for c in out) + "\n]}\n")
print(len(out))
