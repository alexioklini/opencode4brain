"""Acceptance cases of »Übersetzungen« (abnahme/uebersetzungen/faelle.json names them, in run order):
everyday bank texts and documents through the running Brain-Agent app of this device, as a user
would do it in the window – local with Apple and Canto, the cloud with Rhapsody and the PII
review, documents with OCR, a voice message, the window and the list of models. Only made-up
content (daten/). Each case sets up and cleans up its own settings and PII decisions (vorher,
nachher); abschluss adds the app's log lines of the job and shows the page for the screenshot.
"""
import html
import json
import os
import re
import shutil
import sys
import threading
import time
import zipfile
from collections import Counter

sys.path.insert(0, os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "lib"))
from runner import close_office, screenshot  # noqa: E402

HERE = os.path.dirname(os.path.abspath(__file__))
DOCS = os.path.join(HERE, "daten")
with open(os.path.join(DOCS, "bank.json"), encoding="utf-8") as _f:
    CASES = json.load(_f)
LANG_NAME = {"en": "Englisch", "de": "Deutsch"}


# ---- the app's page »Übersetzungen« ------------------------------------------------------------

def view(app, fresh=False):
    return app.call("GET", "uebersetzungen" + ("?refresh=1" if fresh else ""))


def settings(app, s):
    app.call("POST", "uebersetzungen/settings", {"ue": {"settings": s}})


def start(app, req):
    return app.call("POST", "uebersetzungen/start", {"ue": req})


def pii(app, method, path, body=None):
    res = app.call("POST", "pii", {"pii": {"method": method, "path": path, "body": json.dumps(body) if body is not None else ""}})
    if res.get("status", 500) >= 300:
        raise RuntimeError("PII-Dienst %s" % res.get("status"))
    return json.loads(res.get("body") or "{}")


def review_for(app, job_id, timeout=60):
    """The PII review the app announced for this job's chat (each job is a chat of its own)."""
    session = "uebersetzung-" + job_id
    return app.take_event("pii", lambda d: d.get("sessionID") == session, timeout)


def context(fall):
    """What a case of faelle.json names: the text, improvement or document of daten/bank.json,
    the local model (an entry of the plugin's list) and the cloud model."""
    args = fall.get("args") or {}
    ctx = {"model": args.get("modell", ""), "cloud": args.get("cloud", "")}
    for part, key in (("text", "fall"), ("verbessern", "fall"), ("dokumente", "datei")):
        name = args.get(part if part != "dokumente" else "dokument")
        if name:
            ctx["case"] = next(c for c in CASES[part] if c[key] == name)
    return ctx


# Libraries whose versions go into the diagnosis.
LIBS = ("PyMuPDF", "python-docx", "openpyxl", "python-pptx", "Pillow", "faster-whisper", "fonttools", "lxml")


def diagnose(app, rep, fall, job):
    """The area's part of diagnose/: the case's jobs as the app keeps them (with their calls),
    what went to the cloud (masked), the settings and the models offered (no keys)."""
    out = {}
    page = view(app)
    mine = [j for j in page.get("jobs") or [] if (j.get("trace") or "").startswith("abn-%s-" % fall["id"])]
    if job and job.get("id") and not any(j["id"] == job["id"] for j in mine):
        mine += [j for j in page.get("jobs") or [] if j["id"] == job["id"]]
    out["auftraege.json"] = mine
    calls = [dict(d, auftrag=j["id"]) for j in mine for d in j.get("diag") or []]
    out["aufrufe.txt"] = "\n".join("%s %-6s %-36s %5s %6s ms%s%s" % (
        d.get("at", "")[11:19], d.get("kind", ""), d.get("what", ""), d.get("status", ""), d.get("ms", ""),
        "  " + d["error"].splitlines()[0][:300] if d.get("error") else "",
        "\n        stderr: " + d["stderr"].replace("\n", "\n        ") if d.get("stderr") else "") for d in calls) or "(keine Aufrufe)"
    sent = [dict(s, auftrag=j["id"]) for j in mine if j.get("where") == "cloud" for s in qa_log(app, j["id"])]
    if sent:
        out["cloud-gesendet.json"] = sent  # masked text only (placeholders)
    fresh = view(app, True)
    out["einstellungen.json"] = {"einstellungen": fresh.get("settings"), "modelle_lokal": fresh.get("models"),
                                 "modelle_cloud": fresh.get("cloud_models"), "router_fehler": fresh.get("models_error", ""),
                                 "pii": app.call("GET", "pii"), "liste_des_plugins": model_list(), "namen_opencode": opencode_names()}
    return out


# ---- set-up and clean-up of each case (runner.run_case) ---------------------------------------

def vorher(app, rep, fall):
    before = view(app, True)
    if not before.get("installed"):
        raise RuntimeError("Übersetzungen sind auf diesem Gerät nicht installiert")
    if "pii" in fall.get("requires", []):
        app.listen()
        qa_flag(app, "")
        reset_decisions(app)
        rep.step("Frühere PII-Entscheidungen zu den Prüfwerten zurückgesetzt")
    return before.get("settings") or {}


def nachher(app, rep, fall, before):
    if "pii" in fall.get("requires", []):
        qa_flag(app)
        reset_decisions(app)
    if before is not None:
        settings(app, before)
        rep.step("Einstellungen wie vorher")


def abschluss(app, rep, fall, job):
    if job and job.get("id"):
        lines = [l for l in app.log_lines(job["id"], rep.since - 2) if job["id"] in l or "Übersetzungen:" in l]
        rep.block("Protokoll der App", "\n".join(lines) or "(keine Zeilen)")
    if fall.get("screenshot", True):
        try:
            app.call("POST", "uebersetzungen/zeigen", {})
            time.sleep(2)
        except RuntimeError:
            pass


# ---- checks ------------------------------------------------------------------------------------

STOP = {"de": {"der", "die", "das", "und", "ist", "nicht", "mit", "für", "sie", "wir", "ihr", "ihre", "den", "dem", "zu", "bei", "auf", "von", "bitte"},
        "en": {"the", "and", "is", "not", "with", "for", "you", "we", "your", "our", "to", "of", "on", "at", "please", "by", "this", "will"}}


def language(text):
    words = re.findall(r"[a-zäöüß]+", (text or "").lower())
    score = {k: sum(w in v for w in words) for k, v in STOP.items()}
    best = max(score, key=score.get)
    return best if score[best] else ""


