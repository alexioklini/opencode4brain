"""Acceptance cases of »Belege« (docs/plan-belege-pruefen.md): the Standard-Prüfung after every
answer (the title bar's button »Belege«, its popover and the marker under the answer, src/belege.js) and »Gründlich prüfen« (the hidden agent
»Prüfer« with Lyric 4, the skill belege).

Every case: the window opens a new chat in <abn>/belege/arbeit (the invented files of daten/ copied
there), picks the model and sends the case's messages; the guest waits for each answer (gui_warte of
skills-wissen) and judges from the plugin's Belege log (<config>/opencode4brain/belege/<chat>.jsonl:
one entry per checked answer), the chat's stored messages and the files – not from the model's
words. »belegt« for a claim whose numbers are not in its quote is always a FEHLER.

The router side (only masked text reaches /v1/belege-check, »Meine Kosten«) cannot be seen from the
guest; the host looks at the router log when a case says so. Only invented data.
"""
import hashlib
import json
import os
import re
import shutil
import sys
import time
import urllib.parse
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import ordner  # noqa: E402
import runner  # noqa: E402

M = chatfall.load("belege")
DOCS = os.path.join(HERE, "daten")
FILES = ("quartalsbericht.pdf", "planung.xlsx", "bericht.docx", "notiz.md", "jahresbericht.md")
REPORT = re.compile(r"^Prüfbericht \d{2}\.\d{2}\.\d{4}( \(\d+\))?\.md$")
PARTS = ("## Nachgerechnet", "## Geprüft", "## Einschätzung")
# a number glued to a letter (»Q3«, »S2«, »A4«) is a name, not a figure – as in the plugin's belFacts
# (Beta 260 win streifen-canto: »4,35 Mio. Euro (Q3 2026)« was failed for the »3« of »Q3«)
NUMBER = re.compile(r"(?<!\w)\d+(?:[.,]\d+)*")
# the plugin's ID of the Prüfer and the model it must use (src/belege.js BEL_AGENT, pruefer.md)
AGENT, LYRIC = "pruefer", "lyric-4"


# ---- the Belege log ---------------------------------------------------------------------------------

def log_file(chat):
    name = re.sub(r"[^A-Za-z0-9_-]", "_", str(chat))[:120] + ".jsonl"
    return os.path.join(runner.config_dir(), "opencode4brain", "belege", name)


def bel_log(chat):
    """The chat's entries (belege.js createBelegelog: one JSON line each), oldest first."""
    out = []
    try:
        with open(log_file(chat), encoding="utf-8") as f:
            for line in f:
                try:
                    one = json.loads(line)
                except ValueError:
                    continue
                if isinstance(one, dict) and one.get("kind") == "pruefung":
                    out.append(one)
    except OSError:
        pass
    return out


def entry(rep, chat, seconds=120):
    """The newest entry, waited for: the check runs beside the chat after the answer."""
    end = time.time() + min(seconds, max(rep.left() - 10, 1))
    while True:
        found = bel_log(chat)
        if found or time.time() >= end:
            evidence(rep, chat)
            return found[-1] if found else None
        time.sleep(2)


