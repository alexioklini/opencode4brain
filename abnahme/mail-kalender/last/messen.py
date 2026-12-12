"""Load measurement of brain-mail against the invented load data (daten.py): every command three
times, median and maximum of the wall-clock time, with the count of what came back (never a subject
or a text). Runs in the guest, with the program and the release the acceptance uses (faelle.py).

The test fence points at the load data while it runs: <config>/mail-kalender/abnahme.json becomes
{"ordner": "Brain-Last", "marke": "ABN-MK"}; an existing fence file is put back as it was afterwards,
none is removed again. So brain-mail sees only the mailbox »Brain-Last« and marked appointments.

    python messen.py [--laeufe 3] [--nur suchen-text,...] [--aus <folder>]
    python messen.py mac <action> [args…]   (macOS: mac-last.js through Brain Setup, fence on)

Windows: Outlook must run with the profile »Brain-Last« (README.md). Result: a table on stdout and
messung-<platform>-<time>.json in --aus (default /Users/Shared/abn-last or C:\\Users\\Public\\abn-last).
"""
import argparse
import json
import os
import statistics
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import faelle  # noqa: E402  (mail-kalender/faelle.py: program, release, via_brain_setup)
import daten  # noqa: E402
import runner  # noqa: E402

FENCE = {"ordner": daten.FOLDER, "marke": "ABN-MK"}
OUT = "/Users/Shared/abn-last" if runner.PLATFORM == "mac" else r"C:\Users\Public\abn-last"


class Fence:
    """The fence on the load data for the time of the block, the earlier state put back after."""

    def __enter__(self):
        self.path = faelle.fence_file()
        try:
            with open(self.path, "rb") as f:
                self.before = f.read()
        except OSError:
            self.before = None
        os.makedirs(os.path.dirname(self.path), exist_ok=True)
        with open(self.path, "w", encoding="utf-8") as f:
            json.dump(FENCE, f)
        return self

    def __exit__(self, *exc):
        if self.before is None:
            try:
                os.remove(self.path)
            except OSError:
                pass
        else:
            with open(self.path, "wb") as f:
                f.write(self.before)


def bm(args, timeout):
    """(seconds, exit code, data) of one brain-mail call with its result on stdout."""
    env = dict(os.environ)
    token = faelle.release(timeout + 60)
    if token:
        env[faelle.RELEASE_ENV] = token
    t0 = time.perf_counter()
    try:
        res = subprocess.run([faelle.program()] + args + ["--ausgabe", "-"], capture_output=True, text=True,
                             encoding="utf-8", errors="replace", timeout=timeout, env=env)
    except subprocess.TimeoutExpired:
        return time.perf_counter() - t0, None, {"ok": False, "art": "zeit", "fehler": "keine Antwort in %d s" % timeout}
    s = time.perf_counter() - t0
    try:
        data = json.loads(res.stdout.strip())
    except ValueError:
        data = faelle.last_json(res.stdout) or {"ok": False, "fehler": "keine Antwort"}
    return s, res.returncode, data


def count(data):
    if not isinstance(data, dict):
        return None
    for key in ("treffer", "termine", "frei", "ordner"):
        if isinstance(data.get(key), list):
            return len(data[key])
    if data.get("betreff") is not None:
        return 1
    return None