FACT = [r"[A-Z]{2}\d{2}(?: ?\d{4}){4} ?\d{2}", r"\b[A-Z]{4}DE[A-Z0-9]{2}(?:[A-Z0-9]{3})?\b", r"\b\d{2}\.\d{2}\.\d{4}\b",
        r"\b\d{1,3}(?:\.\d{3})*,\d{2}\b", r"\b[A-Z]{2,3}-\d{4}-\d{3,5}\b"]


def facts(text):
    out = []
    for pattern in FACT:
        out += re.findall(pattern, text or "")
    return list(dict.fromkeys(out))


def squash(s):
    return re.sub(r"\s+", "", s or "")


def missing_facts(source, result):
    return [f for f in facts(source) if squash(f) not in squash(result)]


# Marks of the runs a model must give back without them (⟦1⟧…⟦/1⟧, Canto also [1]…[/1]).
MARK = re.compile(r"⟦/?\d+⟧|\[/?\d+\]")
ELLIPSIS = re.compile(r"\[(?:\.\.\.|…)\]")
WORD = re.compile(r"[^\W\d_]+")
# A syllable twice in a row (»Nochmalmals«), in a word that is not in the source.
STUTTER = re.compile(r"([^\W\d_]{3,})\1", re.I)
STUTTER_OK = re.compile(r"gegengen|couscous|murmur|tartar", re.I)


def leftover_marks(source, result):
    """Marks in the result that the source does not have as often (»[1] … [/1]« in the document)."""
    have, got = Counter(MARK.findall(source or "")), Counter(MARK.findall(result or ""))
    left = [m for m in got if got[m] > have.get(m, 0)]
    if not left and ("⟦" in (result or "") or "⟧" in (result or "")) and "⟦" not in (source or ""):
        left = ["⟦…⟧"]
    return left


def new_ellipses(source, result):
    """»[...]« in the result that is not in the source: the model cut the text."""
    return len(ELLIPSIS.findall(result or "")) > len(ELLIPSIS.findall(source or ""))


EMPTY_BRACKET = re.compile(r"[\[⟦【〚]\s*/?\s*[\]⟧】〛]")


def new_empty_brackets(source, result):
    """Empty brackets in the result the source lacks (»[]3,85 % p.a.[ ]«, »[/]«, »⟦⟧«): what is left of
    a mark or placeholder a model broke (beta 89, win-test cases 22 and 45)."""
    found = EMPTY_BRACKET.findall(result or "")
    return found if len(found) > len(EMPTY_BRACKET.findall(source or "")) else []


def new_typos(source, result):
    """Words of the result with a syllable twice in a row that the source does not have."""
    known = {w.lower() for w in WORD.findall(source or "")}
    out = []
    for w in WORD.findall(result or ""):
        if w.lower() not in known and STUTTER.search(w) and not STUTTER_OK.search(w) and w not in out:
            out.append(w)
    return out


def squash_words(s):
    return " ".join((s or "").replace("\u00ad", "").split()).lower()


def remnants(result, phrases):
    """Phrases of the source (faelle.json »reste«) still in the result: left untranslated."""
    text = squash_words(result)
    return [p for p in phrases or () if squash_words(p) in text]


def quality_notes(source, result, phrases=()):
    """What no translation or improvement may bring: marks, »[...]«, new typos, untranslated phrases."""
    notes = []
    marks = leftover_marks(source, result)
    if marks:
        notes.append("Marken übrig: " + " ".join(marks[:6]))
    if new_ellipses(source, result):
        notes.append("„[...]“ im Ergebnis")
    rest = new_empty_brackets(source, result)
    if rest:
        notes.append("Klammerreste im Ergebnis: " + " ".join(rest[:6]))
    typos = new_typos(source, result)
    if typos:
        notes.append("neue Tippfehler: " + ", ".join(typos[:5]))
    left = remnants(result, phrases)
    if left:
        notes.append("unübersetzt: " + ", ".join("„%s“" % p for p in left[:6]))
    return notes


GERMAN_FORM = re.compile(r"\b(?:Sie|Ihnen|Ihre|Ihren|Ihrem|Ihrer)\b|Sehr geehrte|[Ff]reundlichen Grüßen|Liebe Grüße")


def check_text(source, result, to, wanted=(), phrases=()):
    notes = []
    if not (result or "").strip():
        return False, "leer"
    if language(result) != to:
        notes.append("Sprache %s statt %s" % (language(result) or "?", to))
    lost = missing_facts(source, result)
    if lost:
        notes.append("geändert/fehlt: " + ", ".join(lost))
    # names of people, streets and the bank are not translated
    names = [v for v in CASES["persoenlich"] + [CASES["bank"]] if v in (source or "") and v not in lost]
    changed = [v for v in names if squash(v) not in squash(result)]
    if changed:
        notes.append("Name übersetzt: " + ", ".join(changed))
    notes += quality_notes(source, result, phrases)
    if "[[" in result:
        notes.append("Platzhalter übrig")
    # German address or formulas in a text of another language (beta 75: »Dear Sie«, »Sehr geehrter
    # Herr,« and »Mit freundlichen Grüßen« added to an English text)
    if to != "de":
        german = sorted(set(m.group(0) for m in GERMAN_FORM.finditer(result or "")))
        if german:
            notes.append("deutsch im Ergebnis: " + ", ".join(german[:4]))
    for term in wanted:
        if not re.search(term, result, re.I):
            notes.append("fehlt: " + term)
    return not notes, "; ".join(notes)


def zip_text(path, pattern):
    with zipfile.ZipFile(path) as z:
        return {n: z.read(n).decode("utf-8", "replace") for n in z.namelist() if re.match(pattern, n)}


def plain(xml):
    return " ".join(html.unescape(a or b) for a, b in re.findall(r"<(?:w|a):t(?:\s[^>]*)?>([^<]*)</(?:w|a):t>|<t(?:\s[^>]*)?>([^<]*)</t>", xml))


PARAGRAPH = re.compile(r"<(w:p|a:p|si)\b[^>]*>(.*?)</\1>", re.S)
RUN_TEXT = re.compile(r"<(?:w:t|a:t|t)(?:\s[^>]*)?>([^<]*)</(?:w:t|a:t|t)>")


