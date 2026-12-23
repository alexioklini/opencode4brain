"""Writes faelle.json of the area »projekte« (docs/setup.md, »Projekte«, Beta 283). Change the cases
here, then run it:

    python3 make_faelle.py
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import chatfall  # noqa: E402

NAME = "ABN Projekt"
CASES = [
    {"id": "projekt-team", "title": "Projekt: je Team des Nutzers ein Basisprojekt mit gemeinsamem Ordner", "platforms": "both", "requires": [],
     "limit_s": 60, "schaetzung_s": 10, "code": "c_team",
     "expected": "Für jedes Team des angemeldeten Nutzers gibt es ein Projekt mit dem Namen des Teams, dem Ordner <Basis>/Projekte/<Team>, eigenem Unterordner je Chat und sonst "
                 "Standardeinstellungen; ein neues Projekt bekommt seinen Ordner beim Speichern, leer geht er beim Löschen mit"},
    {"id": "basisordner", "title": "Basisordner: anderer Ordner für neue Projekte und Chats, zurück zur Vorgabe", "platforms": "both", "requires": [],
     "limit_s": 60, "schaetzung_s": 10, "code": "c_basis",
     "expected": "Neue Chats und Projekte entstehen im gewählten Ordner, vorhandene bleiben; ein Ordner, den es nicht gibt, wird abgelehnt; danach gilt wieder die Vorgabe"},
    {"id": "projekt-einstellungen", "title": "Projekt: neuer Chat mit allen Einstellungen, Rückweg Chat → Projekt, Standardprojekt", "platforms": "both", "requires": [],
     "limit_s": 120, "schaetzung_s": 25, "code": "c_einstellungen",
     "expected": "Der neue Chat hat Ordner, weiteren Ordner (nur lesen), Modell und Denken, Skill an und aus, DSGVO automatisch und Belege aus wie das Projekt; "
                 "»aus Chat« ergibt dieselben Einstellungen; »Neuer Chat« beginnt im Standardprojekt; Chats ohne Projekt bleiben wie bisher"},
    {"id": "projekt-chat", "title": "Projekt: die Einstellungen wirken ab der ersten Nachricht (weiterer Ordner nur lesen)", "platforms": "both", "requires": ["pii"],
     "limit_s": 180, "schaetzung_s": 60, "code": "c_chat",
     "expected": "Der Chat liest einen Satz aus dem weiteren Ordner und legt dort keine Datei an"},
    {"id": "projekt-verwalten", "title": "Projekt: verschieben, archivieren und wiederherstellen, löschen allein und mit allen Chats", "platforms": "both", "requires": [],
     "limit_s": 180, "schaetzung_s": 30, "code": "c_verwalten",
     "expected": "Verschieben ändert keine Einstellung; Archivieren blendet Projekt und Chats aus, Wiederherstellen bringt genau sie zurück; "
                 "Löschen allein lässt die Chats, mit Chats kommen sie in den Papierkorb; Dateien im Projektordner bleiben"},
    {"id": "gui-projekt", "title": "Fenster: Projekt anlegen, Chat hineinverschieben, Liste links", "platforms": "both", "requires": ["host"],
     "limit_s": 180, "schaetzung_s": 80, "code": "gui", "pruefe": "p_fenster",
     "expected": "»Neu« öffnet die Seite des Projekts; nach »Speichern« steht es links; ein neuer Chat lässt sich über »Kein Projekt« hineinverschieben und steht dann darunter",
     "schritte": [{"fenster": True}, {"warte_auf_text": "Projekte", "max_s": 20},
                  # by its exact name: »linkes« took »Neuer Chat« (win-test, Beta 285), and so did »Neu« alone when
                  # the guest gave no elements (mac-test, Beta 286) – then the text recognition reads »+ Neu«
                  {"klicke": "+ Neu", "oder": ["Neu"]}, {"warte_auf_text": "Neues Projekt", "max_s": 15},
                  {"warte_auf_text": "Arbeitsordner", "max_s": 20}, {"screenshot": "seite"},
                  {"klicke": "Name", "rechtes": True, "wort": True}, {"tippe": NAME}, {"klicke": "Speichern", "rechtes": True},
                  {"warte_bis_weg": "Neues Projekt", "max_s": 20}, {"warte_auf_text": NAME, "max_s": 10}, {"screenshot": "liste"},
                  {"klicke": "Neuer Chat", "linkes": True}, {"warte": 5}, {"klicke": "Kein Projekt", "rechtes": True},
                  {"warte_auf_text": "Projekt dieses Chats", "max_s": 10}, {"screenshot": "menue"}, {"klicke": NAME, "rechtes": True},
                  {"warte_bis_weg": "Kein Projekt", "max_s": 20}, {"screenshot": "verschoben"}]},
]

if __name__ == "__main__":
    chatfall.write_cases(os.path.join(HERE, "faelle.json"), CASES)
