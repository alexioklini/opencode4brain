"""Area »last«: Mail und Kalender unter Last. brain-mail against the large invented mailbox and
calendar of mail-kalender/last (20 000 mails, 2 000 appointments, daten.py), one case per step of
the measurement (messen.py plan()): every step three times, the median must stay within its limit
(2 s) and the count of what came back must be the one of mail-kalender/last/README.md.

The load data and the test fence on it come from mail-kalender/last (messen.py: Fence, bm). A VM
without the load data – or win-test whose Outlook does not run with the profile »Brain-Last« –
skips every case with what to do. Only counts and times go into the report, never a subject or a
text of a mail.
"""
import base64
import importlib.util
import json
import os
import statistics
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
LAST = os.path.join(ROOT, "mail-kalender", "last")
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402


def _messen():
    """mail-kalender/last/messen.py (with its daten.py and mail-kalender/faelle.py). It imports them
    as »faelle« and »daten«: afterwards the import path and those names are as before, so another
    area's »import faelle« still finds its own."""
    path, names = list(sys.path), {n: sys.modules.get(n) for n in ("faelle", "daten", "messen")}
    try:
        sys.path.insert(0, LAST)
        spec = importlib.util.spec_from_file_location("abnahme_last_messen", os.path.join(LAST, "messen.py"))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
    finally:
        sys.path[:] = path
        for name, before in names.items():
            if before is None:
                sys.modules.pop(name, None)
            else:
                sys.modules[name] = before
    return module


M = _messen()
TIMEOUT_S = 160   # one call; brain-mail's own limit on a Mac is 150 s (osascript)
SETUP_HINT = {
    "windows": "Lastdaten nicht da: Outlook läuft nicht mit dem Profil »Brain-Last« – Outlook schließen, "
               "»schtasks /run /tn BrainLastOutlook«, danach zurück mit »BrainOutlookStandard« (mail-kalender/last/README.md)",
    "mac": "Lastdaten nicht da: kein Postfach »Brain-Last« – anlegen wie in mail-kalender/last/README.md (»Anlegen«)",
}


def loaded():
    """(True, folders) when brain-mail sees the folder »Brain-Last« under the fence, else (False, why)."""
    _, code, data = M.bm(["mail", "ordner"], 60)
    if code != 0 or not isinstance(data, dict) or data.get("ok") is False:
        return False, (data or {}).get("fehler") or (data or {}).get("art") or "keine Antwort"
    if M.daten.FOLDER not in json.dumps(data.get("ordner"), ensure_ascii=False):
        return False, SETUP_HINT.get(runner.PLATFORM, SETUP_HINT["mac"])
    return True, data.get("ordner")


def step_args(name):
    for step, args in M.plan():
        if step == name:
            return args
    raise KeyError("kein Schritt »%s« in messen.py" % name)


def read_id(rep):
    """The id of one load mail for »mail lesen«: the newest mail of the target sender (not timed);
    on a Mac whose search does not get through, Mail's number of a message (mac-last.js kennung)."""
    _, code, data = M.bm(["mail", "suchen", "--von", M.daten.TARGET_FROM, "--seit", "2025-12-12", "--max", "1"], TIMEOUT_S)
    hits = (data or {}).get("treffer") or [] if isinstance(data, dict) else []
    if hits and hits[0].get("id"):
        return hits[0]["id"]
    if runner.PLATFORM == "mac":
        got = M.faelle.via_brain_setup(os.path.join(LAST, "mac-last.js"), ["kennung"], timeout=120)
        try:
            number = json.loads(got[1].strip()).get("id") if got and got[0] == 0 else None
        except ValueError:
            number = None
        if number:
            rep.step("Kennung über Mail selbst (die Suche kam nicht durch)")
            return "a1." + base64.urlsafe_b64encode(("\x1f%s\x1f%s" % (M.daten.FOLDER, number)).encode()).decode().rstrip("=")
    return None


