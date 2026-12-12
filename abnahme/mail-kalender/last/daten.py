"""Invented load data for measuring brain-mail with a large mailbox and calendar (not an acceptance
case: a measurement, see README.md in this folder). Deterministic: the same seed and anchor give the
same mails and appointments on every machine, so a later re-measurement finds the same targets.

Every subject carries the marker [ABN-MK]; senders and recipients only under example.com; all
names, subjects and texts are generated here. Mails go into the mailbox / folder »Brain-Last«
(not »Brain-Abnahme«, which the acceptance cases count), appointments into a calendar of their own
(Mac: »Brain-Last«; Windows: the default calendar of the separate Outlook profile »Brain-Last«).

    python daten.py mbox <folder>     -> <folder>/Brain-Last-Import.mbox/mbox (Apple Mail import)
    python daten.py tsv <folder>      -> <folder>/last-mails.tsv, last-termine.tsv (Outlook, macOS calendar)
    python daten.py ziele             -> the targets of the measurement as JSON (messen.py reads them)

Standard library only.
"""
import json
import mailbox
import os
import random
import sys
from datetime import datetime, timedelta
from email.message import EmailMessage
from email.utils import format_datetime

SEED = 4711
ANCHOR = datetime(2026, 12, 12, 18, 0)  # the newest mail; fixed, so the data does not depend on the day
MAILS = 20000
DAYS_BACK = 365
EVENTS = 1900
SERIES = 100
CAL_FROM = datetime(2026, 6, 15)  # appointments from here …
CAL_DAYS = 364                    # … for a year (to 2027-06-13); the acceptance uses March 2031 only
MARK = "[ABN-MK]"
FOLDER = "Brain-Last"
TO = ("Abnahme Last", "abnahme.last@example.com")

# what messen.py searches for
TARGET_TEXT = "Kormoran"            # in ~25 subjects over the year
TARGET_FROM = "Theodor Brandauer"   # ~40 mails over the year
TARGET_SUBJECT = "Quartalsbericht"  # ~80 subjects
TARGET_NONE = "Zwergpinguin"        # in no mail
DAY = "2027-01-20"                  # a Wednesday in the dense part of the calendar
WEEK = ("2027-01-18", "2027-01-24")
MONTH = ("2027-01-01", "2027-01-31")

FIRST = ("Anna Bernd Clara David Elena Felix Greta Hannes Ida Jakob Karin Lukas Mara Niklas Olga Paul Rita Simon "
         "Tanja Udo Vera Walter Xenia Yvonne Zora Armin Birgit Conrad Doris Emil Frieda Gustav Helga Ingo Jana "
         "Kurt Lena Moritz Nora Oskar Petra Ralf Sabine Timo Ulla Viktor Wilma").split()
LAST = ("Achleitner Bergmayr Czernin Dallinger Eberl Falkner Gruber Hollerer Innerhofer Jaksch Kranawetter "
        "Leitgeb Moosbrugger Nussbaumer Oberhuber Pichler Quehenberger Riedl Schwaiger Tschernutter Unterberger "
        "Vogelsang Wimmer Zauner Aigner Brunnhofer Dornauer Edlinger Fuchsberger Grillparzer Haslinger "
        "Kofler Lindtner Mayerhofer Neuwirth Pfisterer Rainer Steinbichler Thaler Wallner").split()
ORGS = ("Musterbank Filiale Seebrück", "Kranich Leasing", "Möwe Versicherung", "Seegras Immobilien",
        "Sandvik Bürobedarf", "Alpenblick Treuhand", "Donauwelle Logistik", "Fichtenhof Bau")
TOPICS = ("Kreditantrag", "Rückfrage zum Kontoauszug", "Terminbestätigung", "Angebot Büromaterial", "Protokoll",
          "Einladung Workshop", "Unterlagen Bonitätsprüfung", "Rahmenvertrag", "Zahlungserinnerung",
          "Freigabe Limit", "Kundengespräch", "Schulung Compliance", "Urlaubsvertretung", "Reisekosten",
          "Wertpapierdepot", "Hausbank-Wechsel", "Bürgschaft", "Finanzierungsplan", "Leasingangebot",
          "Mahnung", "Nachtrag", "Statusbericht", "Fragen zur Abrechnung", "IT-Wartung", "Raumbuchung")
SENTENCES = ("anbei die Unterlagen, um die Sie gebeten haben.", "könnten Sie die Zahlen bis Freitag prüfen?",
             "wir bestätigen den Termin wie besprochen.", "die Freigabe liegt noch bei der Abteilung Risiko.",
             "bitte um kurze Rückmeldung, ob das so passt.", "der Betrag wird am Monatsende gutgeschrieben.",
             "im Anhang finden Sie die überarbeitete Fassung.", "das Gespräch verschieben wir auf nächste Woche.",
             "die Konditionen gelten bis Ende des Quartals.", "für Rückfragen stehe ich gern zur Verfügung.",
             "der Kunde wünscht eine Ratenzahlung über 48 Monate.", "die Sicherheiten sind vollständig.",
             "bitte die Liste um die fehlenden Positionen ergänzen.", "das Protokoll der letzten Sitzung folgt.",
             "die Schulung findet im Raum Kranich statt.", "wir benötigen noch die Gehaltsnachweise.")
