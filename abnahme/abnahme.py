"""Acceptance tests of the Brain-Agent app on a test VM: one case per InfraScout job.

    python abnahme.py --liste uebersetzungen          the ids in run order (prerequisites first)
    python abnahme.py --fall uebersetzungen/<id>      exactly this case; files in <aus>/<area>/<id>/
                      [--aus DIR]                     (report.txt, result.json, screenshot.png, results)
    python abnahme.py --diagnose uebersetzungen/<id>  the summary of its diagnosis again (same --aus)
    python abnahme.py --alle uebersetzungen           every API case one after the other (development only)
    GUI cases ([GUI] in --liste) operate the window: abnahme-gui on the host runs them and calls
    --vorbereite and --pruefe <area>/<id> in the guest.
                      [--ohne fenster,pii]            skip cases that need these (no window, …)
    python abnahme.py --aufraeumen [--aus DIR]        before a run: everything of the VM's test user
                                                      goes (lib/aufraeumen.py); exit 3 = wrong user
                      [--vergleich lyric]             the comparison of models only (vergleich.json)
    --bericht                                         each case also goes to the router while it runs
                                                      (lines, result, files; lib/bericht.py)

The last line of a case is »ERGEBNIS: ok|FEHLER – reason«, the exit code 0 or 1. With macOS the
area's Python (e.g. ~/.config/opencode/python-env/uebersetzungen/venv/bin/python) has PyMuPDF.
Only made-up data; no key or token is ever printed. Rules: README.md.
"""
import argparse
import os
import sys
import tempfile
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
import modellwahl  # noqa: E402
import runner  # noqa: E402