def c_vor(app, rep, fall):
    if not os.path.exists(M.faelle.program()):
        rep.fail("brain-mail fehlt: %s" % M.faelle.program(), "script")
        return None
    _, _, ver = M.bm(["version"], 30)
    rep.step("brain-mail %s" % ((ver or {}).get("version") if isinstance(ver, dict) else "?"))
    with M.Fence():
        _, code, st = M.bm(["pruefen"], 120)
        st = st if isinstance(st, dict) else {}
        # win-test: the profile »Brain-Last« has only an Outlook data file (.pst), no account – on
        # purpose, nothing syncs. brain-mail calls Outlook without an account not ready
        # (no »konten« in the answer, Hinweis »kein Konto«), but reads the data file all the same (Beta 128).
        pst_only = runner.PLATFORM == "windows" and not st.get("konten") and (st.get("ordner") or 0) >= 1
        if not rep.check("pruefen", "bereit", "bereit" if st.get("bereit") else
                         "Outlook-Datendatei ohne Konto" if pst_only else (st.get("fehler") or st.get("art") or "nicht bereit"),
                         code == 0 and (bool(st.get("bereit")) or pst_only), component="script"):
            return {"pruefen": st.get("art")}
        rep.check("Testsperre", "auf Brain-Last", st.get("abnahme") or "unbekannt", bool(st.get("abnahme")), component="script")
        ok, what = loaded()
        if not ok:
            rep.skip(what)
            return {"lastdaten": False}
    targets = M.daten.targets()
    rep.step("Lastdaten: %d Mails, %d Termine, %d Serien" % (targets["mails"], targets["termine"], targets["serien"]))
    return {"lastdaten": True}


def c_schritt(app, rep, fall):
    a = fall["args"]
    name, limit, runs = a["schritt"], float(a["grenze_s"]), int(a.get("laeufe") or 3)
    if not os.path.exists(M.faelle.program()):
        rep.fail("brain-mail fehlt: %s" % M.faelle.program(), "script")
        return None
    with M.Fence():
        ok, what = loaded()
        if not ok:
            rep.skip(what)
            return None
        args = step_args(name)
        if name == "mail-lesen":
            mail = read_id(rep)
            if not mail:
                rep.fail("keine Mail zum Lesen gefunden", "script")
                return None
            args = ["mail", "lesen", mail]
        times, results = [], []
        for i in range(runs):
            if results and results[-1]["art"] in ("nicht-erreichbar", "zeit"):
                break  # at the time limit once: the limit itself is the result (as messen.py)
            seconds, code, data = M.bm(args, TIMEOUT_S)
            times.append(round(seconds, 2))
            data = data if isinstance(data, dict) else {}
            results.append({"exit": code, "anzahl": M.count(data), "art": data.get("art"), "mehr": data.get("mehr"),
                            "fehler": data.get("fehler") if code else None})
            rep.step("Lauf %d: %.2f s, Antwort %s, %s Treffer%s" % (i + 1, seconds, code, results[-1]["anzahl"],
                                                                    ", mehr" if data.get("mehr") else ""))
    median = round(statistics.median(times), 2)
    last = results[-1]
    rep.write("kennzahlen.json", {"schritt": name, "median_s": median, "max_s": max(times), "laeufe": len(times),
                                  "grenze_s": limit, "anzahl": last["anzahl"], "mehr": bool(last["mehr"])})
    answered = last["exit"] == 0
    rep.check("Antwort", "ok", "ok" if answered else (last["fehler"] or last["art"] or "Fehler %s" % last["exit"]), answered,
              component="timeout" if last["art"] in ("nicht-erreichbar", "zeit") else "script")
    rep.check("Zeit (Median)", "≤ %s s" % ("%g" % limit).replace(".", ","),
              "%s s (max %s s, %d Läufe)" % (("%.2f" % median).replace(".", ","), ("%.2f" % max(times)).replace(".", ","), len(times)),
              median <= limit, component="timeout")
    if a.get("anzahl") is not None and answered:
        want = "%d%s" % (a["anzahl"], " und mehr" if a.get("mehr") else "")
        got = "%s%s" % (last["anzahl"], " und mehr" if last["mehr"] else "")
        rep.check("Treffer", want, got, last["anzahl"] == a["anzahl"] and (a.get("mehr") is None or bool(last["mehr"]) == a["mehr"]),
                  component="script")
    return {"median": median, "anzahl": last["anzahl"]}