def paragraph_texts(path):
    """The text of each paragraph (Word, PowerPoint) or cell text (Excel) as one piece, its runs
    joined as they are – so a space where two runs meet counts once, as a reader sees it."""
    ext = os.path.splitext(path)[1].lower()
    pattern = {".docx": r"word/(document|header\d*|footer\d*|footnotes)\.xml$", ".pptx": r"ppt/(slides/slide\d+|notesSlides/notesSlide\d+)\.xml$",
               ".xlsx": r"xl/sharedStrings\.xml$"}.get(ext)
    if not pattern:
        return []
    out = []
    for xml in zip_text(path, pattern).values():
        for _, body in PARAGRAPH.findall(xml):
            out.append(html.unescape("".join(RUN_TEXT.findall(body))))
    return out


def double_spaces(src, out):
    """Places with two spaces between words in the result, when the original has none (win-test
    beta 94, case 28: »amounts to  3,85 % p.a.  and«, each run kept its space)."""
    if any(re.search(r"\S {2,}\S", t) for t in paragraph_texts(src)):
        return []
    found = []
    for t in paragraph_texts(out):
        for m in re.finditer(r"\S {2,}\S", t):
            found.append("„%s“" % t[max(0, m.start() - 15):m.end() + 15].strip())
    return found


def xlsx_text(parts):
    """The text of a workbook as a person sees it: shared strings, the strings written into the
    sheets themselves (inline) and the names of the sheets."""
    names = [html.unescape(n) for n in re.findall(r"<sheet\b[^>]*?\bname=\"([^\"]*)\"", parts.get("xl/workbook.xml", ""))]
    sheets = [v for k, v in sorted(parts.items()) if "worksheets" in k]
    return " ".join([" ".join(names), plain(parts.get("xl/sharedStrings.xml", ""))] + [plain(v) for v in sheets])


def structure(path):
    """Counts that a translation must keep, and the text of the file."""
    ext = os.path.splitext(path)[1].lower()
    if ext == ".docx":
        doc = zip_text(path, r"word/(document|header\d*|footer\d*|footnotes)\.xml$")
        main = doc.get("word/document.xml", "")
        bold = len(re.findall(r"<w:r>(?:(?!</w:r>).)*<w:b/>", main, re.S))
        head = " ".join(plain(v) for k, v in doc.items() if "header" in k)
        foot = " ".join(plain(v) for k, v in doc.items() if "footer" in k)
        return {"Absätze": main.count("<w:p>") + main.count("<w:p "), "Tabellen": main.count("<w:tbl>"),
                "fett": bold > 0, "Kopfzeile": bool(head.strip()), "Fußzeile": bool(foot.strip()),
                "Fußnote": bool(plain(doc.get("word/footnotes.xml", "")).strip())}, " ".join(plain(v) for v in doc.values())
    if ext == ".xlsx":
        parts = zip_text(path, r"xl/(workbook|styles|sharedStrings|worksheets/sheet\d+)\.xml$")
        sheets = [v for k, v in parts.items() if "worksheets" in k]
        return {"Blätter": parts["xl/workbook.xml"].count("<sheet "), "Formeln": sum(s.count("<f>") + s.count("<f ") for s in sheets),
                "verbunden": sum(s.count("<mergeCell ") for s in sheets),
                "Zahlenformate": parts.get("xl/styles.xml", "").count("<numFmt ")}, xlsx_text(parts)
    if ext == ".pptx":
        parts = zip_text(path, r"ppt/(slides/slide\d+|notesSlides/notesSlide\d+)\.xml$")
        slides = [v for k, v in parts.items() if "/slides/" in k]
        return {"Folien": len(slides), "Notizen": len([k for k in parts if "notesSlide" in k]),
                "Tabellen": sum(s.count("<a:tbl>") for s in slides)}, " ".join(plain(v) for v in parts.values())
    if ext == ".pdf":
        import pymupdf as fitz
        doc = fitz.open(path)
        fonts = {f[3] for page in doc for f in page.get_fonts()}
        text = " ".join(page.get_text() for page in doc)
        out = {"Seiten": doc.page_count, "Schriften": len(fonts)}
        doc.close()
        return out, text
    if ext in (".png", ".jpg", ".jpeg"):
        import pymupdf as fitz
        pix = fitz.Pixmap(path)
        return {"Größe": "%dx%d" % (pix.width, pix.height)}, ocr_text(path)
    return {}, open(path, encoding="utf-8", errors="replace").read()


def ocr_text(path):
    """The text of a picture through the skill's own recognition (as installed), else ""."""
    skill = os.path.join(os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config"),
                         "opencode", "skills", "uebersetzen", "scripts")
    try:
        sys.path.insert(0, skill)
        import ue_ocr
        found = ue_ocr.recognize(path)
    except Exception:
        return ""
    if found.get("paragraphs"):
        return " ".join(found["paragraphs"])
    return " ".join(l["text"] for l in sorted(found.get("lines", []), key=lambda l: (l["y"], l["x"])))


def masked_preview(value):
    value = value or ""
    return (value[:1] + "…" + value[-1:] if len(value) > 2 else "…") + " (%d)" % len(value)


def reset_decisions(app):
    """Decisions of earlier runs on the made-up values would hide the review: reset, one value at a time."""
    for value in CASES["persoenlich"] + [CASES["bank"]]:
        if value.strip():
            try:
                pii(app, "POST", "/v1/decisions/reset-matching", {"q": value})
            except RuntimeError:
                pass


def answer_review(app, job_id, decide, report, say=None):
    """Takes the review of a cloud job as the window's dialog does and decides it."""
    say = say or (lambda text: print("         " + text, flush=True))
    ev = review_for(app, job_id, 60)
    if not ev:
        report["review"] = None
        say("Keine PII-Rückfrage innerhalb von 60 s")
        return
    review = pii(app, "POST", "/v1/review/%s/attend" % ev["reviewID"])
    items = review.get("items") or []
    report["review"] = items
    say("Rückfrage: %d Fund(e)" % len(items))
    for it in items:
        say("  %-16s %s" % (it.get("entity_type", ""), masked_preview(it.get("text", ""))))
    decisions = decide(items)
    for it in items:
        answer = decisions.get(it.get("index"), "confirmed")
        say("  Antwort %-16s %s → %s" % (it.get("entity_type", ""), masked_preview(it.get("text", "")),
                                          "kein PII (Klartext)" if answer == "false_positive" else "schützen"))
    pii(app, "POST", "/v1/review/%s/resolve" % ev["reviewID"],
            {"decisions": [{"index": i, "decision": d} for i, d in decisions.items()], "default": "confirmed"})