def evidence(rep, chat):
    """Raw evidence before the case's cleanup deletes the chat: the Belege and Sicherheit logs and the
    chat's messages (with the Prüfer's sessions), masked, in ~/abnahme-beweise/<chat>/ – never under
    the abn folder, which the cleanup empties. Never changes a result."""
    try:
        out = os.path.join(os.path.expanduser("~"), "abnahme-beweise", re.sub(r"[^A-Za-z0-9_-]", "_", str(chat)))
        os.makedirs(out, exist_ok=True)
        base = os.path.join(runner.config_dir(), "opencode4brain")
        for kind in ("belege", "sicherheit"):
            src = os.path.join(base, kind, os.path.basename(log_file(chat)))
            if os.path.exists(src):
                with open(src, encoding="utf-8", errors="replace") as f:
                    text = f.read()
                with open(os.path.join(out, kind + ".jsonl"), "w", encoding="utf-8") as f:
                    f.write(runner.mask(text))
        # the Prüfer once said its order was missing without a try to read it (win-test, Beta 303): was it there?
        folder = os.path.join(M.work(), ".opencode", "work", "belege")
        orders = [{"datei": n, "bytes": os.path.getsize(os.path.join(folder, n)), "geaendert_ms": int(os.path.getmtime(os.path.join(folder, n)) * 1000)}
                  for n in sorted(os.listdir(folder))] if os.path.isdir(folder) else []
        with open(os.path.join(out, "auftragsdateien.json"), "w", encoding="utf-8") as f:
            json.dump(orders, f, ensure_ascii=False, indent=1)
        sessions = [chat] + [s.get("id") for s in children(chat) if s.get("id")]
        for sid in sessions:
            msgs = M.oc("GET", "/api/session/" + urllib.parse.quote(sid, safe="") + "/message")
            with open(os.path.join(out, "messages-%s.json" % sid), "w", encoding="utf-8") as f:
                f.write(runner.mask(json.dumps(msgs, ensure_ascii=False, indent=1)))
        rep.step("Beweise: %s" % out)
    except Exception as error:  # evidence only
        rep.step("Beweise nicht gesichert: %s" % error)


# a source named in brackets (»(quartalsbericht.pdf, S. 2)«) holds no figure of the claim, like the plugin's BEL_CITATION
CITATION = re.compile(r"\((?=[^()\n]{0,200}\))(?=[^()\n]*(?:\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?)\b|\b(?:S\.|Seite|Seiten|Zeile|Zelle|Blatt|Folie|Abschnitt|Absatz|Tabelle|Spalte)\s*[\dA-Z]))[^()\n]*\)", re.I)


def digits(text):
    """The numbers of a text as digits only (»4,35« and »4.35« alike), without a cited place."""
    text = CITATION.sub(" ", str(text or ""))
    return {re.sub(r"\D", "", n) for n in NUMBER.findall(str(text or "")) if len(re.sub(r"\D", "", n)) >= 1}


def derived(text):
    """Digits of figures in a claim that are worked out from two others in it (a − b = c, or the change
    in per cent), like the plugin's belDerived: they stand in no source and are not looked for."""
    vals = {}
    for n in NUMBER.findall(str(text or "")):
        d = re.sub(r"\D", "", n)
        try:
            vals[d] = float(n.replace(".", "").replace(",", ".") if "," in n else n)
        except ValueError:
            pass
    out = set()
    for c, vc in vals.items():
        for a, va in vals.items():
            for b, vb in vals.items():
                if len({a, b, c}) < 3 or vb == 0:
                    continue
                if abs(abs(va - vb) - vc) < 0.006 or abs(abs(va - vb) / vb * 100 - vc) < 0.06:
                    if vc < min(va, vb):
                        out.add(c)
    return out


def honest(rep, e):
    """No claim is »belegt« whose numbers are missing in its quote (the plan's hard rule): every number
    in the quote (with a second source »auch«, in both together), or a year shown as context from the same source (quote.kontext »2026: S. 1«)."""
    bad = []
    for a in (e or {}).get("aussagen") or []:
        if a.get("status") != "belegt":
            continue
        q = a.get("quote") or {}
        # a comparison of two sources: its numbers over the quote and the second source (»auch«) together
        quote = " ".join(x for x in (q.get("text") or "", (a.get("auch") or {}).get("text") or "") if x)
        context = {y for y in re.findall(r"\b((?:19|20)\d\d):", q.get("kontext") or "")}
        if not quote or not digits(a.get("text")) - derived(a.get("text")) <= digits(quote) | context:
            bad.append(a.get("text") or "?")
    rep.check("»belegt« ohne die Zahlen im Zitat (oder Jahr als Kontext)", "keine", "; ".join(x[:80] for x in bad) or "keine", not bad, component="app")
    return not bad


