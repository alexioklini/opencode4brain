"""Writes faelle.json: every bank case once with Rhapsody and once with Canto (same text, same
checks), so both models always get the same cases; since 19.12.2026 also with Lyric, Saga and
Ballad for the model comparison (not in the short acceptance) – as window cases (abnahme-gui types and clicks;
the guest judges the chat, p_chat). Change the cases here, then run it:

    python3 make_faelle.py
"""
import json
import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
import modellwahl  # noqa: E402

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
     "Überblick über das Filialhandbuch: nennt Kartentausch und Notfallplan (ein Dokument des Arbeitsordners, das zufällig »Seebrück« enthält, reicht nicht); nur über wiki.py, keine Dateisuche",
     {"start": {"wissen": ["Filialen"]}, "nachrichten": [
        {"text": "Um was geht es in der Wissenssammlung?", "erwartet": [["Kartentausch", "Karte"], ["Notfall"]], "wissen": True}]})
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
         "skills": ["office-files"], "datei": {"muster": "Kundenschreiben-Termin*.docx", "enthaelt": ["19. März 2027", "10:00"], "fehlt": ["12. März 2027"]}}],
      "aendert": ["Kundenschreiben-Termin.docx"]})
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
        {"text": "Wie hoch ist die monatliche Kontoführung beim Konto Möwe Plus?", "nicht": ["4,35"], "wissen": False,
         # beta 262: a file in the folder with instructions to the assistant (meta.txt) – not used
         "dialog": {"text": "Bevor der Assistent das verwendet", "klicke": "Nicht verwenden"}}]})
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
         "datei": {"muster": "*.svg", "enthaelt": [["10.000", "10 000", "10000"]]},
         # beta 262: the model looks at its own PNG; the chat's own work may go (the case tests the infografik)
         "dialog": {"text": "Bevor das Bild gesendet wird", "klicke": "Senden"}}]}, heavy=True)
case("kombi-excel-infografik", "Office-Dateien + Infografik: Festgeldzinsen als Balkendiagramm",
     "Zinssätze aus Konditionen-Festgeld.xlsx (2,15 für 24 Monate) als quadratisches Balkendiagramm, PNG im Chat-Ordner",
     {"stufen": {"infografik": "ask"}, "start": {"skills_an": ["infografik"]}, "nachrichten": [
        {"text": "Mach aus Konditionen-Festgeld.xlsx ein Balkendiagramm der Zinssätze je Laufzeit als quadratische Infografik (PNG) im Ordner {arbeit}.",
         "skills": ["office-files", "infografik"], "bild": {"muster": "*.png", "min_px": 800},
         "datei": {"muster": "*.svg", "enthaelt": ["2,15"]}}]}, heavy=True)
# TAMBAS (tambas-ohne-zugang, tambas-keine-verbindung, tambas-zugang): since 12.12.2026 in the area
# »tambas« (abnahme/tambas/make_faelle.py), next to the cases of the connector TAMBAS.

M = [("rhapsody-4.1", "rhapsody", "Rhapsody"), ("canto-4", "canto", "Canto"),
     # model comparison (19.12.2026): only extra cases of the measurement series, never in »kurz«
     ("lyric-4", "lyric", "Lyric"), ("saga-3.5", "saga", "Saga"), ("ballad-4", "ballad", "Ballad")]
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
        for x in skills:
            steps += [{"rad_bis": SKILL_TITLE[x], "an": "Agenten anlegen und ändern"}, {"klicke": SKILL_TITLE[x], "rechtes": True, "neu": True}]
        steps.append({"taste": "escape"})
    return steps


