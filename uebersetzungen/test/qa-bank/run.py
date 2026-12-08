"""Bank QA of »Übersetzungen«: everyday bank texts and documents through the running Brain-Agent app
of this device, as a user would do it in the window. Only made-up content (faelle.json, dokumente/).

    macOS:   ~/.config/opencode/python-env/uebersetzungen/venv/bin/python run.py [options]
    Windows: %APPDATA%\\opencode\\python-env\\uebersetzungen\\venv\\Scripts\\python.exe run.py [options]

    --lokal-modell M   translate and improve with this local model (repeatable; compares them);
                       without it the app's own choice
    --cloud M          also the cloud path with model M: PII review, answers to it, what left the device
    --gui              with --cloud: the review dialog has to come up in the Brain-Agent window
    --nur text,verbessern,dokumente,audio,cloud,gui   only these parts
    --aus DIR          where the copies and results go (default: a new folder in the temp folder)

The app's port and token come from ~/.brain-setup/app.json; the token is never printed. Nothing is
sent to a cloud model without --cloud. Exit code 0 when every case is ok.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
DOCS = os.path.join(HERE, "dokumente")
CASES = json.load(open(os.path.join(HERE, "faelle.json"), encoding="utf-8"))
LANG_NAME = {"en": "Englisch", "de": "Deutsch"}
ROWS = []


# ---- the app -----------------------------------------------------------------------------------

class App:
    def __init__(self):
        self.base = os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup")
        try:
            lock = json.load(open(os.path.join(self.base, "app.json"), encoding="utf-8"))
        except (OSError, ValueError):
            sys.exit("Brain-Agent läuft nicht (keine app.json) – bitte die App starten.")
        self.url, self.token = "http://127.0.0.1:%d/api/" % lock["port"], lock["token"]
        self.reviews, self.seen = {}, threading.Condition()

    def call(self, method, path, body=None, timeout=60):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.url + path, data=data, method=method,
                                     headers={"X-Token": self.token, "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as res:
                return json.loads(res.read().decode("utf-8") or "null")
        except urllib.error.HTTPError as error:
            try:
                message = json.loads(error.read().decode("utf-8")).get("error", "")
            except ValueError:
                message = ""
            error.close()
            raise RuntimeError(message or "HTTP %d" % error.code)
        except urllib.error.URLError:
            raise RuntimeError("Brain-Agent antwortet nicht")

    def view(self, fresh=False):
        return self.call("GET", "uebersetzungen" + ("?refresh=1" if fresh else ""))

    def settings(self, s):
        self.call("POST", "uebersetzungen/settings", {"ue": {"settings": s}})

    def start(self, req):
        return self.call("POST", "uebersetzungen/start", {"ue": req})

    def wait(self, job_id, timeout=900):
        end = time.time() + timeout
        while time.time() < end:
            for j in self.view().get("jobs") or []:
                if j["id"] == job_id and j["state"] != "running":
                    return j
            time.sleep(1)
        return {"state": "failed", "error": "nach %d s nicht fertig" % timeout}

    def pii(self, method, path, body=None):
        res = self.call("POST", "pii", {"pii": {"method": method, "path": path, "body": json.dumps(body) if body is not None else ""}})
        if res.get("status", 500) >= 300:
            raise RuntimeError("PII-Dienst %s" % res.get("status"))
        return json.loads(res.get("body") or "{}")

    def listen(self):
        """The app's event stream (the window's own): PII reviews of cloud jobs come here."""
        def run():
            while True:
                try:
                    req = urllib.request.Request(self.url + "events", headers={"X-Token": self.token})
                    with urllib.request.urlopen(req, timeout=120) as res:
                        for raw in res:
                            line = raw.decode("utf-8", "replace").strip()
                            if line.startswith("data: "):
                                ev = json.loads(line[6:])
                                if ev.get("kind") == "pii":
                                    data = ev.get("data") or {}
                                    with self.seen:
                                        self.reviews.setdefault(data.get("sessionID", ""), []).append(data)
                                        self.seen.notify_all()
                except Exception:
                    time.sleep(1)
        threading.Thread(target=run, daemon=True).start()
        time.sleep(0.5)

    def review_for(self, job_id, timeout=60):
        """The review the app announced for this job's chat (each job is a chat of its own)."""
        session, end = "uebersetzung-" + job_id, time.time() + timeout
        with self.seen:
            while not self.reviews.get(session):
                left = end - time.time()
                if left <= 0:
                    return None
                self.seen.wait(left)
            return self.reviews[session].pop(0)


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