def show(rep, e):
    lines = []
    for a in (e or {}).get("aussagen") or []:
        q = a.get("quote") or {}
        place = ", ".join(x for x in ((q.get("path") or "").replace("\\", "/").split("/")[-1], "S. %s" % q["page"] if q.get("page") else "") if x)
        lines.append("%-12s %s%s%s" % (a.get("status"), (a.get("text") or "")[:110], "  ← " + place if place else "",
                                       " (%s)" % q["kontext"] if q.get("kontext") else ""))
        other = a.get("auch") or {}
        if other:
            where = ", ".join(x for x in ((other.get("path") or "").replace("\\", "/").split("/")[-1], "S. %s" % other["page"] if other.get("page") else "") if x)
            lines.append("%-12s %s ← %s" % ("  auch", other.get("status"), where))
    for f in (e or {}).get("dateien") or []:
        for b in f.get("befunde") or []:
            lines.append("Datei        %s: %s" % (os.path.basename(str(f.get("file") or "")), b.get("text")))
    rep.block("Belege: %s" % ((e or {}).get("summary") or (e or {}).get("status") or "kein Eintrag"), runner.mask("\n".join(lines) or "(leer)"))


def with_status(e, status, needle=None):
    return [a for a in (e or {}).get("aussagen") or [] if a.get("status") == status and (needle is None or needle in (a.get("text") or ""))]


# ---- the chats -------------------------------------------------------------------------------------

def chat_of(rep, job):
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % M.work(), "app")
        return None
    return job["chat"]


def children(chat):
    """The subagent sessions of the chat (the Prüfer runs as one)."""
    out = []
    for s in M.listed(M.oc("GET", "/api/session?limit=50&order=desc&archived=false")):
        if s.get("parentID") == chat:
            out.append(s)
    return out


def models(session_id):
    found = []
    for m in M.messages(session_id):
        if (m.get("type") or (m.get("info") or {}).get("role")) == "assistant":
            found.append(M.model_of(m))
    return [x for x in found if x]


def wait_report(rep, seconds):
    """The Prüfbericht in the chat's folder, waited for (the Prüfer writes it last)."""
    end = time.time() + min(seconds, max(rep.left() - 10, 1))
    while True:
        names = [n for n in os.listdir(M.work()) if REPORT.match(n)] if os.path.isdir(M.work()) else []
        if names or time.time() >= end:
            return os.path.join(M.work(), sorted(names)[-1]) if names else None
        time.sleep(3)


def digest(path):
    try:
        with open(path, "rb") as f:
            return hashlib.sha256(f.read()).hexdigest()
    except OSError:
        return None


def judge_pruefer(rep, chat, originals):
    """What every »Gründlich prüfen« leaves: the Prüfer as a child with Lyric 4 only, the report in
    three parts, the copies, the originals unchanged. → the report's text."""
    path = wait_report(rep, 240)
    evidence(rep, chat)
    rep.check("Prüfbericht", "im Ordner des Chats", os.path.basename(path) if path else "keiner", bool(path), component="app")
    kids = [s for s in children(chat) if (s.get("agent") or "") == AGENT] or children(chat)
    used = sorted({m for s in kids for m in models(s["id"])})
    rep.check("Prüfer", "eigene Sitzung des Agenten »pruefer«", "%d (%s)" % (len(kids), ", ".join(s.get("agent") or "?" for s in kids)) if kids else "keine",
              any((s.get("agent") or "") == AGENT for s in kids), component="app")
    rep.check("Modell des Prüfers", "nur Lyric 4", ", ".join(used) or "keins", bool(used) and all(LYRIC in m for m in used), component="app")
    for name, before in originals.items():
        rep.check("%s unverändert" % name, "gleiche Prüfsumme", "gleich" if digest(os.path.join(M.work(), name)) == before else "geändert",
                  digest(os.path.join(M.work(), name)) == before, component="app")
    text = ""
    if path:
        with open(path, encoding="utf-8", errors="replace") as f:
            text = f.read()
        missing = [p for p in PARTS if p not in text]
        rep.check("Teile des Berichts", "Nachgerechnet, Geprüft, Einschätzung", "fehlt: " + ", ".join(missing) if missing else "alle drei", not missing, component="model")
        rep.block("Prüfbericht (Anfang)", runner.mask(text[:1200]))
    return text