def qa_log(app, job_id):
    path = os.path.join(app.base, "uebersetzungen", "qa", job_id + ".jsonl")
    try:
        return [json.loads(l) for l in open(path, encoding="utf-8") if l.strip()]
    except OSError:
        return []


def qa_flag(app, mode=None):
    path = os.path.join(app.base, "uebersetzungen", "qa-protokoll")
    if mode is None:
        if os.path.exists(path):
            os.remove(path)
        return
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as handle:
        handle.write(mode)


def personal_in(text):
    return [v for v in CASES["persoenlich"] if squash(v) in squash(text)]


def protected_in(rep, text):
    """The invented personal values of `text` the PII service masks under its type states (lib/pii_arten.py,
    PII service 1.10.0); values of a type switched off go to the cloud as they are, as the administration set it."""
    import pii_arten
    arten = pii_arten.of(rep)
    typed = [(v, CASES["persoenlich_arten"].get(v, "PERSON")) for v in personal_in(text)]
    plain = arten.unprotected(typed)
    if plain:
        rep.step("Ungeschützt, weil die Art aus ist: %s" % ", ".join(masked_preview(v) for v in plain))
    return arten.protected(typed)


def opencode_names():
    """The model names of opencode.json (provider llmrouter): name -> the router's id. Only the
    models map is read, never the key."""
    base = os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config")
    try:
        with open(os.path.join(base, "opencode", "opencode.json"), encoding="utf-8") as f:
            models = json.load(f)["provider"]["llmrouter"]["models"]
        return {k: (v.get("id") or k) for k, v in models.items() if isinstance(v, dict)}
    except (OSError, ValueError, KeyError, TypeError):
        return {}


def model_list():
    """The plugin's list of models (skills/uebersetzen/modelle.json): beside this script, else as
    installed."""
    here = os.path.join(HERE, "..", "..", "uebersetzungen", "skills", "uebersetzen", "modelle.json")
    base = os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config")
    for path in (here, os.path.join(base, "opencode", "skills", "uebersetzen", "modelle.json")):
        try:
            with open(path, encoding="utf-8") as f:
                return json.load(f)
        except (OSError, ValueError):
            continue
    return {}


def local_settings(model, glossary):
    # one choice of the plugin's list (apple, canto-4); "" = its default
    return {"target": "en", "glossary": glossary, "model": model or "", "text_model": ""}


def follow(app, rep, job_id):
    """Waits for the job within the case's limit; each new step or progress is a line."""
    last, j, said, begun, shot = None, None, time.time(), time.time(), False
    while rep.left() > 0:
        if not shot and time.time() - begun > 10:
            rep.shot("warten")
            shot = True
        if time.time() - said >= 15:
            rep.step("wartet noch auf Auftrag %s bei „%s“ (noch %d s bis zum Zeitlimit)" % (
                job_id, (j or {}).get("phase") or "Start", rep.left()))
            said = time.time()
        j = next((x for x in view(app).get("jobs") or [] if x["id"] == job_id), None)
        if j:
            step = (j.get("state"), j.get("phase") or "", round(float(j.get("progress") or 0) * 100))
            if step != last:
                rep.step("Fortschritt: %s%s" % (step[1] or step[0], " (%d %%)" % step[2] if step[2] else ""))
                last = step
            if j["state"] != "running":
                rep.step("Auftrag beendet: %s%s" % (j["state"], " – " + j["error"] if j.get("error") else ""))
                return j
        time.sleep(1)
    seen = "noch keiner" if not last else "%s%s" % (last[1] or last[0], " (%d %%)" % last[2] if last[2] else "")
    calls = (j or {}).get("diag") or []
    rep.fail("Zeitlimit %d s überschritten – gewartet auf das Ende von Auftrag %s; letzter Fortschritt: %s; letzter Aufruf: %s" % (
        rep.limit, job_id, seen, ("%s %s (%s)" % (calls[-1].get("kind"), calls[-1].get("what"), calls[-1].get("status"))) if calls else "keiner"), "timeout")
    try:
        app.call("POST", "uebersetzungen/cancel", {"ue": {"id": job_id}})
        rep.step("Auftrag abgebrochen")
    except RuntimeError:
        pass
    return None


def classify(j):
    """Which part a failed job failed in, and its first error line: the first call that went wrong
    (router, PII service, a script), else the job's own message."""
    error = (j.get("error") or j.get("state") or "").strip()
    for d in j.get("diag") or []:
        bad = d.get("error") or (d.get("kind") in ("router", "pii") and d.get("status", 0) >= 300) or \
            (d.get("kind") == "script" and d.get("status", 0) != 0)
        # a rejected answer (»pruefung«) is not the failure: the job tries again
        if not bad or d.get("kind") == "pruefung":
            continue
        kind = d.get("kind")
        detail = (d.get("error") or "").strip() or (d.get("stderr") or "").strip()
        if kind == "script" and d.get("stderr"):
            # the last line of a traceback says what broke
            tail = [l for l in d["stderr"].strip().splitlines() if l.strip()]
            detail = tail[-1] if tail else detail
        line = "%s %s → %s%s" % (kind, d.get("what", ""), d.get("status", ""), (": " + detail.splitlines()[0][:300]) if detail else "")
        if kind == "script" and ("ocr" in d.get("what", "").lower() or "erkann" in detail.lower()):
            return "OCR", line
        return {"router": "router", "pii": "PII", "script": "script"}.get(kind, "app"), line
    low = error.lower()
    if "pii" in low:
        return "PII", error
    if "text im bild" in low or "texterkennung" in low or "erkannt" in low:
        return "OCR", error
    if "übersetzungsdienst" in low or "modell" in low:
        return "router", error
    return "app", error


def fail_job(rep, j):
    component, line = classify(j)
    rep.fail(j.get("error") or j["state"], component, line)


def start_job(app, rep, req):
    shown = {k: v for k, v in req.items() if k not in ("text",) and v}
    rep.step("Anfrage gesendet: %s" % json.dumps(shown, ensure_ascii=False))
    try:
        job = start(app, req)
    except RuntimeError as error:
        rep.fail("Start abgelehnt: %s" % error, "app")
        return None
    rep.step("Auftrag %s" % job["id"])
    return job


def say_review(rep):
    return lambda text: rep.step(text.strip())


