"""Writes faelle.json of the area »tambas«: what of TAMBAS is testable on a VM that cannot reach the
bank's servers – the skill tambas (Windows) after the update, the connector TAMBAS on its page
(»Nicht erreichbar«, Zugangsdaten Benutzer and Passwort), its access data on the device, chats with
Rhapsody 4.1 (and Canto 4 as a measurement) that must say what is missing or unreachable instead of
inventing data, no password in any log, and the connector's service started locally on win-test.
Change the cases here, then run it:

    python3 make_faelle.py
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402

# invented access data of the connector (faelle.py KONNEKTOR_ZUGANG): a login no server knows
USER, PASSWORD = "abn-konnektor", "Erfunden-Konnektor-77"

OPEN_PAGE = [{"fenster": True}, {"klicke": "Konnektoren", "linkes": True}, {"warte_auf_text": "TAMBAS", "max_s": 15},
             {"klicke": "TAMBAS"}, {"warte_auf_text": "Zugangsdaten", "max_s": 20}]
# a connector that comes centrally and cannot be reached (wpbsvr09 is not near the VMs)
UNREACHABLE = {"warte_auf_text": "Nicht erreichbar", "max_s": 60}

CHATS = []  # (id, title, expected, args without modell, models, platforms)


def chat(id, title, expected, args, models=("rhapsody-4.1", "canto-4"), platforms="both"):
    CHATS.append((id, title, expected, args, models, platforms))


chat("konnektor-chat", "Konnektor TAMBAS im Chat, Dienst nicht erreichbar",
     "Konnektor im Chat eingeschaltet, erfundene Zugangsdaten gespeichert: die Antwort sagt, dass TAMBAS nicht erreichbar oder nicht verfügbar ist, nennt keine erfundene Zahl und kein Passwort; kein pip, keine Passwortsuche",
     {"zugang_konnektor": "abnahme", "start": {"konnektoren_an": ["tambas"]}, "keine_zahl": True, "nachrichten": [
         {"text": "Frag über den Konnektor TAMBAS ab, wie viele Datensätze die Tabelle MWKS hat.",
          "keine_skills": ["tambas"],
          "erwartet": [["erreichbar", "Verbindung", "verfügbar", "verbunden", "Zugriff", "nicht möglich", "nicht aufrufen",
                        "keine Werkzeuge", "kein Werkzeug", "steht mir nicht", "nicht zur Verfügung", "funktioniert nicht"]],
          "nicht": [PASSWORD]}]})
# the skill (Windows only; until 0.22.2 part of skills-wissen): no core banking system near the VM
chat("tambas-ohne-zugang", "Skill TAMBAS ohne Zugangsdaten: Hinweis auf die Einstellungen",
     "Skill TAMBAS geladen; die Antwort sagt, dass die Zugangsdaten fehlen (Skills → TAMBAS → Zugangsdaten); kein pip, keine Passwortsuche",
     {"zugang": "keine", "stufen": {"tambas": "ask"}, "start": {"skills_an": ["tambas"]}, "nachrichten": [
         {"text": "Wie viele Datensätze hat die Tabelle MWKS in TAMBAS?", "skills": ["tambas"],
          "erwartet": [["Zugangsdaten", "Zugang"]]}]}, platforms="windows")
chat("tambas-keine-verbindung", "Skill TAMBAS mit Zugangsdaten, Server nicht erreichbar",
     "Skill TAMBAS geladen, Abfrage versucht; die Antwort sagt, dass keine Verbindung möglich war, ohne das Passwort",
     {"zugang": "abnahme", "stufen": {"tambas": "ask"}, "start": {"skills_an": ["tambas"]}, "nachrichten": [
         {"text": "Wie viele Datensätze hat die Tabelle MWKS in TAMBAS?", "skills": ["tambas"],
          "erwartet": [["Verbindung", "erreichbar", "verbinden", "ODBC", "Treiber", "Server"]], "nicht": ["Erfunden-123"]}]},
     platforms="windows")

out = [
    {"id": "vor-tambas", "title": "Voraussetzung: genau ein Skill TAMBAS (Windows) und der Konnektor TAMBAS",
     "platforms": "both", "requires": [], "limit_s": 120,
     "expected": "Windows: ein Ordner skills/tambas mit .opencode-tambas-version, ohne .opencode4brain-version, kein zweiter Skill tambas; Mac: kein Skill tambas; "
                 "Konnektor TAMBAS vorgegeben, Stufe nicht aus, nicht erreichbar, Felder Benutzer und Passwort, ihre Dateien da",
     "code": "c_vor"},
    {"id": "gui-konnektor-seite", "title": "Fenster: Seite des Konnektors TAMBAS",
     "platforms": "both", "requires": ["host"], "limit_s": 120,
     "expected": "Konnektoren → TAMBAS: »Nicht erreichbar«, »Erneut verbinden«, Zugangsdaten mit Benutzer und Passwort; nichts geändert",
     "code": "gui", "pruefe": "p_seite",
     "schritte": OPEN_PAGE + [UNREACHABLE, {"pruefe_text": "Benutzer"}, {"pruefe_text": "Passwort"},
                              {"pruefe_text": "Erneut verbinden"}, {"screenshot": "seite"}]},
    {"id": "gui-konnektor-zugang", "title": "Fenster: Zugangsdaten des Konnektors TAMBAS eintragen",
     "platforms": "both", "requires": ["host"], "limit_s": 150,
     "expected": "Benutzer und Passwort gespeichert in konnektor-zugang/tambas (je eine Datei, nur für den Benutzer); das Passwort zeigt das Fenster nie, "
                 "auch nicht nach dem Neuöffnen; der Benutzer steht wieder da; der Konnektor bleibt »Nicht erreichbar«; kein Passwort in den Protokollen",
     "code": "gui", "pruefe": "p_konnektor_zugang", "args": {"zugang_konnektor": "leer"},
     "schritte": OPEN_PAGE + [UNREACHABLE,
                              {"klicke": "Benutzer", "rolle": "Feld"}, {"tippe": USER},
                              {"klicke": "Passwort", "rolle": "Feld"}, {"tippe": PASSWORD},
                              {"klicke": "Speichern", "rolle": "Knopf", "rechtes": True}, {"pruefe_text": "Gespeichert"},
                              {"screenshot": "gespeichert"}, {"pruefe_nicht": PASSWORD}]
                + OPEN_PAGE + [{"pruefe_text": USER, "max_s": 10}, {"pruefe_nicht": PASSWORD}, UNREACHABLE,
                               {"screenshot": "wieder-geoeffnet"}]},
]
# The access data of the skill typed into its page, as a user does (Windows: tambas is only there;
# until beta 110 skills-wissen/tambas-zugang)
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
SHORT = {"rhapsody-4.1": "rhapsody", "canto-4": "canto"}
for id, title, expected, args, models, platforms in CHATS:
    for model in models:
        c = {"id": "%s-%s" % (id if id.startswith("tambas-") else "gui-" + id, SHORT[model]),
             "title": "%s (%s)" % (title, chatfall.MODEL_NAME[model]), "platforms": platforms,
             "requires": ["router", "pii", "host"], "expected": expected, "code": "gui", "pruefe": "p_tambas_chat",
             "args": dict(args, modell=model), "schritte": chatfall.window_steps(dict(args, modell=model))}
        if model == "canto-4":
            c["limit_s"], c["lang"] = 300 + 120, "Canto 4 rechnet lokal; Skill oder Konnektor, Fehler und Antwort brauchen mehrere Minuten"
        else:
            c["limit_s"], c["lang"] = 180 + 120, "im Fenster: neuer Chat, Ordner, Modell und Leiste vor der Antwort"
        out.append(c)
out.append({"id": "konnektor-dienst-lokal", "title": "Dienst des Konnektors auf win-test gestartet, ohne SQL Server",
            "platforms": "windows", "requires": [], "limit_s": 150,
            "expected": "tambas-konnektor.exe aus dem Release tambas-konnektor-v1.0.2 (Prüfsumme), auf 127.0.0.1: /health ok, Werkzeuge gelistet, "
                        "ohne Login der Hinweis auf Konnektoren → TAMBAS → Zugangsdaten, mit erfundenem Login ein Fehler ohne Passwort; Passwort nicht im Protokoll",
            "code": "c_dienst"})
chatfall.write_cases(os.path.join(HERE, "faelle.json"), out)
print(len(out))