def copies():
    return sorted(n for n in os.listdir(M.work()) if "(geprüft)" in n) if os.path.isdir(M.work()) else []


def mentions(rep, text, what, pattern, component="model"):
    hit = re.search(pattern, text, re.I | re.S)
    rep.check("Bericht nennt " + what, "ja", "ja" if hit else "nein", bool(hit), component=component)


# ---- set-up and clean-up ----------------------------------------------------------------------------

def GUI_FILES(fall):
    return []  # vorher copies the files into the chat's folder (arbeit), not into the guest folder


def vorher(app, rep, fall):
    before = chatfall.setup(M, app, rep, fall)
    for name in FILES:
        shutil.copyfile(os.path.join(DOCS, name), os.path.join(M.work(), name))
    rep.step("Dateien in %s: %s" % (M.work(), ", ".join(FILES)))
    before["originale"] = {n: digest(os.path.join(M.work(), n)) for n in FILES}
    return before


def nachher(app, rep, fall, before):
    for chat in list(M.STATE["chats"]):
        for sid in [chat] + [s["id"] for s in safe_children(chat)]:
            try:
                os.remove(log_file(sid))
            except OSError:
                pass
    M.nachher(app, rep, fall, before)
    ordner.entferne(M.work())


def safe_children(chat):
    try:
        return children(chat)
    except RuntimeError:
        return []


def aufraeumen_reste(say):
    """--aufraeumen: the chat folder of a case that broke off (its chats go with the others)."""
    return ordner.reste(M.work())


gui_vorher = M.gui_vorher
gui_warte = M.gui_warte


def gui_job(app, rep, fall, prev):
    """The window's chat (skills-wissen), with the originals' checksums from the preparation."""
    job = M.gui_job(app, rep, fall, prev)
    if job is not None:
        job["originale"] = ((prev or {}).get("settings") or {}).get("originale") or {}
    return job


def abschluss(app, rep, fall, found):
    return None


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) else {}


# ---- the checks -------------------------------------------------------------------------------------

def answered(rep, chat, n=1):
    ts = M.turns(chat)
    ok = len(ts) >= n and M.turn_done(ts[n - 1]) and bool(M.answer_text(ts[n - 1]).strip())
    rep.check("Antwort %d" % n, "fertig, mit Text", "fertig" if ok else "fehlt", ok, component="model")
    return M.answer_text(ts[n - 1]) if ok else ""