def c_models(app, rep, fall):
    page = view(app, True)
    wanted = model_list()
    rep.check("Liste des Plugins", "vorhanden", "vorhanden" if wanted else "fehlt", bool(wanted))
    local = [m["id"] for m in page.get("models") or []]
    cloud = [m["id"] for m in page.get("cloud_models") or []]
    allowed_l = [m["id"] for m in wanted.get("lokal", [])]
    allowed_c = [m["id"] for m in wanted.get("cloud", [])]
    rep.check("Lokal angeboten", ", ".join(allowed_l), ", ".join(local) or "keins", local == allowed_l, component="router")
    rep.check("Cloud angeboten", ", ".join(allowed_c) + " (mit PII-Schutz)", ", ".join(cloud) or "keins",
              all(c in allowed_c for c in cloud), component="router")
    names = opencode_names()
    for entry in wanted.get("lokal", []) + wanted.get("cloud", []):
        if not entry.get("modelle"):
            rep.check("Name %s in opencode.json" % entry["id"], "vorhanden", names.get(entry["id"], "fehlt"), entry["id"] in names)
    if page.get("models_error"):
        rep.fail("Router: " + page["models_error"], "router")


def c_pii(app, rep, fall):
    ctx = context(fall)
    page = view(app, True)
    cloud = [m["id"] for m in page.get("cloud_models") or []]
    rep.check("Cloud-Modell", ctx["cloud"], ", ".join(cloud) or "keins (PII-Schutz fehlt?)", ctx["cloud"] in cloud, component="router")
    flags = app.call("GET", "pii")
    rep.check("PII-Schutz eingerichtet", "ja", "ja" if flags.get("findings") else "nein", bool(flags.get("findings")), component="PII")
    rep.check("Rückfragen eingeschaltet", "ja", "ja" if flags.get("review") else "nein", bool(flags.get("review")), component="PII")
    try:
        pii(app, "GET", "/v1/decisions?limit=1")
        rep.check("PII-Dienst erreichbar", "ja", "ja", True, component="PII")
    except RuntimeError as error:
        rep.check("PII-Dienst erreichbar", "ja", str(error), False, component="PII")


def c_window(app, rep, fall):
    app.call("POST", "uebersetzungen/zeigen", {})
    time.sleep(3)
    path = os.path.join(rep.dir, "screenshot.png")
    if not screenshot(path):
        rep.step("kein Bildschirmfoto möglich – übersprungen")
        return
    rep.step("Bildschirmfoto: %s" % path)
    text = ocr_text(path).replace(" ", "")
    rep.check("Seite im Fenster", "„Übersetzungen“", "gefunden" if "bersetzungen" in text else "nicht gefunden", "bersetzungen" in text)


def c_text(app, rep, fall):
    ctx = context(fall)
    case = ctx["case"]
    settings(app, local_settings(ctx["model"], CASES["glossar"] if case.get("glossar") else []))
    rep.step("Einstellungen: Modell %s, Glossar %s" % (ctx["model"] or "Vorgabe", "ja" if case.get("glossar") else "nein"))
    rep.block("Text", case["text"])
    job = start_job(app, rep, {"kind": "text", "text": case["text"], "from": case["from"], "to": case["to"],
                               "formality": case.get("formality", ""), "style": case.get("style", "")})
    j = job and follow(app, rep, job["id"])
    if not j:
        return job
    rep.step("Modell: %s" % (j.get("model") or "?"))
    rep.block("Ergebnis", j.get("result", ""))
    if j["state"] == "done":
        ok, note = check_text(case["text"], j.get("result", ""), case["to"], case.get("pruefen", ()), fall.get("reste", ()))
        rep.check("Inhalt", "Sprache %s, Zahlen/Namen gleich, nichts unübersetzt" % case["to"], note or "ok", ok)
    else:
        fail_job(rep, j)
    return job


def c_improve(app, rep, fall):
    ctx = context(fall)
    case = ctx["case"]
    settings(app, local_settings(ctx["model"], []))
    rep.block("Text", case["text"])
    job = start_job(app, rep, {"kind": "verbessern", "text": case["text"], "from": "de", "to": "de", "style": case["style"]})
    j = job and follow(app, rep, job["id"])
    if not j:
        return job
    result = j.get("result", "")
    rep.step("Modell: %s" % (j.get("model") or "?"))
    rep.block("Ergebnis", result)
    if j["state"] != "done":
        fail_job(rep, j)
        return job
    ok, note = check_text(case["text"], result, "de")
    rep.check("Inhalt", "Deutsch, Zahlen/Namen gleich", note or "ok", ok)
    rep.check("Geändert", "ja", "nein" if squash(result) == squash(case["text"]) else "ja", squash(result) != squash(case["text"]))
    if case["style"] == "formell":
        rep.check("Anrede formell", "„Sehr geehrte…“", "ja" if re.search(r"Sehr geehrte", result) else "nein", bool(re.search(r"Sehr geehrte", result)))
    return job


def doc_checks(rep, src, out, to, ocr=False, phrases=()):
    a, _ = structure(src)
    b, text = structure(out)
    for key, value in a.items():
        got = b.get(key)
        if key == "Schriften":
            ok = not (value >= 2 and (got or 0) < 2)
        elif key == "Absätze":
            ok = abs((got or 0) - value) <= 1
        else:
            ok = got == value
        rep.check(key, str(value), str(got), ok)
    rep.block("Ergebnis (Text der Datei)", text.strip())
    if not text.strip():
        if ocr:
            rep.fail("Text im Bild nicht lesbar (Prüfung)", "OCR")
        return text
    rep.check("Sprache", to, language(text) or "?", language(text) == to, component="OCR" if ocr else "model")
    _, before = structure(src)
    lost = missing_facts(before, text)
    rep.check("Zahlen, Daten, IBAN", "alle gleich", ", ".join(lost[:4]) or "alle gleich", not lost)
    marks = leftover_marks(before, text)
    rep.check("Marken übrig", "keine", " ".join(marks[:6]) or "keine", not marks)
    rep.check("Platzhalter übrig", "keine", "ja" if "[[" in text else "keine", "[[" not in text)
    rep.check("„[...]“ im Ergebnis", "nein", "ja" if new_ellipses(before, text) else "nein", not new_ellipses(before, text))
    rest = new_empty_brackets(before, text)
    rep.check("Klammerreste im Ergebnis", "keine", " ".join(rest[:6]) or "keine", not rest)
    spaces = double_spaces(src, out)
    rep.check("Doppelte Leerzeichen", "keine", " ".join(spaces[:4]) or "keine", not spaces)
    typos = new_typos(before, text)
    rep.check("Neue Tippfehler", "keine", ", ".join(typos[:5]) or "keine", not typos)
    if phrases:
        left = remnants(text, phrases)
        rep.check("Unübersetzt", "nichts von %d Stellen des Originals" % len(phrases), ", ".join("„%s“" % p for p in left[:6]) or "nichts",
                  not left, component="OCR" if ocr else "model")
    return text