def proc_stats():
    """Resident memory (MB) and CPU seconds so far of Outlook / Mail, None when not running."""
    try:
        if runner.PLATFORM == "windows":
            out = subprocess.run(["powershell", "-NoProfile", "-Command",
                                  "$p = Get-Process OUTLOOK -ErrorAction SilentlyContinue | Select-Object -First 1; "
                                  "if ($p) { '{0} {1}' -f [int]($p.WorkingSet64/1MB), $p.CPU }"],
                                 capture_output=True, text=True, timeout=30).stdout.split()
            return {"mb": int(out[0]), "cpu_s": float(out[1].replace(",", "."))} if len(out) == 2 else None
        out = subprocess.run(["/bin/ps", "-A", "-o", "rss=,cputime=,comm="], capture_output=True, text=True,
                             timeout=10).stdout
        for line in out.splitlines():
            if line.strip().endswith("/Mail.app/Contents/MacOS/Mail"):
                rss, cpu = line.split()[:2]
                parts = [float(x) for x in cpu.replace(",", ".").split(":")]
                secs = sum(v * 60 ** i for i, v in enumerate(reversed(parts)))
                return {"mb": int(rss) // 1024, "cpu_s": round(secs, 2)}
    except (OSError, subprocess.SubprocessError, ValueError, IndexError):
        pass
    return None


def plan():
    z = daten.targets()
    seit, jahr = z["seit"], (daten.ANCHOR.replace(year=daten.ANCHOR.year - 1)).strftime("%Y-%m-%d")
    s = ["--seit", seit]
    return [
        ("pruefen", ["pruefen"]),
        ("mail-ordner", ["mail", "ordner"]),
        ("suchen-text", ["mail", "suchen", "--text", z["text"]] + s),
        ("suchen-von", ["mail", "suchen", "--von", z["von"]] + s),
        ("suchen-betreff", ["mail", "suchen", "--betreff", z["betreff"]] + s),
        ("suchen-keiner", ["mail", "suchen", "--text", z["keiner"]] + s),
        ("ungelesen", ["mail", "suchen", "--ungelesen"] + s),
        ("mail-lesen", None),  # the id of the first hit of suchen-von over a year
        ("suchen-von-jahr", ["mail", "suchen", "--von", z["von"], "--seit", jahr]),
        ("suchen-keiner-jahr", ["mail", "suchen", "--text", z["keiner"], "--seit", jahr]),
        ("termine-tag", ["kalender", "termine", "--von", z["tag"], "--bis", z["tag"]]),
        ("termine-woche", ["kalender", "termine", "--von", z["woche"][0], "--bis", z["woche"][1]]),
        ("termine-monat", ["kalender", "termine", "--von", z["monat"][0], "--bis", z["monat"][1], "--max", "200"]),
        ("frei-tag", ["kalender", "frei", "--von", z["tag"], "--bis", z["tag"], "--dauer", "30"]),
    ]


def measure(runs, only, timeout, read_id=None):
    rows = []
    with Fence():
        for name, args in plan():
            if only and name not in only:
                continue
            if name == "mail-lesen":
                if not read_id:
                    _, _, d = bm(["mail", "suchen", "--von", daten.TARGET_FROM, "--seit", "2025-12-12", "--max", "1"], timeout)
                    hits = (d or {}).get("treffer") or []
                    read_id = hits[0]["id"] if hits else None
                if not read_id:
                    rows.append({"befehl": name, "fehler": "keine Kennung"})
                    continue
                args = ["mail", "lesen", read_id]
            times, results = [], []
            before = proc_stats()
            for i in range(runs):
                if i >= 1 and any(r["art"] in ("nicht-erreichbar", "zeit") for r in results):
                    break  # at the time limit once: the limit itself is the result (owner, 2026-12-12)
                s, code, data = bm(args, timeout)
                times.append(round(s, 2))
                results.append({"exit": code, "anzahl": count(data), "art": (data or {}).get("art"),
                                "mehr": (data or {}).get("mehr")})
                if name == "suchen-von-jahr" and code == 0 and not read_id:
                    hits = data.get("treffer") or []
                    read_id = hits[0]["id"] if hits else None
            after = proc_stats()
            row = {"befehl": name, "args": [a if a != read_id else "<id>" for a in args], "s": times,
                   "median": round(statistics.median(times), 2), "max": max(times), "ergebnisse": results}
            if before and after:
                row["app_cpu_s"] = round(after["cpu_s"] - before["cpu_s"], 1)
                row["app_mb"] = after["mb"]
            rows.append(row)
            r0 = results[-1]
            print("%-20s median %7.2f s  max %7.2f s  exit %s  anzahl %s%s%s" % (
                name, row["median"], row["max"], r0["exit"], r0["anzahl"], "  mehr" if r0["mehr"] else "",
                ("  art " + str(r0["art"])) if r0["art"] else "") +
                ("  App-CPU %.1f s, %d MB" % (row["app_cpu_s"], row["app_mb"]) if "app_cpu_s" in row else ""), flush=True)
    return rows


def main():
    if len(sys.argv) > 1 and sys.argv[1] == "mac":
        with Fence():  # Brain Setup runs the script only with the release »abnahme«, valid while a fence is on
            got = faelle.via_brain_setup(os.path.join(HERE, "mac-last.js"), sys.argv[2:], timeout=290)
        if got is None:
            print('{"ok": false, "fehler": "Brain Setup hat nicht geantwortet"}')
            return 1
        print(got[1].strip())
        return 0 if got[0] == 0 else 1
    ap = argparse.ArgumentParser()
    ap.add_argument("--laeufe", type=int, default=3)
    ap.add_argument("--nur", default="")
    ap.add_argument("--aus", default=OUT)
    ap.add_argument("--lesen-id", default="", help="Mac: Mail's number of a message in Brain-Last (mac kennung), "
                    "for »mail lesen« when the search does not get through")
    ap.add_argument("--zeit", type=int, default=400, help="seconds per call before it counts as no answer")
    a = ap.parse_args()
    only = [x for x in a.nur.split(",") if x]
    t0 = time.time()
    version = subprocess.run([faelle.program(), "version"], capture_output=True, text=True, timeout=30).stdout.strip()
    print("brain-mail %s, %s, %d Läufe je Befehl" % (version or "?", runner.PLATFORM, a.laeufe), flush=True)
    read_id = None
    if a.lesen_id:  # brain-mail's Apple id: account (none: On My Mac), mailbox, Mail's number (apple.go appleID)
        import base64
        read_id = "a1." + base64.urlsafe_b64encode(("\x1f%s\x1f%s" % (daten.FOLDER, a.lesen_id)).encode()).decode().rstrip("=")
    rows = measure(a.laeufe, only, a.zeit, read_id)
    os.makedirs(a.aus, exist_ok=True)
    path = os.path.join(a.aus, "messung-%s-%s.json" % (runner.PLATFORM, time.strftime("%Y%m%d-%H%M%S")))
    with open(path, "w", encoding="utf-8") as f:
        json.dump({"plattform": runner.PLATFORM, "brain_mail": version, "beginn": t0,
                   "dauer_s": round(time.time() - t0), "ziele": daten.targets(), "befehle": rows}, f, ensure_ascii=False, indent=1)
    print("Ergebnis: %s (%d s)" % (path, time.time() - t0))
    return 0


if __name__ == "__main__":
    sys.exit(main())
