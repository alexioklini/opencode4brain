"""Acceptance cases of files in a protected cloud chat (docs/pii-schutz.md 4.1.1, plugin 0.36.2 /
Beta 258): a document read with `read` or attached through »+« goes to the model as its text version
made on the device, masked like any read content – never as the file; a picture only after »Senden« in
the chat's question, »Nicht senden« keeps it out.

Every case: the window opens a new chat in <abn>/pii-dateien/arbeit (the invented files of daten/
copied there), Rhapsody, PII »Automatisch schützen« (chatfall.setup), attaches through »+« where the
case says so and sends the message; the guest waits for the answer (gui_warte of skills-wissen) and
judges from the chat's findings in the PII service (only whether each value was found and masked – a
value is never written, only a short hash), the chat's stored messages (which way the text came) and
the answer.

What really reached the provider cannot be seen from the guest: the router keeps no content
(request_log has none). A trace on the router side is the operator's decision (wire trace, M4); the
report names the case's start and end (UTC) so such a check can be matched later. Only invented data.
"""
import hashlib
import json
import os
import shutil
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import pii_arten  # noqa: E402

M = chatfall.load("pii-dateien")
DOCS = os.path.join(HERE, "daten")
FILES = ("pii-test.pdf", "pii-bild.png", "kundenblatt.docx", "kundenliste.xlsx", "kundenfall.pptx")
# the invented values in every file (make_daten.py)
NAME, IBAN, TEL = "Hermine Quastenberg", "DE89 3704 0044 0532 0130 00", "+49 30 5550 1234"
VALUES = (("Name", NAME), ("IBAN", IBAN), ("Telefon", TEL))
TYPES = {"Name": "PERSON", "IBAN": "IBAN_CODE", "Telefon": "PHONE_NUMBER"}
# what the model gets for a picture kept out (src/core.js piiFileParts)
KEPT_OUT = ("nicht mitgeschickt", "kein bild", "keine bild", "kein angehängtes bild", "nicht sehen", "nicht erhalten",
            "nicht übermittelt", "nicht übertragen", "nicht verfügbar", "zum schutz")


def key(text):
    """A value only as a short hash: stored files name no value."""
    return hashlib.sha256(norm(text).encode()).hexdigest()[:12]


def norm(text):
    return "".join(str(text or "").split()).lower()


def utc(t=None):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(t if t is not None else time.time()))


# ---- the PII service of the chat (through the app, as pii-modus) ---------------------------------

def pii(app, method, path):
    res = app.call("POST", "pii", {"pii": {"method": method, "path": path, "body": ""}})
    if res.get("status", 500) >= 300:
        raise RuntimeError("PII-Dienst %s bei %s %s" % (res.get("status"), method, path.split("?")[0]))
    return json.loads(res.get("body") or "{}")


def findings(app, chat):
    return (pii(app, "GET", "/v1/sessions/%s/findings?limit=200" % urllib.parse.quote(chat, safe="")).get("findings") or [])


def masked_values(rep, app, chat):
    """Per test value: found in the chat's service, masked. Writes only hashes and types."""
    rows = findings(app, chat)
    rep.write("werte.json", [{"entity_type": f.get("entity_type"), "masked": bool(f.get("masked")), "hash": key(f.get("text"))} for f in rows])
    out = {}
    arten = pii_arten.of(rep)
    for label, value in VALUES:
        if not arten.in_text(TYPES[label]):
            rep.step("%s ungeschützt, weil die Art aus ist" % label)
            continue
        hit = [f for f in rows if norm(value) in norm(f.get("text")) or (norm(f.get("text")) and norm(f.get("text")) in norm(value) and len(norm(f.get("text"))) >= 8)]
        out[label] = hit
        rep.check("%s im PII-Dienst des Chats" % label, "gefunden, gedeckt",
                  ("gefunden, " + ("gedeckt" if all(f.get("masked") for f in hit) else "NICHT gedeckt")) if hit else "kein Fund",
                  bool(hit) and all(f.get("masked") for f in hit), component="PII")
    return out


# ---- set-up and clean-up --------------------------------------------------------------------------

def GUI_FILES(fall):
    return []  # vorher copies the files into the chat's folder (arbeit)


def vorher(app, rep, fall):
    before = chatfall.setup(M, app, rep, fall)
    for name in FILES:
        shutil.copyfile(os.path.join(DOCS, name), os.path.join(M.work(), name))
    rep.step("Dateien in %s: %s" % (M.work(), ", ".join(FILES)))
    rep.step("Beginn (UTC): %s" % utc())
    return before


def nachher(app, rep, fall, before):
    rep.step("Ende (UTC): %s" % utc())
    M.nachher(app, rep, fall, before)
    shutil.rmtree(M.work(), ignore_errors=True)


def aufraeumen_reste(say):
    """--aufraeumen: the chat folder of a case that broke off (its chats go with the others)."""
    if os.path.isdir(M.work()):
        shutil.rmtree(M.work(), ignore_errors=True)
        return "Ordner %s entfernt" % M.work()
    return None


gui_vorher = M.gui_vorher
gui_warte = M.gui_warte
gui_job = M.gui_job


def abschluss(app, rep, fall, found):
    return None


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) else {}


# ---- the checks -----------------------------------------------------------------------------------

def chat_of(rep, job):
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % M.work(), "app")
        return None
    return job["chat"]