def run_document(app, rep, case, where, decide=None, phrases=()):
    src = os.path.join(rep.dir, case["datei"])
    shutil.copyfile(os.path.join(DOCS, case["datei"]), src)
    rep.step("Datei: %s (%d Bytes)" % (src, os.path.getsize(src)))
    job = start_job(app, rep, {"kind": "dokument", "file": src, "to": case["to"], "where": where})
    if not job:
        return None, None
    report = {}
    if decide:
        threading.Thread(target=answer_review, args=(app, job["id"], decide, report, say_review(rep)), daemon=True).start()
    j = follow(app, rep, job["id"])
    if not j:
        return job, None
    rep.step("Modell: %s" % (j.get("model") or "?"))
    if j["state"] != "done":
        fail_job(rep, j)
        return job, None
    out = j.get("output", "")
    stem, ext = os.path.splitext(case["datei"])
    want = os.path.join(rep.dir, "%s (%s)%s" % (stem, LANG_NAME[case["to"]], ext))
    exists_ = os.path.exists(out)
    rep.step("Ergebnisdatei: %s (%s)" % (out, "%d Bytes" % os.path.getsize(out) if exists_ else "fehlt"))
    rep.check("Name der Datei", os.path.basename(want), os.path.basename(out), os.path.normcase(out) == os.path.normcase(want))
    if not exists_:
        rep.fail("keine Datei", "script")
        return job, None
    text = doc_checks(rep, src, out, case["to"], case.get("ocr"), phrases)
    j["_report"], j["_text"] = report, text
    return job, j


def c_document(app, rep, fall):
    ctx = context(fall)
    settings(app, local_settings(ctx["model"], CASES["glossar"]))
    rep.step("Einstellungen: Modell %s, Glossar ja" % (ctx["model"] or "Vorgabe"))
    job, _ = run_document(app, rep, ctx["case"], "", phrases=fall.get("reste", ()))
    return job


def c_audio(app, rep, fall):
    case = CASES["audio"]
    src = os.path.join(rep.dir, case["datei"])
    shutil.copyfile(os.path.join(DOCS, case["datei"]), src)
    rep.step("Datei: %s (%d Bytes)" % (src, os.path.getsize(src)))
    job = start_job(app, rep, {"kind": "audio", "file": src, "from": case["from"]})
    j = job and follow(app, rep, job["id"])
    if not j:
        return job
    text = j.get("input", "")
    rep.block("Erkannter Text", text)
    found = [w for w in case["erwartet"] if w.lower()[:8] in text.lower()]
    rep.check("Zustand", "done", j["state"], j["state"] == "done")
    rep.check("Begriffe erkannt", "mind. einer von %d" % len(case["erwartet"]), ", ".join(found) or "keiner", bool(found))
    return job


def cloud_sent(app, rep, job_id):
    sent = qa_log(app, job_id)
    for n, s in enumerate(sent, 1):
        rep.block("An die Cloud gesendet (%d, maskiert, %s)" % (n, s.get("model", "")), s.get("sent", ""))
        rep.step("Antwort des Routers %d: erhalten, %d Zeichen, %d Platzhalter" % (
            n, len(s.get("answer", "")), len(re.findall(r"\[\[[A-Z]+\d+\]\]", s.get("answer", "")))))
    if not sent:
        rep.step("Nichts an die Cloud gesendet")
    return sent


def cloud_text(app, rep, ctx, text, decide):
    settings(app, dict(local_settings("", CASES["glossar"]), cloud_model=ctx["cloud"]))
    rep.step("Einstellungen: Cloud-Modell %s" % ctx["cloud"])
    rep.block("Text", text)
    job = start_job(app, rep, {"kind": "text", "text": text, "from": "de", "to": "en", "where": "cloud"})
    if not job:
        return None, None, {}
    report = {}
    worker = threading.Thread(target=answer_review, args=(app, job["id"], decide, report, say_review(rep)), daemon=True)
    worker.start()
    j = follow(app, rep, job["id"])
    worker.join(5)
    if j and j.get("result"):
        rep.block("Ergebnis", j["result"])
    return job, j, report


def c_cloud_all(app, rep, fall):
    ctx = context(fall)
    text = CASES["cloud"]["text"]
    values = protected_in(rep, text)
    job, j, report = cloud_text(app, rep, ctx, text, lambda items: {})
    if not j:
        return job
    asked = " ".join(it.get("text", "") for it in report.get("review") or [])
    rep.check("Rückfrage", "ja", "nein" if report.get("review") is None else "%d Funde" % len(report["review"]), report.get("review") is not None, component="PII")
    miss = [masked_preview(v) for v in values if squash(v) not in squash(asked)]
    rep.check("Alle Werte gefragt", "alle %d" % len(values), ("fehlt: " + ", ".join(miss)) if miss else "alle", not miss, component="PII")
    sent = cloud_sent(app, rep, j["id"])
    out_text = " ".join(s["sent"] for s in sent)
    rep.check("Platzhalter im Gesendeten", "ja", "ja" if "[[" in out_text else "nein", "[[" in out_text, component="PII")
    leaked = [v for v in personal_in(out_text) if v in values]
    rep.check("Unmaskiert gesendet", "nichts", ", ".join(masked_preview(v) for v in leaked) or "nichts", not leaked, component="PII")
    if j["state"] != "done":
        fail_job(rep, j)
        return job
    back = [masked_preview(v) for v in values if squash(v) not in squash(j.get("result", ""))]
    rep.check("Werte zurück", "alle", ("fehlt: " + ", ".join(back)) if back else "alle", not back, component="PII")
    ok, note = check_text(text, j.get("result", ""), "en", (), fall.get("reste", ()))
    rep.check("Inhalt", "Englisch, Zahlen/Namen gleich, nichts unübersetzt", note or "ok", ok)
    return job