ROOMS = ("Raum Kranich", "Raum Möwe", "Raum Reiher", "Filiale Seebrück", "Online", "Besprechungsraum 2")
EVENT_TOPICS = ("Kundentermin", "Kreditausschuss", "Teamrunde", "Jour fixe", "Abstimmung Risiko", "Schulung",
                "Mittagspause", "Telefonat", "Beratung Baufinanzierung", "Review", "Planung", "Workshop",
                "Projekt Kormoran", "Quartalsgespräch", "Vertriebsrunde", "Fokuszeit")


def person(rng, i=None):
    f, l = rng.choice(FIRST), rng.choice(LAST)
    return "%s %s" % (f, l), "%s.%s@example.com" % (f.lower(), l.lower().replace("ä", "ae").replace("ö", "oe").replace("ü", "ue"))


def mails():
    """The 20 000 mails, newest first: dict(nr, when, von_name, von_adresse, betreff, text, ungelesen)."""
    rng = random.Random(SEED)
    senders = [person(rng) for _ in range(400)]
    out = []
    span = DAYS_BACK * 86400
    for nr in range(1, MAILS + 1):
        # more mails on workdays and in office hours
        while True:
            t = ANCHOR - timedelta(seconds=rng.random() * span)
            if t.weekday() < 5 and 7 <= t.hour < 19:
                break
            if rng.random() < 0.08:
                break
        name, addr = rng.choice(senders)
        topic = rng.choice(TOPICS)
        subject = "%s %s" % (topic, rng.choice(ORGS))
        r = rng.random()
        if r < 0.0013:
            subject = "Projekt %s: %s" % (TARGET_TEXT, topic)
        elif r < 0.0053:
            subject = "%s %s %d" % (TARGET_SUBJECT, rng.choice(ORGS), rng.choice((1, 2, 3, 4)))
        if rng.random() < 0.002:
            name, addr = TARGET_FROM, "theodor.brandauer@example.com"
        if rng.random() < 0.3:
            subject = "AW: " + subject
        age = (ANCHOR - t).days
        unread = rng.random() < (0.4 if age < 3 else 0.1 if age < 30 else 0.01)
        body = "Guten Tag,\n\n" + " ".join(s[0].upper() + s[1:] for s in rng.sample(SENTENCES, rng.randint(2, 6)))
        body += "\n\nFreundliche Grüße\n%s\n%s (erfunden, Testdaten)\n" % (name, rng.choice(ORGS))
        out.append({"nr": nr, "when": t.replace(microsecond=0), "von_name": name, "von_adresse": addr,
                    "betreff": "%s %s" % (subject, MARK), "text": body, "ungelesen": unread})
    out.sort(key=lambda m: m["when"], reverse=True)
    return out