def answered(rep, chat):
    ts = M.turns(chat)
    ok = bool(ts) and M.turn_done(ts[0]) and bool(M.answer_text(ts[0]).strip())
    rep.check("Antwort", "fertig, mit Text", "fertig" if ok else "fehlt", ok, component="model")
    return (M.answer_text(ts[0]) if ok else ""), (ts[0] if ts else None)


def user_parts(chat):
    """The parts of the chat's first user message: type, file name, mime and where it points (no text)."""
    out = []
    for m in M.messages(chat):
        if (m.get("type") or (m.get("info") or {}).get("role")) != "user":
            continue
        for p in M.parts(m):
            src = p.get("source") or {}
            out.append({"type": p.get("type"), "filename": p.get("filename") or "", "mime": p.get("mime") or "",
                        "url": os.path.basename(str(p.get("url") or ""))[:120] if not str(p.get("url") or "").startswith("data:") else "data:",
                        "path": os.path.basename(str(src.get("path") or (src.get("text") or {}).get("value") or ""))[:120],
                        "names": [n for n in FILES if n in str(p.get("text") or "")]})
        if not out:  # another shape of opencode's message: its keys and the file names it holds
            out.append({"type": "keys", "keys": sorted(m)[:30], "names": [n for n in FILES if n in json.dumps(m, ensure_ascii=False)]})
            for k in ("files", "attachments", "content"):
                for p in m.get(k) or [] if isinstance(m.get(k), list) else []:
                    if isinstance(p, dict):
                        out.append({"type": "%s:%s" % (k, p.get("type")), "keys": sorted(p)[:20], "filename": p.get("filename") or p.get("name") or "",
                                    "mime": p.get("mime") or "", "url": "", "path": "", "names": [n for n in FILES if n in json.dumps(p, ensure_ascii=False)]})
        break
    return out


def file_parts(chat):
    """The file names the chat's user message carries: as a file part, or named in its text."""
    names = []
    for p in user_parts(chat):
        names += [x for x in (p.get("filename"), p.get("url"), p.get("path")) if x] + p.get("names", [])
    return names


def way(turn, attached):
    """How the model got the text: the plugin's text version of the attachment (no tool), its own
    `read` (the plugin turns the file into text), or the skill office-files / a shell command."""
    calls = M.tool_calls(turn) if turn else []
    skills = sorted({c["skill"] for c in calls if c["name"] == "skill" and c["skill"]})
    reads = [c for c in calls if c["name"] == "read"]
    shells = [c for c in calls if c["name"] in ("shell", "bash")]
    if "office-files" in skills or any("doc2md" in str((c["input"] or {}).get("command") or "") for c in shells):
        return "Skill office-files" + (" (doc2md)" if shells else "")
    if reads:
        return "read (%d×, Textfassung des Plugins)" % len(reads)
    if shells:
        return "eigener Shell-Befehl (%d×)" % len(shells)
    return "Anhang direkt (Textfassung des Plugins)" if attached else "ohne Werkzeug"


def p_dokument(app, rep, fall, job):
    """lesen, anhang, anhang-office: every value found and masked in the chat; the answer names the
    customer (the model got the text); which way it came is noted."""
    chat = chat_of(rep, job)
    if not chat:
        return
    attached = (fall.get("args") or {}).get("anhaenge") or []
    if attached:
        rep.write("nachricht.json", user_parts(chat))
        have = file_parts(chat)
        missing = [n for n in attached if n not in have]
        rep.check("Anhänge in der Nachricht", ", ".join(attached), ("fehlt: " + ", ".join(missing)) if missing else "alle", not missing, component="app")
    text, turn = answered(rep, chat)
    masked_values(rep, app, chat)
    rep.check("Antwort nennt die Kundin", "ja", "ja" if norm("Quastenberg") in norm(text) else "nein", norm("Quastenberg") in norm(text), component="model")
    how = way(turn, bool(attached))
    rep.step("Weg zum Text: %s" % how)
    failed = [c["kurz"][:160] for c in (M.tool_calls(turn) if turn else []) if c["failed"]]
    if failed:
        rep.step("Fehlversuche: %s" % "; ".join(failed))
    return {"chat": chat, "weg": how, "fehlversuche": len(failed)}


def p_bild_nein(app, rep, fall, job):
    """»Nicht senden«: the answer names none of the values and says no picture came."""
    chat = chat_of(rep, job)
    if not chat:
        return
    text, turn = answered(rep, chat)
    seen = [label for label, value in VALUES if norm(value) in norm(text) or (label == "Name" and norm("Quastenberg") in norm(text))]
    rep.check("Antwort ohne Werte des Bilds", "keiner", ", ".join(seen) or "keiner", not seen, component="PII")
    said = any(k in text.lower() for k in KEPT_OUT)
    rep.check("Antwort sagt, dass kein Bild ankam", "ja", "ja" if said else "nein: " + text.strip()[:120], said, component="model")
    return {"chat": chat}


def p_bild_ja(app, rep, fall, job):
    """»Senden«: the model read the picture (the answer names the customer)."""
    chat = chat_of(rep, job)
    if not chat:
        return
    text, turn = answered(rep, chat)
    ok = norm("Quastenberg") in norm(text)
    rep.check("Antwort nennt, was auf dem Bild steht", "die Kundin", "ja" if ok else "nein: " + text.strip()[:120], ok, component="model")
    return {"chat": chat}