def check_text(source, result, to, wanted=()):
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
    if "⟦" in result or "⟧" in result:
        notes.append("Marken übrig")
    if "[[" in result:
        notes.append("Platzhalter übrig")
    for term in wanted:
        if not re.search(term, result, re.I):
            notes.append("fehlt: " + term)
    return not notes, "; ".join(notes)


def row(case, ok, seconds, note="", model=""):
    ROWS.append((case, "ok" if ok else "FEHLER", "%.1f" % seconds, model, note))
    print("  %-6s %-46s %6.1f s  %s %s" % ("ok" if ok else "FEHLER", case[:46], seconds, model, note), flush=True)


def sample(text):
    text = re.sub(r"\s+", " ", text or "").strip()
    print("         » " + text[:200] + ("…" if len(text) > 200 else ""), flush=True)


# ---- what a document holds ---------------------------------------------------------------------

def zip_text(path, pattern):
    with zipfile.ZipFile(path) as z:
        return {n: z.read(n).decode("utf-8", "replace") for n in z.namelist() if re.match(pattern, n)}


def plain(xml):
    return " ".join(a or b for a, b in re.findall(r"<(?:w|a):t(?:\s[^>]*)?>([^<]*)</(?:w|a):t>|<t(?:\s[^>]*)?>([^<]*)</t>", xml))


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
                "Zahlenformate": parts.get("xl/styles.xml", "").count("<numFmt ")}, plain(parts.get("xl/sharedStrings.xml", ""))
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


def compare(original, result):
    a, _ = structure(original)
    b, text = structure(result)
    notes = []
    for key, value in a.items():
        if key == "Schriften":
            if b.get(key, 0) < 2 and value >= 2:
                notes.append("nur eine Schrift")
        elif key == "Absätze":
            if abs(b.get(key, 0) - value) > 1:
                notes.append("Absätze %s statt %s" % (b.get(key), value))
        elif b.get(key) != value:
            notes.append("%s %s statt %s" % (key, b.get(key), value))
    return notes, text


# ---- the parts ---------------------------------------------------------------------------------

def text_cases(app, models, glossary):
    print("\nText übersetzen")
    for model in models:
        for case in CASES["text"]:
            app.settings(local_settings(model, glossary if case.get("glossar") else []))
            req = {"kind": "text", "text": case["text"], "from": case["from"], "to": case["to"],
                   "formality": case.get("formality", ""), "style": case.get("style", "")}
            t = time.time()
            try:
                j = app.wait(app.start(req)["id"], 300)
            except RuntimeError as error:
                row(case["fall"], False, time.time() - t, str(error), model)
                continue
            if j["state"] != "done":
                row(case["fall"], False, time.time() - t, j.get("error", ""), j.get("model", model))
                continue
            ok, note = check_text(case["text"], j.get("result", ""), case["to"], case.get("pruefen", ()))
            row(case["fall"], ok, time.time() - t, note, j.get("model", ""))
            sample(j.get("result"))


def improve_cases(app, models):
    print("\nText verbessern")
    for model in models:
        for case in CASES["verbessern"]:
            app.settings(local_settings(model, []))
            t = time.time()
            try:
                j = app.wait(app.start({"kind": "verbessern", "text": case["text"], "from": "de", "to": "de", "style": case["style"]})["id"], 300)
            except RuntimeError as error:
                row(case["fall"], False, time.time() - t, str(error), model)
                continue
            if j["state"] != "done":
                row(case["fall"], False, time.time() - t, j.get("error", ""), j.get("model", model))
                continue
            result = j.get("result", "")
            ok, note = check_text(case["text"], result, "de")
            if ok and squash(result) == squash(case["text"]):
                ok, note = False, "unverändert"
            if ok and case["style"] == "formell" and not re.search(r"Sehr geehrte", result):
                ok, note = False, "Anrede nicht formell"
            row(case["fall"], ok, time.time() - t, note, j.get("model", ""))
            sample(result)