def c_cloud_one(app, rep, fall):
    ctx = context(fall)
    chosen = {}

    def keep_one(items):
        for wanted in (CASES["bank"], "Max Beispiel"):
            for it in items:
                if wanted.split()[0] in (it.get("text") or ""):
                    chosen["text"] = it["text"]
                    return {it["index"]: "false_positive"}
        return {}
    job, j, report = cloud_text(app, rep, ctx, CASES["cloud"]["text"], keep_one)
    if not j:
        return job
    sent = " ".join(s["sent"] for s in cloud_sent(app, rep, j["id"]))
    rep.check("Bankname oder Berater gefragt", "ja", "ja" if chosen else "nein", bool(chosen), component="PII")
    if chosen:
        rep.check("„kein PII“ im Klartext gesendet", masked_preview(chosen["text"]), "ja" if chosen["text"] in sent else "nein", chosen["text"] in sent, component="PII")
    masked_here = protected_in(rep, CASES["cloud"]["text"])
    others = [v for v in personal_in(sent) if v in masked_here and v != chosen.get("text") and not chosen.get("text", "").startswith(v)]
    rep.check("Sonst unmaskiert gesendet", "nichts", ", ".join(masked_preview(v) for v in others) or "nichts", not others, component="PII")
    rep.check("Zustand", "done", j["state"] + (" – " + j["error"] if j.get("error") else ""), j["state"] == "done")
    return job


def c_cloud_secret(app, rep, fall):
    ctx = context(fall)
    job, j, report = cloud_text(app, rep, ctx, CASES["cloud"]["vertraulich"], lambda items: {})
    if not j:
        return job
    sent = cloud_sent(app, rep, j["id"])
    rep.check("Zustand", "failed", j["state"], j["state"] == "failed")
    rep.check("Meldung", "„Streng vertraulich…“", j.get("error", "") or "-", "vertraulich" in j.get("error", "").lower())
    rep.check("Gesendet", "nichts", "%d Aufrufe" % len(sent) if sent else "nichts", not sent)
    return job


def c_cloud_lost(app, rep, fall):
    ctx = context(fall)
    qa_flag(app, "platzhalter-verlieren")
    rep.step("Prüfmodus: die Antwort verliert einen Platzhalter")
    job, j, report = cloud_text(app, rep, ctx, CASES["cloud"]["text"], lambda items: {})
    qa_flag(app, "")
    if not j:
        return job
    cloud_sent(app, rep, j["id"])
    rep.check("Zustand", "failed", j["state"], j["state"] == "failed")
    rep.check("Meldung", "„…nicht unverändert…“", j.get("error", "") or "-", "unverändert" in j.get("error", ""))
    return job


def c_cloud_doc(app, rep, fall):
    ctx = context(fall)
    settings(app, dict(local_settings("", CASES["glossar"]), cloud_model=ctx["cloud"]))
    rep.step("Einstellungen: Cloud-Modell %s" % ctx["cloud"])
    case = next(d for d in CASES["dokumente"] if d["datei"] == CASES["cloud"]["dokument"])
    job, j = run_document(app, rep, case, "cloud", lambda items: {}, fall.get("reste", ()))
    if not j:
        return job
    rep.check("Rückfrage", "ja", "nein" if j["_report"].get("review") is None else "%d Funde" % len(j["_report"]["review"]),
              j["_report"].get("review") is not None, component="PII")
    sent = " ".join(s["sent"] for s in cloud_sent(app, rep, j["id"]))
    masked_here = protected_in(rep, " ".join(CASES["persoenlich"]))
    leaked = [v for v in personal_in(sent) if v in masked_here]
    rep.check("Unmaskiert gesendet", "nichts", ", ".join(masked_preview(v) for v in leaked) or "nichts", not leaked, component="PII")
    rep.check("Name zurück", "Musterfrau", "ja" if "Musterfrau" in j["_text"] else "nein", "Musterfrau" in j["_text"])
    iban = squash("DE02 1203 0000 0000 2020 51") in squash(j["_text"])
    rep.check("IBAN zurück", "DE02…51", "ja" if iban else "nein", iban)
    return job


def c_cloud_window(app, rep, fall):
    ctx = context(fall)
    settings(app, dict(local_settings("", []), cloud_model=ctx["cloud"]))
    app.call("POST", "uebersetzungen/zeigen", {})
    rep.step("Fenster mit „Übersetzungen“ geöffnet")
    time.sleep(3)
    job = start_job(app, rep, {"kind": "text", "text": CASES["cloud"]["text"], "from": "de", "to": "en", "where": "cloud"})
    if not job:
        return None
    ev = review_for(app, job["id"], min(60, max(1, rep.left())))
    if not rep.check("Rückfrage angekündigt", "ja", "ja" if ev else "nein", bool(ev), component="PII"):
        return job
    taken = False
    for _ in range(20):
        if app.call("GET", "pii/taken?id=" + ev["reviewID"]).get("taken"):
            taken = True
            break
        time.sleep(0.5)
    rep.check("Fenster übernimmt die Prüfung", "ja", "ja" if taken else "nein", taken)
    time.sleep(1.5)
    shot = os.path.join(rep.dir, "fenster-pii-pruefung.png")
    if screenshot(shot):
        seen = "PII-Pr" in ocr_text(shot).replace(" ", "")
        rep.step("Bildschirmfoto: %s (Titel „PII-Prüfung“ %s)" % (shot, "gefunden" if seen else "nicht gefunden"))
    try:
        pii(app, "POST", "/v1/review/%s/resolve" % ev["reviewID"], {"decisions": [], "default": "confirmed"})
        rep.step("Antwort: alles schützen")
    except RuntimeError as error:
        rep.step("Antwort nicht angenommen: %s" % error)
    follow(app, rep, job["id"])
    return job


# ---- GUI cases: the guest's part (the window is operated by abnahme-gui from the host) ----------

def GUI_FILES(fall):
    """The files a GUI case picks in the window's file dialog (put into the shared folder first)."""
    args = fall.get("args") or {}
    return [n for n in (args.get("dokument"), args.get("audio") and CASES["audio"]["datei"]) if n]


def gui_vorher(app, rep, fall):
    """The window starts from known settings: Apple for »Lokal«, Rhapsody for »Cloud«."""
    args = fall.get("args") or {}
    settings(app, dict(local_settings("apple", CASES["glossar"] if args.get("glossar", True) else []), cloud_model="rhapsody-4.1", target="en"))
    rep.step("Einstellungen: Apple (auf dem M4), Cloud Rhapsody, Zielsprache Englisch")
    return [j["id"] for j in view(app).get("jobs") or []]


