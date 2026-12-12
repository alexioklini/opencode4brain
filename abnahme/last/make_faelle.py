"""Writes faelle.json of the area »last«: brain-mail with the large invented mailbox and calendar
(mail-kalender/last: 20 000 mails, 2 000 appointments), one case per step of the measurement
(messen.py plan()), each with its time limit and the counts of mail-kalender/last/README.md.
Change the steps here, then run it:

    python3 make_faelle.py
"""
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
LIMIT_S = 2.0   # owner, 2026-12-12: every step ≤ 2 s on both systems (mail, calendar, reading one mail)
RUNS = 3        # each step three times; the median counts (one run when it hits brain-mail's time limit)

# (step of messen.py, title, expected count or None, »mehr« expected (more than --max) or None)
STEPS = [
    ("pruefen", "brain-mail prüft Postfach und Kalender", None, None),
    ("mail-ordner", "Mail-Ordner auflisten", None, None),
    ("suchen-text", "Mails mit einem Wort im Betreff (30 Tage)", 3, None),
    ("suchen-von", "Mails eines Absenders (30 Tage)", 1, None),
    ("suchen-betreff", "Mails nach Betreff (30 Tage)", 5, None),
    ("suchen-keiner", "Suche ohne Treffer (30 Tage)", 0, None),
    ("ungelesen", "Ungelesene Mails (30 Tage)", 20, True),
    ("mail-lesen", "Eine Mail lesen", 1, None),
    ("suchen-von-jahr", "Mails eines Absenders über ein Jahr", 20, True),
    ("suchen-keiner-jahr", "Suche ohne Treffer über ein Jahr", 0, None),
    ("termine-tag", "Termine eines Tages", 14, None),
    ("termine-woche", "Termine einer Woche", 50, True),
    ("termine-monat", "Termine eines Monats (höchstens 200)", 200, True),
    ("frei-tag", "Freie Zeiten eines Tages", 3, None),
]


def expected(count, more):
    text = "Antwort in höchstens %s s (Median aus %d Läufen)" % (("%g" % LIMIT_S).replace(".", ","), RUNS)
    if count is not None:
        text += ", %d %s" % (count, "Treffer und mehr vorhanden" if more else "Treffer")
    return text


out = [{"id": "vor-last", "title": "Voraussetzung: brain-mail und die Lastdaten (20 000 Mails, 2 000 Termine)",
        "platforms": "both", "requires": [], "limit_s": 120,
        "expected": "brain-mail bereit, Testsperre auf den Lastdaten an, Ordner Brain-Last da; fehlen die Lastdaten "
                    "(Windows: Outlook nicht mit dem Profil Brain-Last), wird übersprungen mit dem, was zu tun ist",
        "code": "c_vor"}]
for step, title, count, more in STEPS:
    out.append({"id": step, "title": "%s – unter Last" % title, "platforms": "both", "requires": [],
                # three runs of at most 2 s each pass well inside; one run into brain-mail's own limit
                # (150 s on a Mac) ends the case with that one run
                "limit_s": 180, "expected": expected(count, more), "code": "c_schritt",
                "args": {"schritt": step, "grenze_s": LIMIT_S, "laeufe": RUNS, "anzahl": count, "mehr": more},
                "screenshot": False})

with open(os.path.join(HERE, "faelle.json"), "w", encoding="utf-8") as f:
    json.dump({"hinweis": "Geschrieben von make_faelle.py – dort ändern.", "faelle": out}, f, ensure_ascii=False, indent=1)
    f.write("\n")
print("%d Fälle" % len(out))