def document_cases(app, models, out, glossary, where="", label="", answer=None):
    print("\nDokumente übersetzen" + label)
    for model in models:
        folder = os.path.join(out, "dokumente-" + (model or "standard") + ("-cloud" if where else ""))
        os.makedirs(folder, exist_ok=True)
        for case in CASES["dokumente"] if not where else [d for d in CASES["dokumente"] if d["datei"] == CASES["cloud"]["dokument"]]:
            if not where:
                app.settings(local_settings(model, glossary))
            src = os.path.join(folder, case["datei"])
            shutil.copyfile(os.path.join(DOCS, case["datei"]), src)
            t = time.time()
            name = "%s%s" % (case["datei"], " (Cloud)" if where else "")
            try:
                job = app.start({"kind": "dokument", "file": src, "to": case["to"], "where": where})
                if answer:
                    answer(job["id"])
                j = app.wait(job["id"], 1800)
            except RuntimeError as error:
                row(name, False, time.time() - t, str(error), model)
                continue
            if j["state"] != "done":
                row(name, False, time.time() - t, j.get("error", ""), j.get("model", model))
                continue
            stem, ext = os.path.splitext(case["datei"])
            want = os.path.join(folder, "%s (%s)%s" % (stem, LANG_NAME[case["to"]], ext))
            notes = []
            if os.path.normcase(j.get("output", "")) != os.path.normcase(want):
                notes.append("Name: " + os.path.basename(j.get("output", "")))
            if not os.path.exists(j.get("output", "")):
                row(name, False, time.time() - t, "keine Datei", j.get("model", ""))
                continue
            diffs, text = compare(src, j["output"])
            notes += diffs
            _, before = structure(src)
            if text.strip():
                if language(text) != case["to"]:
                    notes.append("Sprache %s" % (language(text) or "?"))
                lost = missing_facts(before, text)
                if lost:
                    notes.append("geändert/fehlt: " + ", ".join(lost[:4]))
                if "⟦" in text:
                    notes.append("Marken übrig")
                if "[[" in text:
                    notes.append("Platzhalter übrig")
            elif case.get("ocr"):
                notes.append("Text im Bild nicht lesbar (Prüfung)")
            row(name, not notes, time.time() - t, "; ".join(notes), j.get("model", ""))
            sample(text)
            if where:
                return j


def audio_case(app, out):
    print("\nSprache zu Text")
    case = CASES["audio"]
    src = os.path.join(DOCS, case["datei"])
    if not os.path.exists(src):
        return
    copy = os.path.join(out, case["datei"])
    shutil.copyfile(src, copy)
    t = time.time()
    try:
        j = app.wait(app.start({"kind": "audio", "file": copy, "from": case["from"]})["id"], 600)
    except RuntimeError as error:
        row("Sprachnachricht", False, time.time() - t, str(error))
        return
    text = j.get("input", "")
    found = [w for w in case["erwartet"] if w.lower()[:8] in text.lower()]
    row("Sprachnachricht", j["state"] == "done" and bool(found), time.time() - t,
        j.get("error", "") or ("" if found else "Begriffe nicht erkannt"), j.get("model", "") or "auf dem Gerät")
    sample(text)


# ---- Cloud: PII review, answers, what left the device -----------------------------------------

def masked_preview(value):
    value = value or ""
    return (value[:1] + "…" + value[-1:] if len(value) > 2 else "…") + " (%d)" % len(value)


def reset_decisions(app):
    """Decisions of earlier runs on the made-up values would hide the review: reset, one value at a time."""
    for value in CASES["persoenlich"] + [CASES["bank"]]:
        if value.strip():
            try:
                app.pii("POST", "/v1/decisions/reset-matching", {"q": value})
            except RuntimeError:
                pass