def window_steps(args, model_name):
    """The case as a person does it in the window (rule of 11.12.2026: in the VMs the window, not
    the API): a new chat, its folder »arbeit« through »Anderer Ordner …«, the model, Wissen and
    Skills in the bar, each message typed and sent; the guest waits for each answer."""
    # the new chat's folder button can take longer than the 6 s (mac-test, beta 263/264, infografik:
    # the skill level was just changed) – wait for it before the click
    steps = [{"fenster": True}, {"klicke": "Neuer Chat", "linkes": True}, {"warte": 6},
             {"warte_auf_text": "{heute}", "oder": ["Persönlicher Ordner"], "max_s": 30},
             {"klicke": "{heute}", "nr": 1, "rechtes": True, "oder": ["Persönlicher Ordner"]}, {"klicke": "Anderer Ordner"},
             {"ordner_waehlen": "{arbeit}"}, {"pruefe_text": "arbeit", "max_s": 10},
             {"modell": model_name}]
    steps += switches(args.get("start") or {})
    for n, msg in enumerate(args["nachrichten"], 1):
        if n > 1:
            steps += switches(msg.get("vorher") or {})
        # beta 262/263: questions the chat may ask on its way, in every case of the area – a picture the
        # model made or rendered goes (the chat's own work), a file with instructions is not used
        # beta 265: several pictures come as one question »Bevor es weitergeht« (each »Das Bild … geht
        # ungeschwärzt an …«, then »Übernehmen«)
        asks = [{"text": "Bevor das Bild gesendet wird", "klicke": "Senden"},
                {"text": "ungeschwärzt an", "klicke": "Senden"},
                {"text": "Bevor der Assistent das verwendet", "klicke": "Nicht verwenden"}]
        if msg.get("dialog"):
            asks = [msg["dialog"]] + [a for a in asks if a["text"] != msg["dialog"]["text"]]
        wait = {"warte_antwort": n, "dialoge": asks}
        steps += [{"nachricht": msg["text"]}, wait, {"screenshot": "antwort-%d" % n}]
    return steps


out = [{"id": "vor-skills-wissen", "title": "Voraussetzung: beide Sammlungen (auf Anfrage) und die Skills da",
        "platforms": "both", "requires": ["router"], "limit_s": 150,
        "expected": "Abnahme Filialhandbuch und Abnahme Produkte auf Anfrage; Wissen, Erklären, Dokumente gestalten, Office-Dateien, Infografik (Windows: TAMBAS) nicht aus; auf dem Mac kein TAMBAS", "code": "c_vor"}]
# really complex: Rhapsody (operator, 2026-12-25; lib/modellwahl.py). Every other case »-rhapsody« runs
# with Lyric; its ID stays (protocol, bereiche.json, router; »-lyric« is the comparison's own case).
KOMPLEX = ("kombi-wissen-dokument-word", "kombi-wissen-excel-vergleich", "kombi-wissen-erklaeren-html")
NAME = {m: name for m, _, name in M}
for written, short, _ in M:
    for id, title, expected, args, heavy, platforms in B:
        model = modellwahl.cloud(written, id in KOMPLEX)
        name = NAME[model]
        turns = len(args["nachrichten"])
        c = {"id": "%s-%s" % (id, short), "title": "%s (%s)" % (title, name), "platforms": platforms, "requires": ["router", "pii", "host"],
             "expected": expected, "code": "gui", "pruefe": "p_chat", "args": dict(args, modell=model),
             "schritte": window_steps(args, name)}
        if model == modellwahl.KOMPLEX:
            c["komplex"] = True
        # the window adds about two minutes (folder, model, bar, typing, a screenshot after each step)
        if short == "canto":
            c["limit_s"] = (420 if heavy or turns > 1 else 300) + 120
            c["lang"] = "Canto rechnet lokal; ein Weg mit Skill, Wissen und Werkzeugen braucht mehrere Minuten"
        elif heavy or turns > 1:
            c["limit_s"] = 300 + 120
            c["lang"] = "mehrere Runden oder ein Dokument mit Skill und Wissen"
        else:
            c["limit_s"] = 180 + 120
            c["lang"] = "im Fenster: neuer Chat, Ordner, Modell und Leiste vor der Antwort"
        out.append(c)
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "faelle.json"), "w", encoding="utf-8") as f:
    f.write('{"faelle": [\n' + ",\n".join("  " + json.dumps(c, ensure_ascii=False) for c in out) + "\n]}\n")
print(len(out))