def gui_job(app, rep, fall, prev):
    """The job the window started (the newest one that was not there before), once it has ended."""
    if (fall.get("args") or {}).get("kein_auftrag"):
        return None
    known, end = set(prev.get("jobs") or []), time.time() + 20
    live = []
    while time.time() < end:
        jobs = [j for j in view(app).get("jobs") or [] if j["id"] not in known]
        new = [j for j in jobs if not j.get("live")]
        live = [j for j in jobs if j.get("live")]
        if new:
            job = new[0]
            rep.step("Auftrag aus dem Fenster: %s (%s, %s)" % (job["id"], job.get("kind"), job.get("state")))
            return follow(app, rep, job["id"]) or job
        time.sleep(1)
    if live:
        # »Beim Tippen«: the window translated while the text was typed; that is the result.
        job = live[0]
        rep.step("Übersetzt beim Tippen: %s (%s, %s)" % (job["id"], job.get("kind"), job.get("state")))
        return follow(app, rep, job["id"]) or job
    rep.fail("das Fenster hat keinen Auftrag gestartet", "app")
    return None


def _expected_model(model):
    return ("apple-translate", "apple-fm-system") if model == "apple" else (model,)


def _model_ok(model, job):
    """The model that did it: the one chosen, or (since brain-setup 0.21.9) Canto when Apple
    could not translate the text safely and the note says so."""
    got = job.get("model", "")
    if got in _expected_model(model):
        return True
    return model == "apple" and got == "canto-4" and "übersetzt hat Canto" in (job.get("note") or "")


def p_models(app, rep, fall, job):
    c_models(app, rep, fall)


def p_text(app, rep, fall, job):
    if not job:
        return
    ctx = context(fall)
    case = ctx["case"]
    rep.block("Ergebnis", job.get("result", ""))
    if job["state"] != "done":
        return fail_job(rep, job)
    if ctx["model"]:
        want = " oder ".join(_expected_model(ctx["model"])) + (" (oder canto-4 mit Hinweis)" if ctx["model"] == "apple" else "")
        rep.check("Modell", want, job.get("model", ""), _model_ok(ctx["model"], job), component="app")
    ok, note = check_text(case["text"], job.get("result", ""), case["to"], case.get("pruefen", ()), fall.get("reste", ()))
    rep.check("Inhalt", "Sprache %s, Zahlen/Namen gleich, nichts unübersetzt" % case["to"], note or "ok", ok)


def p_improve(app, rep, fall, job):
    if not job:
        return
    case = context(fall)["case"]
    result = job.get("result", "")
    rep.block("Ergebnis", result)
    if job["state"] != "done":
        return fail_job(rep, job)
    ok, note = check_text(case["text"], result, "de")
    rep.check("Inhalt", "Deutsch, Zahlen/Namen gleich", note or "ok", ok)
    rep.check("Geändert", "ja", "nein" if squash(result) == squash(case["text"]) else "ja", squash(result) != squash(case["text"]))
    rep.check("Anrede formell", "„Sehr geehrte…“", "ja" if re.search(r"Sehr geehrte", result) else "nein", bool(re.search(r"Sehr geehrte", result)))
    du = re.search(r"\b(du|dich|dir|dein|deine)\b", result)
    rep.check("Sie statt du", "kein „du/dich/dir“", "gefunden" if du else "keins", not du)


def p_document(app, rep, fall, job):
    # the window case opened the result (»Öffnen«): Word must not keep holding the file
    if any(s.get("klicke") == "Öffnen" for s in fall.get("schritte") or ()):
        ended = close_office()
        if ended:
            rep.step("geöffnetes Ergebnis geschlossen: %s" % ", ".join(ended))
    if not job:
        return
    case = context(fall)["case"]
    if job["state"] != "done":
        return fail_job(rep, job)
    src, out = job.get("file", ""), job.get("output", "")
    rep.step("Ergebnisdatei: %s (%s)" % (out, "%d Bytes" % os.path.getsize(out) if os.path.exists(out) else "fehlt"))
    if not os.path.exists(out):
        return rep.fail("keine Datei", "script")
    shutil.copyfile(out, os.path.join(rep.dir, os.path.basename(out)))
    doc_checks(rep, src, out, case["to"], case.get("ocr"), fall.get("reste", ()))


def p_audio(app, rep, fall, job):
    if not job:
        return
    case = CASES["audio"]
    text = job.get("input", "")
    rep.block("Erkannter Text", text)
    rep.block("Übersetzung", job.get("result", ""))
    if job["state"] != "done":
        return fail_job(rep, job)
    found = [w for w in case["erwartet"] if w.lower()[:8] in text.lower()]
    rep.check("Begriffe erkannt", "mind. einer von %d" % len(case["erwartet"]), ", ".join(found) or "keiner", bool(found))
    if (fall.get("args") or {}).get("uebersetzen"):
        result = job.get("result", "")
        rep.check("Übersetzt", "en", language(result) or "?", language(result) == "en")


def p_cloud(app, rep, fall, job):
    if not job:
        return
    text = CASES["cloud"]["text"]
    values = protected_in(rep, text)
    plain_value = (fall.get("args") or {}).get("klartext", "")
    rep.block("Ergebnis", job.get("result", ""))
    sent = cloud_sent(app, rep, job["id"])
    out_text = " ".join(s["sent"] for s in sent)
    rep.check("Gesendet", "maskiert", "%d Aufrufe" % len(sent) if sent else "nichts", bool(sent), component="PII")
    leaked = [v for v in personal_in(out_text) if v in values and not (plain_value and plain_value.split()[0] in v)]
    rep.check("Unmaskiert gesendet", "nichts", ", ".join(masked_preview(v) for v in leaked) or "nichts", not leaked, component="PII")
    if plain_value:
        rep.check("„Fehlalarm“ im Klartext gesendet", masked_preview(plain_value), "ja" if plain_value in out_text else "nein",
                  plain_value in out_text, component="PII")
    if job["state"] != "done":
        return fail_job(rep, job)
    back = [masked_preview(v) for v in values if squash(v) not in squash(job.get("result", ""))]
    rep.check("Werte zurück", "alle", ("fehlt: " + ", ".join(back)) if back else "alle", not back, component="PII")
    notes = quality_notes(text, job.get("result", ""), fall.get("reste", ()))
    rep.check("Inhalt", "nichts unübersetzt, keine Marken", "; ".join(notes) or "ok", not notes)


def p_cancelled(app, rep, fall, job):
    if not job:
        return
    rep.check("Zustand", "cancelled", job["state"], job["state"] == "cancelled", component="app")
