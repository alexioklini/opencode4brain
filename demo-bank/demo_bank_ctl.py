#!/usr/bin/env python3
"""Steuert die laufende Demo-Bank auf diesem Rechner (für Vorführungen).

  demo_bank_ctl.py ereignis <art>     löst sofort etwas aus:
        buchung · grosse-buchung · ueberziehung · kundenaenderung · neuer-kunde · neues-konto · kurssprung · handel
  demo_bank_ctl.py status             Stand des Dienstes
  demo_bank_ctl.py zuruecksetzen      alles zurück auf die Ausgangsdaten

Spricht nur mit dem Dienst auf 127.0.0.1 (Port: --port oder DEMO_BANK_PORT, sonst 8770) und weist
sich mit der Datei steuerung.token aus dem Datenordner aus (~/.demo-bank oder DEMO_BANK_HOME).
"""
import json
import os
import sys
import urllib.error
import urllib.request
from pathlib import Path

ARTEN = ["buchung", "grosse-buchung", "ueberziehung", "kundenaenderung", "neuer-kunde", "neues-konto", "kurssprung", "handel"]


def main(argv):
    port = os.environ.get("DEMO_BANK_PORT", "8770")
    if "--port" in argv:
        i = argv.index("--port")
        port, argv = argv[i + 1], argv[:i] + argv[i + 2:]
    if argv[:1] == ["ereignis"] and len(argv) == 2 and argv[1] in ARTEN:
        auftrag = {"aktion": "ereignis", "art": argv[1]}
    elif argv in (["status"], ["zuruecksetzen"]):
        auftrag = {"aktion": argv[0]}
    else:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    ordner = Path(os.environ.get("DEMO_BANK_HOME", "~/.demo-bank")).expanduser()
    try:
        token = (ordner / "steuerung.token").read_text(encoding="utf-8").strip()
    except OSError:
        print(f"Keine Datei steuerung.token in {ordner}: Läuft der Dienst?", file=sys.stderr)
        return 1
    request = urllib.request.Request(f"http://127.0.0.1:{port}/steuerung", data=json.dumps(auftrag).encode(),
                                     headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            antwort = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as fehler:
        print(f"Der Dienst lehnt ab (HTTP {fehler.code}).", file=sys.stderr)
        return 1
    except OSError as fehler:
        print(f"Der Dienst antwortet nicht auf Port {port}: {fehler}", file=sys.stderr)
        return 1
    print(json.dumps(antwort, ensure_ascii=False))
    return 0 if antwort.get("ok") else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
