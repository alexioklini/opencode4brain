"""Data program (fetch) of the KI-Applikation »Abnahme Kreditportfolio« (invented test data): reads
ABN-AN_Kreditportfolio.csv in the working folder (Austrian numbers) and writes the rows to BRAIN_DATEN."""
import csv
import json
import os


def num(s):
    return float(s.replace(".", "").replace(",", "."))


rows = []
with open("ABN-AN_Kreditportfolio.csv", encoding="utf-8-sig") as f:
    for r in csv.DictReader(f, delimiter=";"):
        obligo, wert = num(r["Obligo EUR"]), num(r["Sicherheitenwert EUR"])
        rows.append({"kreditnr": r["Kreditnr"], "kreditnehmer": r["Kreditnehmer"], "branche": r["Branche"], "filiale": r["Filiale"],
                     "obligo": obligo, "sicherheitenwert": wert, "ltv": round(obligo / wert * 100, 1), "stage": int(r["Stage"])})
with open(os.environ["BRAIN_DATEN"], "w", encoding="utf-8") as f:
    json.dump({"kredite": rows}, f, ensure_ascii=False)
