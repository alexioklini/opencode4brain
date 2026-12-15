#!/usr/bin/env python3
"""Measure speech to text on a test VM: Hex (`hex transcribe`) against today's way of Übersetzungen
(ue_sprache.py, faster-whisper small int8). German test set in daten/ (ref.json: file → text).

    messen.py --daten <dir> --aus <result.json> [--hex <hex CLI> --modelle id1,id2]
              [--ue <ue_sprache.py> --ue-python <python> --ue-modell <model folder>]

Prints one line per file and writes all texts, times and word error rates as JSON.
lang.wav (all f*.wav one after the other, about 3 min) is built here: it measures a long file.
"""
import argparse
import glob
import json
import os
import re
import subprocess
import sys
import time
import wave


def norm(text):
    t = text.lower().replace("%", " prozent ").replace("€", " euro ")
    t = re.sub(r"(\d)[.,](?=\d)", r"\1", t)          # 12.480 / 7,25 → one token
    t = re.sub(r"[^\wäöüß ]+", " ", t)
    return t.split()


def wer(ref, hyp):
    r, h = norm(ref), norm(hyp)
    d = list(range(len(h) + 1))
    for i in range(1, len(r) + 1):
        prev, d[0] = d[0], i
        for j in range(1, len(h) + 1):
            cur = d[j]
            d[j] = min(d[j] + 1, d[j - 1] + 1, prev + (r[i - 1] != h[j - 1]))
            prev = cur
    return d[len(h)] / max(1, len(r)), len(r)


def seconds(path):
    with wave.open(path) as w:
        return w.getnframes() / w.getframerate()


def build_long(daten):
    out = os.path.join(daten, "lang.wav")
    parts = sorted(glob.glob(os.path.join(daten, "f*.wav")))
    with wave.open(out, "wb") as o:
        for i, p in enumerate(parts):
            with wave.open(p) as w:
                if i == 0:
                    o.setparams(w.getparams())
                o.writeframes(w.readframes(w.getnframes()))
    return out


def run(cmd, timeout=1800):
    start = time.time()
    p = subprocess.run(cmd, capture_output=True, timeout=timeout)
    return time.time() - start, p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def hex_text(out):
    out = out.strip()
    try:
        data = json.loads(out)
        for key in ("transcript", "text"):
            v = data.get(key) if isinstance(data, dict) else None
            if isinstance(v, dict):
                v = v.get("text")
            if isinstance(v, str):
                return v
    except ValueError:
        pass
    return out


def ue_text(out):
    for line in out.splitlines()[::-1]:
        try:
            data = json.loads(line)
        except ValueError:
            continue
        if data.get("event") == "fertig":
            return data.get("text", "")
        if data.get("event") == "fehler":
            return "FEHLER " + data.get("error", "")
    return ""


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--daten", required=True)
    a.add_argument("--aus", required=True)
    a.add_argument("--hex")
    a.add_argument("--modelle", default="")
    a.add_argument("--ue")
    a.add_argument("--ue-python")
    a.add_argument("--ue-modell")
    a.add_argument("--nur", default="", help="only these files, comma separated")
    args = a.parse_args()
    ref = json.load(open(os.path.join(args.daten, "ref.json"), encoding="utf-8"))
    build_long(args.daten)
    ref["lang.wav"] = " ".join(ref[k] for k in sorted(ref) if k.startswith("f"))
    files = [f for f in sorted(ref) if not args.nur or f in args.nur.split(",")]
    engines = []
    if args.ue:
        engines.append(("ue-whisper-small", lambda f: [args.ue_python, args.ue, "datei", f, args.ue_modell, "--sprache", "de"], ue_text))
    for m in [m for m in args.modelle.split(",") if m]:
        engines.append(("hex-" + m, lambda f, m=m: [args.hex, "transcribe", f, "--model", m, "--language", "de"], hex_text))
    result = {"dateien": {f: {"s": round(seconds(os.path.join(args.daten, f)), 1), "ref": ref[f]} for f in files}, "engines": {}}
    for name, cmd, parse in engines:
        rows, errs, words, took, audio = {}, 0.0, 0, 0.0, 0.0
        for f in files:
            path = os.path.join(args.daten, f)
            try:
                t, code, out, err = run(cmd(path))
            except subprocess.TimeoutExpired:
                t, code, out, err = 1800, -1, "", "timeout"
            text = parse(out) if code == 0 else ""
            w, n = wer(ref[f], text)
            rows[f] = {"zeit_s": round(t, 2), "code": code, "wer": round(w, 3), "text": text, "stderr": err[-400:] if code else ""}
            print("%-22s %-20s %6.1fs  WER %5.1f%%  code %d" % (name, f, t, 100 * w, code), flush=True)
            if f != "lang.wav":
                errs, words = errs + w * n, words + n
                took, audio = took + t, audio + seconds(path)
        result["engines"][name] = {"wer_kurz": round(errs / max(1, words), 4), "zeit_kurz_s": round(took, 1), "audio_kurz_s": round(audio, 1), "dateien": rows}
        print("== %s: WER %.1f%% über %d Wörter, %.0f s für %.0f s Audio" % (name, 100 * errs / max(1, words), words, took, audio), flush=True)
        json.dump(result, open(args.aus, "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    json.dump(result, open(args.aus, "w", encoding="utf-8"), ensure_ascii=False, indent=1)


if __name__ == "__main__":
    sys.exit(main())