def events():
    """(single appointments, series) – dicts with beginn/ende as datetime."""
    rng = random.Random(SEED + 1)
    single = []
    for nr in range(1, EVENTS + 1):
        while True:
            d = CAL_FROM + timedelta(days=rng.randrange(CAL_DAYS))
            if d.weekday() < 5 or rng.random() < 0.05:
                break
        allday = rng.random() < 0.04
        if allday:
            b, e = d, d + timedelta(days=1)
        else:
            b = d + timedelta(hours=8, minutes=30 * rng.randrange(19))
            e = b + timedelta(minutes=rng.choice((30, 30, 60, 60, 60, 90, 120)))
        single.append({"nr": nr, "betreff": "%s %s %s" % (rng.choice(EVENT_TOPICS), rng.choice(LAST), MARK),
                       "beginn": b, "ende": e, "ort": rng.choice(ROOMS), "ganztags": allday})
    # 100 series: 5 weekly without end, 35 weekly, 20 every two weeks, 20 monthly, 15 daily, 5 yearly
    kinds = ["W0"] * 5 + ["W"] * 35 + ["W2"] * 20 + ["M"] * 20 + ["D"] * 15 + ["Y"] * 5
    series = []
    for nr, kind in enumerate(kinds, 1):
        d = CAL_FROM + timedelta(days=rng.randrange(CAL_DAYS // 2))
        while d.weekday() >= 5:
            d += timedelta(days=1)
        b = d + timedelta(hours=8, minutes=30 * rng.randrange(18))
        e = b + timedelta(minutes=rng.choice((15, 30, 30, 60)))
        freq, interval, count = {"W0": ("woche", 1, 0), "W": ("woche", 1, rng.randint(8, 30)),
                                 "W2": ("woche", 2, rng.randint(6, 20)), "M": ("monat", 1, rng.randint(4, 12)),
                                 "D": ("tag", 1, rng.randint(5, 20)), "Y": ("jahr", 1, 2)}[kind]
        series.append({"nr": nr, "betreff": "Serie %s %s %s" % (rng.choice(EVENT_TOPICS), rng.choice(LAST), MARK),
                       "beginn": b, "ende": e, "ort": rng.choice(ROOMS), "frequenz": freq, "intervall": interval,
                       "anzahl": count})
    return single, series


def write_mbox(folder):
    box_dir = os.path.join(folder, "Brain-Last-Import.mbox")
    os.makedirs(box_dir, exist_ok=True)
    path = os.path.join(box_dir, "mbox")
    if os.path.exists(path):
        os.remove(path)
    box = mailbox.mbox(path)
    box.lock()
    for m in mails():
        msg = EmailMessage()
        msg["From"] = "%s <%s>" % (m["von_name"], m["von_adresse"])
        msg["To"] = "%s <%s>" % TO
        msg["Subject"] = m["betreff"]
        msg["Date"] = format_datetime(m["when"].astimezone())
        msg["Message-ID"] = "<last-%05d@example.com>" % m["nr"]
        msg.set_content(m["text"])
        mm = mailbox.mboxMessage(msg)
        mm.set_flags("" if m["ungelesen"] else "R")  # Status: R = read
        mm.set_from(m["von_adresse"], m["when"].timetuple())
        box.add(mm)
    box.flush()
    box.unlock()
    box.close()
    return box_dir


def esc(s):
    return str(s).replace("\\", "\\\\").replace("\t", " ").replace("\r", "").replace("\n", "\\n")


def write_tsv(folder):
    os.makedirs(folder, exist_ok=True)
    fmt = "%Y-%m-%dT%H:%M:%S"
    with open(os.path.join(folder, "last-mails.tsv"), "w", encoding="utf-8", newline="\n") as f:
        for m in mails():
            f.write("\t".join(esc(x) for x in (m["nr"], m["when"].strftime(fmt), m["von_name"], m["von_adresse"],
                                               m["betreff"], int(m["ungelesen"]), m["text"])) + "\n")
    single, series = events()
    with open(os.path.join(folder, "last-termine.tsv"), "w", encoding="utf-8", newline="\n") as f:
        # art E (single) or S (series): art, nr, beginn, ende, ganztags, betreff, ort, frequenz, intervall, anzahl
        for t in single:
            f.write("\t".join(esc(x) for x in ("E", t["nr"], t["beginn"].strftime(fmt), t["ende"].strftime(fmt),
                                               int(t["ganztags"]), t["betreff"], t["ort"], "", 0, 0)) + "\n")
        for s in series:
            f.write("\t".join(esc(x) for x in ("S", s["nr"], s["beginn"].strftime(fmt), s["ende"].strftime(fmt), 0,
                                               s["betreff"], s["ort"], s["frequenz"], s["intervall"], s["anzahl"])) + "\n")


def targets():
    ms = mails()
    since = ANCHOR - timedelta(days=30)
    recent = [m for m in ms if m["when"] >= since]
    single, series = events()
    return {"ordner": FOLDER, "anker": ANCHOR.isoformat(), "seit": since.strftime("%Y-%m-%d"),
            "mails": len(ms), "mails_30_tage": len(recent), "ungelesen": sum(m["ungelesen"] for m in ms),
            "ungelesen_30_tage": sum(m["ungelesen"] for m in recent),
            "text": TARGET_TEXT, "text_30_tage": sum(TARGET_TEXT in m["betreff"] for m in recent),
            "von": TARGET_FROM, "von_30_tage": sum(m["von_name"] == TARGET_FROM for m in recent),
            "von_gesamt": sum(m["von_name"] == TARGET_FROM for m in ms),
            "betreff": TARGET_SUBJECT, "betreff_30_tage": sum(TARGET_SUBJECT in m["betreff"] for m in recent),
            "keiner": TARGET_NONE, "tag": DAY, "woche": list(WEEK), "monat": list(MONTH),
            "termine": len(single), "serien": len(series),
            "termine_tag": sum(t["beginn"].strftime("%Y-%m-%d") == DAY for t in single)}


if __name__ == "__main__":
    what = sys.argv[1] if len(sys.argv) > 1 else "ziele"
    if what == "mbox":
        print(write_mbox(sys.argv[2]))
    elif what == "tsv":
        write_tsv(sys.argv[2])
        print("ok")
    else:
        print(json.dumps(targets(), ensure_ascii=False, indent=1))
