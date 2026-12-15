#!/usr/bin/env python3
"""Word error rate of the latest Hex meeting's »Them« track (system audio) against lang.wav's text.

    meeting_wer.py <hex CLI> <daten dir>

Prints the meeting's status, id, the WER, the number of words, and a SHA-256 of the transcript, so
two reads of the same result can be told apart from a different one.
"""
import hashlib
import json
import os
import re
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import messen  # noqa: E402

hexcli, daten = sys.argv[1], sys.argv[2]
ref = json.load(open(os.path.join(daten, "ref.json"), encoding="utf-8"))
want = " ".join(ref[k] for k in sorted(ref) if k.startswith("f"))
info = json.loads(subprocess.run([hexcli, "meetings", "list", "--json"], capture_output=True).stdout.decode("utf-8"))
m = (info.get("meetings") or [{}])[0]
md = subprocess.run([hexcli, "meetings", "show", "latest", "--md"], capture_output=True).stdout.decode("utf-8", "replace")
body = md.split("## Transcript", 1)[-1]
them, you = [], []
for block in re.split(r"\n\s*\n", body):
    mt = re.match(r"\s*\*\*(Them|You)\*\*[^\n]*?(?:\n|\]\s*)(.*)", block, re.S)
    if mt:
        (them if mt.group(1) == "Them" else you).append(mt.group(2).strip())
text = " ".join(them)
w, n = messen.wer(want, text)
print(json.dumps({"id": m.get("id"), "status": m.get("status"), "source": m.get("transcript_source"),
                  "dauer_s": round((m.get("duration_ms") or 0) / 1000), "wer_them": round(w, 3), "woerter": n,
                  "them_woerter": len(text.split()), "you_woerter": len(" ".join(you).split()),
                  "sha256": hashlib.sha256(text.encode()).hexdigest()[:16]}, ensure_ascii=False))
print(text[:3000])