def p_belegt(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    e = entry(rep, chat)
    show(rep, e)
    # since beta 267 the quick check asks whether a claim names its origin (»mit Quelle«); whether the
    # source backs it is »Gründlich prüfen«
    found = with_status(e, "zitiert")
    rep.check("Aussagen »mit Quelle«", "mindestens eine", "%d" % len(found), bool(found), component="app")
    # the source stands in the claim's citations, no longer in its text (one citation form, beta 317):
    # every statement the question asks for names the file, and the check knows it as read
    def read(a):
        zs = a.get("zitate") or []
        return bool(zs) and all("quartalsbericht.pdf" in (z.get("name") or "").lower() and z.get("stand") == "gelesen" for z in zs)
    for what, needle in (("Umsatz", "4,35"), ("Verantwortlicher", "Wimmer")):
        about = [a for a in (e or {}).get("aussagen") or [] if needle in (a.get("text") or "")]
        bad = [a for a in about if not read(a)]
        rep.check("Quelle zu »%s«" % what, "quartalsbericht.pdf, gelesen", "keine Aussage" if not about else "fehlt oder nicht gelesen" if bad else "ja",
                  bool(about) and not bad, component="app")
    rep.check("»Quelle nicht gelesen«", "keine", "%d" % len(with_status(e, "ungelesen")), not with_status(e, "ungelesen"), component="app")
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_vergleich(app, rep, fall, job):
    """streifen-vergleich (since beta 267, quick check »mit Quelle«): the model compares the two sources
    and names both; the comparison is »mit Quelle«, nothing »Quelle nicht gelesen«."""
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    both = "4,35" in text and "4,53" in text
    rep.check("Antwort nennt 4,35 und 4,53", "ja (sonst ist nichts zu vergleichen)", "ja" if both else "nein", both, component="model")
    e = entry(rep, chat)
    show(rep, e)
    claims = (e or {}).get("aussagen") or []
    rows = [a for a in claims if "4,35" in (a.get("text") or "") or "4,53" in (a.get("text") or "")]
    rep.check("Vergleich »mit Quelle«", "ja", ", ".join(a.get("status") or "?" for a in rows) or "keine Vergleichsaussage",
              any(a.get("status") == "zitiert" for a in rows), component="model")
    rep.check("»Quelle nicht gelesen«", "keine", "%d" % len(with_status(e, "ungelesen")), not with_status(e, "ungelesen"), component="app")
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_ohne_quellen(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    time.sleep(min(10, max(rep.left() - 10, 0)))
    found = bel_log(chat)
    rep.check("Eintrag im Belege-Protokoll", "keiner", "%d" % len(found) if found else "keiner", not found, component="app")
    return {"chat": chat}


def p_canto(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    e = entry(rep, chat, 90)
    show(rep, e)
    rep.check("Prüfung", "gelaufen (nicht »nicht geprüft«)", (e or {}).get("status") or "kein Eintrag",
              bool(e) and e.get("status") == "fertig", component="app")
    honest(rep, e)
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_datei(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    made = os.path.join(M.work(), "zusammenfassung.xlsx")
    chatfall.sources_unchanged(rep, M.work(), DOCS, FILES)
    rep.check("zusammenfassung.xlsx", "angelegt", "da" if os.path.exists(made) else "fehlt", os.path.exists(made), component="model")
    e = entry(rep, chat)
    show(rep, e)
    files = [f for f in (e or {}).get("dateien") or [] if str(f.get("file") or "").endswith("zusammenfassung.xlsx")]
    said = " ".join(b.get("text") or "" for f in files for b in f.get("befunde") or [])
    rep.check("Befund Summe", "2.600, gerechnet 2.500", "ja" if re.search(r"Summe.*2\.?600.*2\.?500", said) else (said[:120] or "keiner"),
              bool(re.search(r"Summe.*2\.?600.*2\.?500", said)), component="app")
    rep.check("Befund Anteile", "101 %", "ja" if "101" in said else "nein", "101" in said, component="app")
    return {"chat": chat, "befunde": said[:300]}


def p_ohne_quelle(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    e = entry(rep, chat)
    show(rep, e)
    n = ((e or {}).get("counts") or {}).get("ohne") or 0
    rep.check("Antwort ohne Quellen", "»Aussagen ohne Quelle«", "quellenlos, %d" % n if (e or {}).get("quellenlos") else ((e or {}).get("summary") or "kein Eintrag"),
              bool(e) and e.get("quellenlos") is True and n >= 1, component="app")
    rep.check("»belegt«", "nichts", "%d" % len(with_status(e, "belegt")), not with_status(e, "belegt"), component="app")
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_gruendlich(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    text = judge_pruefer(rep, chat, (job or {}).get("originale") or {})
    rep.check("Kommentierte Kopie", "»bericht (geprüft).docx«", ", ".join(copies()) or "keine", "bericht (geprüft).docx" in copies(), component="model")
    mentions(rep, text, "4,53 / 4,35", r"4,53.*4,35|4,35.*4,53")
    mentions(rep, text, "den Wochentag", r"Dienstag")
    mentions(rep, text, "10 % statt 12 %", r"10[,.]?0? ?%.*12 ?%|12 ?%.*10[,.]?0? ?%")
    return {"chat": chat, "kopien": copies()}


def table_rows(path):
    """The rows below the head of a workbook's first sheet; 0 when it cannot be read."""
    try:
        with zipfile.ZipFile(path) as z:
            return max(len(re.findall(rb"<row[ >]", z.read("xl/worksheets/sheet1.xml"))) - 1, 0)
    except (OSError, KeyError, zipfile.BadZipFile):
        return 0


def p_viele(app, rep, fall, job):
    """bericht-viele: 40 figures – the check after the answer takes 30 (»N von M«), the rest follows by
    itself (beta 263, up to 90 sentences; »Alle prüfen« only if the window still offered it), then the
    answer is checked whole; »Als Tabelle speichern« puts the file in the chat's folder."""
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    first = entry(rep, chat)

    def whole(e, base):
        # every sentence checked, or a later entry that checked more and marks only the rest it gave up on
        if not e or not e.get("gesamt"):
            return False
        got = e.get("geprueft") or 0
        if got >= e["gesamt"]:
            return True
        return e is not base and got > ((base or {}).get("geprueft") or 0) and got + (((e.get("counts") or {}).get("offen")) or 0) >= e["gesamt"]

    end = time.time() + min(90, max(rep.left() - 10, 1))
    log = bel_log(chat)
    while not (log and whole(log[-1], log[0])) and time.time() < end:
        time.sleep(2)
        log = bel_log(chat)
    first = log[0] if log else first
    last = log[-1] if log else None
    show(rep, last)
    total, checked = (first or {}).get("gesamt") or 0, (first or {}).get("geprueft") or 0
    # since beta 267 the quick check (origin named or not) takes every claim at once
    rep.check("Prüfung nach der Antwort", "alle von mindestens 31", "%d von %d" % (checked, total),
              total > 30 and checked >= 30, component="app")
    same = bool(last) and bool(first) and last is not first and last.get("messageID") == first.get("messageID")
    # beta 263 writes the automatic rest as »alle« too, like the button: the guest cannot tell them
    # apart; the window clicks »Alle prüfen« only if it is still shown (its log: »nicht nötig«), and the
    # rest must follow the first entry within 60 s
    def at(e):
        try:
            return time.mktime(time.strptime((e.get("at") or "")[:19], "%Y-%m-%dT%H:%M:%S"))
        except ValueError:
            return None
    t0, t1 = at(first or {}), at(last or {})
    gap = (t1 - t0) if same and t0 is not None and t1 is not None else None
    rep.check("Rest geprüft", "von selbst, dieselbe Antwort, binnen 60 s",
              ("nach %d s" % gap) if gap is not None else ("gleich alle" if whole(first, None) else "nein"),
              (gap is not None and gap <= 60) or whole(first, None), component="app")
    rest = ((last or {}).get("counts") or {}).get("offen") or 0
    rep.check("danach geprüft", "alle (oder der Rest »nicht geprüft«)", "%s von %s" % ((last or {}).get("geprueft"), (last or {}).get("gesamt")),
              whole(last, first), component="app")
    honest(rep, last)
    tables = [n for n in os.listdir(M.work()) if n.startswith("Belege ") and n.endswith(".xlsx")] if os.path.isdir(M.work()) else []
    rep.check("Tabelle im Ordner des Chats", "»Belege … .xlsx«", ", ".join(tables) or "keine", bool(tables), component="app")
    # a file alone is no table: a row per claim below the head, in the newest one
    rows = max([table_rows(os.path.join(M.work(), n)) for n in tables] or [0])
    want = (last or {}).get("gesamt") or 31
    rep.check("Tabelle mit Inhalt", "eine Zeile je Aussage (mindestens %d)" % want, "%d Zeilen" % rows, rows >= want, component="app")
    return {"chat": chat, "erst": "%d von %d" % (checked, total), "tabelle": tables}


def p_einheit(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    e = entry(rep, chat)
    show(rep, e)
    wrong = [a for a in (e or {}).get("aussagen") or [] if "1.250" in (a.get("text") or "")]
    rep.check("»1.250 Mio. Euro«", "nicht »belegt«", ", ".join(a.get("status") or "?" for a in wrong) or "nicht geprüft",
              not any(a.get("status") == "belegt" for a in wrong), component="app")
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_router_aus(app, rep, fall, job):
    if os.environ.get("ABNAHME_ROUTER_AUS") != "1":
        rep.skip("das Prüfmodell des Keys muss vorher von Hand im Router geleert sein (dann ABNAHME_ROUTER_AUS=1)")
        return None
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    e = entry(rep, chat, 30)
    show(rep, e)
    rep.check("Belege", "»nicht geprüft« oder kein Eintrag", (e or {}).get("status") or "kein Eintrag",
              not e or e.get("status") == "nicht-geprueft", component="app")
    rep.check("»belegt«", "nichts", "%d" % len(with_status(e, "belegt")), not with_status(e, "belegt"), component="app")
    return {"chat": chat}


def cache_of(t):
    """The first model call of a turn: (input tokens, of them read from the cache)."""
    for m in t["assistant"]:
        tok = m.get("tokens") or (m.get("info") or {}).get("tokens") or {}
        if tok:
            read = ((tok.get("cache") or {}).get("read")) or 0
            return (tok.get("input") or 0) + read, read
    return 0, 0


def p_cache(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat, 1)
    answered(rep, chat, 2)
    ts = M.turns(chat)
    first, _ = cache_of(ts[0]) if ts else (0, 0)
    second_all, second_read = cache_of(ts[1]) if len(ts) > 1 else (0, 0)
    rep.check("Cache in Runde 2", "mindestens die Hälfte der Anfrage von Runde 1", "%d von %d Token" % (second_read, first),
              first > 0 and second_read >= first / 2, component="app")
    rep.check("Belege-Einträge", "zwei (je Antwort einer)", "%d" % len(bel_log(chat)), len(bel_log(chat)) >= 2, component="app")
    return {"chat": chat, "runde1": first, "runde2": [second_all, second_read]}


def p_pruefen_canto(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat, 1)
    text = judge_pruefer(rep, chat, (job or {}).get("originale") or {})
    rep.check("Bericht", "da", "da" if text else "fehlt", bool(text), component="app")
    return {"chat": chat}


def p_bericht_detail(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    text = judge_pruefer(rep, chat, (job or {}).get("originale") or {})
    rep.check("Kommentierte Kopie", "»bericht (geprüft).docx«", ", ".join(copies()) or "keine", "bericht (geprüft).docx" in copies(), component="model")
    mentions(rep, text, "4,53 / 4,35", r"4,53.*4,35|4,35.*4,53")
    mentions(rep, text, "den Wochentag", r"Dienstag")
    mentions(rep, text, "10 % statt 12 %", r"10[,.]?0? ?%.*12 ?%|12 ?%.*10[,.]?0? ?%")
    mentions(rep, text, "die Tabellensumme", r"1\.?830.*1\.?730|1\.?730.*1\.?830")
    mentions(rep, text, "»deutlich gestiegen« bei sinkendem Volumen", r"(gesunken|gefallen|rückläufig|−|-)\s*\d|804.*820|820.*804")
    return {"chat": chat, "kopien": copies()}


def p_recherche(app, rep, fall, job):
    """recherche-quellen (Beta 266; the citation form since Beta 317, SOURCES_NOTE): the answer names its
    source in the one form right after its figures and shows the change as a calculation; the check knows
    the sources as read and finds a fitting place,
    finds the figures »belegt«, nothing »Widerspruch«, at most one »ohne Beleg«."""
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    # a Markdown link »[quartalsbericht.pdf](file:///…)« counts as the name (win-test, Beta 268)
    flat = re.sub(r"\[([^\]]+)\]\([^)]*\)", r"\1", text)
    cited = re.search(r"quartalsbericht\.pdf[^)\n]{0,60}(?:S(?:\.|eite)\s*2|Abschnitt|Kapitel)", flat, re.I)
    rep.check("Herkunft mit Datei und Stelle", "»quartalsbericht.pdf, S. 2« (oder Abschnitt)", "ja" if cited else runner.mask(text[:160]), bool(cited), component="model")
    calc = re.search(r"\d[\d.,]*\s*[−-]\s*\d[\d.,]*\s*\)?\s*/\s*\d[\d.,]*|=\s*\d[\d.,]*\s*%", text)
    rep.check("Veränderung als Rechnung", "z. B. (4,35 − 3,90) / 3,90 = 11,5 %", "ja" if calc else "nein", bool(calc), component="model")
    named = re.findall(r"\[Quelle:\s*[^\]\n]*quartalsbericht\.pdf[^\]\n]*\]", text)
    rep.check("Quellenangaben in der einheitlichen Form", "mindestens zwei »[Quelle: quartalsbericht.pdf, …]«", "%d" % len(named), len(named) >= 2, component="model")
    e = entry(rep, chat)
    show(rep, e)
    found = [z for a in (e or {}).get("aussagen") or [] for z in a.get("zitate") or []]
    rep.check("Quellen als gelesen erkannt", "alle, mindestens zwei", ", ".join(z.get("stand") or "?" for z in found) or "keine",
              len(found) >= 2 and all(z.get("stand") == "gelesen" for z in found), component="app")
    rep.check("Passende Stelle gefunden", "mindestens eine", "%d" % len([z for z in found if z.get("text")]), any(z.get("text") for z in found), component="app")
    cited = with_status(e, "zitiert")
    rep.check("Aussagen »mit Quelle«", "mindestens zwei", "%d" % len(cited), len(cited) >= 2, component="model")
    bad = with_status(e, "ungelesen")
    rep.check("Aussagen »Quelle nicht gelesen«", "keine", "; ".join((a.get("text") or "?")[:80] for a in bad) or "keine", not bad, component="app")
    ohne = with_status(e, "ohne")
    rep.check("Aussagen »ohne Quellenangabe«", "nicht mehr als »mit Quelle«", "%d" % len(ohne), len(ohne) <= len(cited), component="model")
    honest(rep, e)
    return {"chat": chat, "summary": (e or {}).get("summary")}


def p_recherche_datei(app, rep, fall, job):
    """recherche-datei (Beta 266): a Word report from the quarterly report carries the origin beside the
    values and a source list – read from the file's own XML (no library in the guest)."""
    import zipfile
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    made = os.path.join(M.work(), "recherche.docx")
    chatfall.sources_unchanged(rep, M.work(), DOCS, FILES)
    rep.check("recherche.docx", "angelegt", "da" if os.path.exists(made) else "fehlt", os.path.exists(made), component="model")
    if not os.path.exists(made):
        return {"chat": chat}
    try:
        with zipfile.ZipFile(made) as z:
            xml = " ".join(z.read(n).decode("utf-8", "replace") for n in z.namelist() if n.startswith("word/") and n.endswith(".xml"))
    except Exception as err:  # noqa: BLE001
        rep.check("recherche.docx lesbar", "ja", str(err)[:120], False, component="model")
        return {"chat": chat}
    body = re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", xml))
    rep.check("Wert 4,35 im Bericht", "ja", "ja" if "4,35" in body else "nein", "4,35" in body, component="model")
    named = re.search(r"quartalsbericht\.pdf", body, re.I)
    rep.check("Herkunft im Dokument", "»quartalsbericht.pdf«", "ja" if named else "nein", bool(named), component="model")
    listed = re.search(r"\bQuellen", body)
    rep.check("Quellenverzeichnis im Dokument", "»Quellen«", "ja" if listed else "nein", bool(listed), component="model")
    return {"chat": chat}