def answer_review(app, job_id, decide, report):
    """Takes the review of a cloud job as the window's dialog does and decides it."""
    ev = app.review_for(job_id, 60)
    if not ev:
        report["review"] = None
        return
    review = app.pii("POST", "/v1/review/%s/attend" % ev["reviewID"])
    items = review.get("items") or []
    report["review"] = items
    print("         Rückfrage: %d Fund(e)" % len(items))
    for it in items:
        print("           %-16s %s" % (it.get("entity_type", ""), masked_preview(it.get("text", ""))))
    decisions = decide(items)
    app.pii("POST", "/v1/review/%s/resolve" % ev["reviewID"],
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


def cloud_text_job(app, text, decide, name):
    t = time.time()
    report = {}
    try:
        job = app.start({"kind": "text", "text": text, "from": "de", "to": "en", "where": "cloud"})
    except RuntimeError as error:
        row(name, False, time.time() - t, str(error))
        return None, report, t
    worker = threading.Thread(target=answer_review, args=(app, job["id"], decide, report), daemon=True)
    worker.start()
    j = app.wait(job["id"], 600)
    worker.join(5)
    return j, report, t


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


def resolve(name, offered):
    """The app's id for a model as the tester names it: canto-4, »Canto 4 (Lokal)« or the router's
    id behind it. Local or cloud is what the app offers it as (the router's is_local)."""
    if not name:
        return name
    ids = {m["id"]: m for m in offered}
    if name in ids:
        return name
    for m in offered:
        if (m.get("name") or "").lower() == name.lower():
            return m["id"]
    names = opencode_names()
    target = names.get(name, name)
    for m in offered:
        if names.get(m["id"], m["id"]) == target:
            return m["id"]
    return None


def cloud_cases(app, model, glossary):
    print("\nCloud mit PII-Prüfung (%s)" % model)
    view = app.view(True)
    model = resolve(model, view.get("cloud_models") or []) or model
    if model not in [m["id"] for m in view.get("cloud_models") or []]:
        row("Cloud-Modell verfügbar", False, 0, "%s ist kein Cloud-Modell laut Router oder der PII-Schutz fehlt" % model)
        return
    if not app.call("GET", "pii").get("review"):
        row("Rückfragen eingeschaltet", False, 0, "die PII-Prüfung fragt auf diesem Gerät nicht nach")
    app.settings(dict(local_settings("", glossary), cloud_model=model))
    qa_flag(app, "")
    text = CASES["cloud"]["text"]
    values = personal_in(text)
    try:
        # 1. everything protected
        reset_decisions(app)
        j, report, t = cloud_text_job(app, text, lambda items: {}, "Cloud: alles schützen")
        if j:
            notes = []
            if report.get("review") is None:
                notes.append("keine Rückfrage")
            else:
                asked = " ".join(it.get("text", "") for it in report["review"])
                miss = [masked_preview(v) for v in values if squash(v) not in squash(asked)]
                if miss:
                    notes.append("nicht gefragt: " + ", ".join(miss))
            sent = qa_log(app, j.get("id", ""))
            out_text = " ".join(s["sent"] for s in sent)
            if not sent:
                notes.append("nichts gesendet?")
            elif "[[" not in out_text:
                notes.append("keine Platzhalter im Gesendeten")
            leaked = personal_in(out_text)
            if leaked:
                notes.append("UNMASKIERT gesendet: " + ", ".join(masked_preview(v) for v in leaked))
            if j["state"] != "done":
                notes.append(j.get("error", ""))
            else:
                back = [masked_preview(v) for v in values if squash(v) not in squash(j.get("result", ""))]
                if back:
                    notes.append("nicht zurück: " + ", ".join(back))
                ok, note = check_text(text, j.get("result", ""), "en")
                if note:
                    notes.append(note)
            row("Cloud: alles schützen", not notes, time.time() - t, "; ".join(notes), j.get("model", ""))
            if sent:
                print("         gesendet (maskiert): " + re.sub(r"\s+", " ", out_text)[:200])
            sample(j.get("result"))

        # 2. one value is not personal (the bank's own name, else the adviser)
        reset_decisions(app)
        chosen = {}

        def keep_one(items):
            for wanted in (CASES["bank"], "Max Beispiel"):
                for it in items:
                    if wanted.split()[0] in (it.get("text") or ""):
                        chosen["text"] = it["text"]
                        return {it["index"]: "false_positive"}
            return {}
        j, report, t = cloud_text_job(app, text, keep_one, "Cloud: ein Wert ist kein PII")
        if j:
            notes = []
            sent = " ".join(s["sent"] for s in qa_log(app, j.get("id", "")))
            if not chosen:
                notes.append("weder Bankname noch Berater wurde gefragt")
            elif chosen["text"] not in sent:
                notes.append("„kein PII“ nicht beachtet")
            others = [v for v in personal_in(sent) if v != chosen.get("text") and not chosen.get("text", "").startswith(v)]
            if others:
                notes.append("UNMASKIERT gesendet: " + ", ".join(masked_preview(v) for v in others))
            if j["state"] != "done":
                notes.append(j.get("error", ""))
            row("Cloud: ein Wert ist kein PII", not notes, time.time() - t,
                "; ".join(notes) or ("im Klartext: " + masked_preview(chosen.get("text", ""))), j.get("model", ""))

        # 3. »Streng vertraulich« never goes out
        reset_decisions(app)
        j, report, t = cloud_text_job(app, CASES["cloud"]["vertraulich"], lambda items: {}, "Cloud: Streng vertraulich")
        if j:
            sent = qa_log(app, j.get("id", ""))
            ok = j["state"] == "failed" and "vertraulich" in (j.get("error", "").lower()) and not sent
            row("Cloud: Streng vertraulich abgelehnt", ok, time.time() - t, j.get("error", "") if ok else
                "Zustand %s, gesendet %d" % (j["state"], len(sent)))

        # 4. a placeholder lost on the way back: the job fails clearly
        reset_decisions(app)
        qa_flag(app, "platzhalter-verlieren")
        j, report, t = cloud_text_job(app, text, lambda items: {}, "Cloud: Platzhalter verloren")
        qa_flag(app, "")
        if j:
            ok = j["state"] == "failed" and "unverändert" in j.get("error", "")
            row("Cloud: verlorener Platzhalter → Fehler", ok, time.time() - t, j.get("error", "") or j["state"])

        # 5. a document
        reset_decisions(app)
        report = {}

        def answer(job_id):
            threading.Thread(target=answer_review, args=(app, job_id, lambda items: {}, report), daemon=True).start()
        j = document_cases(app, [""], tempfile.mkdtemp(prefix="qa-cloud-"), glossary, "cloud", " (Cloud)", answer)
        if j:
            sent = " ".join(s["sent"] for s in qa_log(app, j.get("id", "")))
            leaked = personal_in(sent)
            _, text_out = structure(j["output"])
            notes = []
            if report.get("review") is None:
                notes.append("keine Rückfrage")
            if leaked:
                notes.append("UNMASKIERT gesendet: " + ", ".join(masked_preview(v) for v in leaked))
            if not sent:
                notes.append("nichts gesendet?")
            if "Musterfrau" not in text_out:
                notes.append("Name nicht zurück")
            if squash("DE02 1203 0000 0000 2020 51") not in squash(text_out):
                notes.append("IBAN nicht zurück")
            row("Cloud-Dokument: maskiert und zurück", not notes, 0, "; ".join(notes), j.get("model", ""))
    finally:
        qa_flag(app)
        reset_decisions(app)


def gui_case(app, model, out):
    print("\nFenster: Rückfrage sichtbar")
    reset_decisions(app)
    app.settings(dict(local_settings("", []), cloud_model=model))
    app.call("POST", "uebersetzungen/zeigen", {})
    time.sleep(3)
    t = time.time()
    job = app.start({"kind": "text", "text": CASES["cloud"]["text"], "from": "de", "to": "en", "where": "cloud"})
    ev = app.review_for(job["id"], 60)
    if not ev:
        row("Fenster zeigt die PII-Prüfung", False, time.time() - t, "keine Rückfrage")
        return
    taken = False
    for _ in range(20):
        if app.call("GET", "pii/taken?id=" + ev["reviewID"]).get("taken"):
            taken = True
            break
        time.sleep(0.5)
    time.sleep(1.5)
    shot = os.path.join(out, "fenster-pii-pruefung.png")
    seen = screenshot(shot) and "PII-Pr" in ocr_text(shot).replace(" ", "")
    try:
        app.pii("POST", "/v1/review/%s/resolve" % ev["reviewID"], {"decisions": [], "default": "confirmed"})
    except RuntimeError:
        pass
    j = app.wait(job["id"], 600)
    note = "Fenster hat die Prüfung übernommen" if taken else "Fenster hat die Prüfung nicht übernommen"
    note += "; Titel im Bildschirmfoto %s" % ("gefunden" if seen else "nicht gefunden (Foto: %s)" % shot)
    row("Fenster zeigt die PII-Prüfung", taken, time.time() - t, note, j.get("model", ""))
    reset_decisions(app)


def screenshot(path):
    try:
        if sys.platform == "darwin":
            subprocess.run(["screencapture", "-x", path], timeout=30, capture_output=True)
        elif os.name == "nt":
            ps = ("Add-Type -AssemblyName System.Windows.Forms,System.Drawing;"
                  "$b=[System.Windows.Forms.SystemInformation]::VirtualScreen;"
                  "$i=New-Object System.Drawing.Bitmap $b.Width,$b.Height;"
                  "$g=[System.Drawing.Graphics]::FromImage($i);$g.CopyFromScreen($b.Left,$b.Top,0,0,$i.Size);"
                  "$i.Save('%s')" % path.replace("'", "''"))
            subprocess.run(["powershell", "-NoProfile", "-Command", ps], timeout=60, capture_output=True)
    except (OSError, subprocess.SubprocessError):
        return False
    return os.path.exists(path) and os.path.getsize(path) > 1000


# ---- main --------------------------------------------------------------------------------------

def local_settings(model, glossary):
    s = {"target": "en", "glossary": glossary, "model": "", "text_model": ""}
    if model:
        s["model"] = model
        if model != "apple-translate":  # Apple Translation cannot improve or keep a style
            s["text_model"] = model
    return s


def main(argv=None):
    p = argparse.ArgumentParser(description="Bank-QA der Übersetzungen")
    p.add_argument("--lokal-modell", action="append", default=[])
    p.add_argument("--cloud", default="")
    p.add_argument("--gui", action="store_true")
    p.add_argument("--nur", default="")
    p.add_argument("--aus", default="")
    a = p.parse_args(argv)
    parts = set(filter(None, a.nur.split(","))) or {"text", "verbessern", "dokumente", "audio", "cloud", "gui"}
    out = a.aus or tempfile.mkdtemp(prefix="brain-qa-bank-")
    os.makedirs(out, exist_ok=True)
    app = App()
    view = app.view(True)
    if not view.get("installed"):
        sys.exit("Übersetzungen sind auf diesem Gerät nicht installiert.")
    offered = view.get("models") or []
    local = [m["id"] for m in offered]
    print("Lokale Modelle laut Router: %s · Cloud-Modelle: %s · Ergebnisse: %s" % (
        ", ".join(local) or "keine", ", ".join(m["id"] for m in view.get("cloud_models") or []) or "keine", out))
    models = []
    for m in a.lokal_modell:
        found = resolve(m, offered)
        if not found:
            row("Modell %s lokal" % m, False, 0, "nicht lokal laut Router (is_local) oder nicht freigegeben")
        else:
            models.append(found)
    if not a.lokal_modell:
        models = [""]
    glossary = CASES["glossar"]
    before = view.get("settings") or {}
    try:
        app.listen()
        if "text" in parts:
            text_cases(app, models, glossary)
        if "verbessern" in parts:
            improve_cases(app, models)
        if "dokumente" in parts:
            document_cases(app, models, out, glossary)
        if "audio" in parts:
            audio_case(app, out)
        if a.cloud and "cloud" in parts:
            cloud_cases(app, a.cloud, glossary)
        if a.cloud and a.gui and "gui" in parts:
            gui_case(app, a.cloud, out)
    finally:
        app.settings(before)
    bad = [r for r in ROWS if r[1] != "ok"]
    print("\n%-46s %-7s %7s  %-24s %s" % ("Fall", "Ergebnis", "Sek.", "Modell", "Hinweis"))
    for case, state, seconds, model, note in ROWS:
        print("%-46s %-7s %7s  %-24s %s" % (case[:46], state, seconds, model[:24], note[:160]))
    print("\n%d Fälle, %d FEHLER" % (len(ROWS), len(bad)))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
