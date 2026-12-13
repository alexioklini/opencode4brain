"""Data program (fetch) of the KI-Applikation »Abnahme Covenant-Check« (invented test data): reads the
first sheet of ABN-AN_Covenants.xlsx (standard library only) and marks each borrower against the
limits of the loan contract: DSCR at least 1.20, leverage at most 3.50, equity ratio at least 25 %."""
import json
import os
import re
import zipfile

with zipfile.ZipFile("ABN-AN_Covenants.xlsx") as z:
    xml = z.read("xl/worksheets/sheet1.xml").decode("utf-8")
rows = []
for row in re.findall(r"<row[^>]*>(.*?)</row>", xml, re.S):
    cells = []
    for c in re.findall(r"<c [^>]*?(?:/>|>.*?</c>)", row, re.S):
        t = re.search(r"<t[^>]*>(.*?)</t>", c, re.S)
        v = re.search(r"<v>(.*?)</v>", c)
        cells.append(t.group(1) if t else float(v.group(1)) if v else None)
    if cells and isinstance(cells[0], str) and cells[0].startswith("KR-") and len(cells) >= 5:
        rows.append(cells[:5])
out = []
for nr, name, dscr, lev, ek in rows:
    broken = dscr < 1.20 or lev > 3.50 or ek < 25.0
    out.append({"kreditnr": nr, "kreditnehmer": name, "dscr": dscr, "verschuldungsgrad": lev, "ek_quote": ek,
                "verletzt": broken, "ampel": "bad" if broken else "ok"})
with open(os.environ["BRAIN_DATEN"], "w", encoding="utf-8") as f:
    json.dump({"covenants": out}, f, ensure_ascii=False)