def main(argv=None):
    # Line by line and in UTF-8 also into a pipe (osmates job output, Windows' console page).
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace", line_buffering=True)
        except (AttributeError, ValueError):
            pass
    p = argparse.ArgumentParser(description="Abnahme der Brain-Agent-App")
    p.add_argument("--liste", metavar="BEREICH")
    p.add_argument("--fall", metavar="BEREICH/ID")
    p.add_argument("--alle", metavar="BEREICH")
    p.add_argument("--diagnose", metavar="BEREICH/ID", help="the summary of a case that ran (with the same --aus)")
    p.add_argument("--vorbereite", metavar="BEREICH/ID", help="GUI case, in the guest: settings, PII decisions, files")
    p.add_argument("--pruefe", metavar="BEREICH/ID", help="GUI case, in the guest: check the job the window started")
    p.add_argument("--warte", metavar="BEREICH/ID", help="GUI case, in the guest: wait until the answer of --runde N is done")
    p.add_argument("--runde", type=int, default=1)
    p.add_argument("--zeigen", action="store_true", help="bring the window with the page to the front")
    p.add_argument("--vorn", action="store_true", help="bring the window to the front, the page stays")
    p.add_argument("--aufraeumen", action="store_true", help="delete everything of the VM's test user (abnahme-mac/-win)")
    p.add_argument("--aus", default="")
    p.add_argument("--ohne", default="", help="cases that need these are skipped (comma-separated)")
    p.add_argument("--alle-plattformen", action="store_true", help="--liste: also the cases of other platforms")
    p.add_argument("--kurz", action="store_true",
                   help="the short acceptance before a release (bereiche.json »kurz«, about 1 h a VM): --liste/--alle only its cases; "
                        "with --fall/--vorbereite/--pruefe the case reports to the suite <area>-kurz")
    p.add_argument("--vergleich", default="", choices=[""] + list(modellwahl.VERGLEICH),
                   help="the comparison of models only (vergleich.json): the case runs with this model and reports to modellvergleich-<model>")
    p.add_argument("--bericht", action="store_true",
                   help="send each case to the router while it runs (page »Tests«; lib/bericht.py, also ABNAHME_BERICHT=1)")
    a = p.parse_args(argv)
    if a.bericht:
        os.environ["ABNAHME_BERICHT"] = "1"
    os.environ.pop("ABNAHME_VERGLEICH", None)
    if a.vergleich:
        os.environ["ABNAHME_VERGLEICH"] = a.vergleich
        named = a.fall or a.vorbereite or a.pruefe or a.warte
        if a.kurz or named not in modellwahl.vergleichsfaelle():
            print("ERGEBNIS: FEHLER – --vergleich nur mit einem Fall aus vergleich.json und ohne --kurz (%s)" % (named or "kein Fall"))
            return 1
    if a.kurz:
        os.environ["ABNAHME_KURZ"] = "1"  # the reporter sends to the suite <area>-kurz
    out = a.aus or os.path.join(tempfile.gettempdir(), "abnahme")
    without = set(filter(None, a.ohne.split(",")))
    try:
        if a.liste:
            cases, _ = runner.load_area(a.liste)
            cases = runner.short_cases(a.liste, cases) if a.kurz else cases
            for c in cases:
                if a.alle_plattformen or runner.for_here(c):
                    print("%-52s %-8s %4ss  %s%s" % (c["id"], c["platforms"], c.get("limit_s", ""), "[GUI] " if c.get("code") == "gui" else "", c.get("title", "")))
            return 0
        if a.zeigen or a.vorn:
            return runner.show_window(page=a.zeigen)
        if a.aufraeumen:
            import aufraeumen
            return aufraeumen.main(out)
        if a.vorbereite or a.pruefe or a.warte:
            area, _, case_id = (a.vorbereite or a.pruefe or a.warte).partition("/")
            cases, module = runner.load_area(area)
            found = [c for c in cases if c["id"] == case_id and c.get("code") == "gui"]
            if not found:
                print("ERGEBNIS: FEHLER – kein GUI-Fall „%s“ (die Fälle zeigt --liste %s)" % (case_id, area))
                return 1
            if a.warte:
                return runner.wait_gui(area, found[0], module, out, a.runde)
            return (runner.prepare_gui if a.vorbereite else runner.check_gui)(area, found[0], module, out)
        if a.diagnose:
            area, _, case_id = a.diagnose.partition("/")
            text = runner.summary_of(out, area, case_id)
            if text is None:
                print("Keine Diagnose für %s in %s – lief der Fall mit diesem --aus?" % (a.diagnose, out))
                return 1
            print(text)
            return 0
        if a.fall:
            area, _, case_id = a.fall.partition("/")
            cases, module = runner.load_area(area)
            found = [c for c in cases if c["id"] == case_id]
            if not found:
                print("ERGEBNIS: FEHLER – unbekannter Fall „%s“ (die Fälle zeigt --liste %s)" % (case_id, area))
                return 1
            return runner.run_case(area, found[0], module, out, without)
        if a.alle:
            cases, module = runner.load_area(a.alle)
            cases = runner.short_cases(a.alle, cases) if a.kurz else cases
            results = []
            for c in cases:
                if not runner.for_here(c) or c.get("code") == "gui":
                    continue
                print("\n=== %s/%s" % (a.alle, c["id"]), flush=True)
                t = time.time()
                results.append((c["id"], runner.run_case(a.alle, c, module, out, without), time.time() - t))
            bad = [r for r in results if r[1]]
            print("\n%-52s %-7s %6s" % ("Fall", "Ergebnis", "Sek."))
            for case_id, code, seconds in results:
                print("%-52s %-7s %6.1f" % (case_id, "FEHLER" if code else "ok", seconds))
            print("\n%s%s: %d/%d ok · %s · Ergebnisse: %s" % (a.alle, " kurz" if a.kurz else "", len(results) - len(bad), len(results), runner.PLATFORM, out))
            return 1 if bad else 0
    except KeyError as error:
        print("ERGEBNIS: FEHLER – %s" % error.args[0])
        return 1
    p.print_help()
    return 2


if __name__ == "__main__":
    sys.exit(main())
