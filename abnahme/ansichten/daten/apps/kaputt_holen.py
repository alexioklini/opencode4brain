"""Data program of the KI-Applikation »Abnahme Kreditportfolio (kaputte Daten)«: writes an amount as
text, which the page does not accept – the run must fail and the state before it stay."""
import json
import os

with open(os.environ["BRAIN_DATEN"], "w", encoding="utf-8") as f:
    json.dump({"kredite": [{"kreditnr": "KR-31001", "kreditnehmer": "Almtaler Holzbau GmbH", "branche": "Bau", "filiale": "Filiale Almblick",
                            "obligo": "viel", "sicherheitenwert": 1, "ltv": 1, "stage": 1}]}, f)
