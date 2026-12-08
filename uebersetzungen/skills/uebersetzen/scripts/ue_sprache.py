#!/usr/bin/env python3
"""Speech to text on this computer with faster-whisper (CTranslate2, int8, CPU), for Brain-Agent.

A short-lived program: it loads the model when a job starts and ends when the job is done, so
nothing stays in memory between jobs. Brain-Agent starts it, reads its lines and ends it on
"Abbrechen".

    ue_sprache.py datei <audio file> <model folder> [--sprache de] [--threads N] [--begriffe "A, B"]
    ue_sprache.py live <model folder> [--sprache de] [--threads N] [--begriffe "A, B"]
        --begriffe: words of the field (glossary, bank terms) Whisper is told of, so it writes them right
        --sprache: the language spoken; without it Whisper finds it (while recording: once it is sure,
        it holds for the rest, not guessed anew for every few seconds)
        reads 16 kHz mono 16-bit PCM from stdin while it is recorded; the model loads meanwhile,
        so nothing is lost; text comes in pieces of a few seconds; stdin closed = the end

Every line on stdout is one JSON object:
    {"event": "bereit", "laden_s": 0.3}                       the model is loaded
    {"event": "text", "segments": [{"start", "end", "text"}]} new text, final
    {"event": "vorlaeufig", "segments": [...]}                the text after it, may still change
    {"event": "fortschritt", "fertig_s": 12.0, "gesamt_s": 60.0}
    {"event": "fertig", "segments": [...], "text": "...", "sprache": "de"}
    {"event": "fehler", "error": "..."}
"""
import json
import os
import re
import sys
import threading
import time

RATE = 16000
FIRST_STEP = 2.0   # seconds of speech before the first text while recording
STEP = 8.0         # then every this many seconds
WINDOW = 28.0      # at most this much is transcribed at once (Whisper sees 30 s)
SURE = 0.7         # a language found this surely in this many seconds of sound holds for the rest
SURE_S = 4.0


def say(**data):
    sys.stdout.write(json.dumps(data, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def options(argv):
    opts = {"sprache": None, "threads": max(1, (os.cpu_count() or 2) // 2 - 1), "begriffe": ""}
    rest, i = [], 0
    while i < len(argv):
        if argv[i] in ("--sprache", "--threads", "--begriffe") and i + 1 < len(argv):
            opts[argv[i][2:]] = argv[i + 1]
            i += 2
            continue
        rest.append(argv[i])
        i += 1
    opts["threads"] = max(1, int(opts["threads"]))
    opts["sprache"] = opts["sprache"] or None
    opts["begriffe"] = opts["begriffe"].strip()[:600] or None
    return rest, opts


def hints(opts, before=""):
    """What Whisper is told before the sound: the field's words (as hotwords and as a prompt),
    while recording also the last sentences."""
    words = opts["begriffe"]
    prompt = " ".join(x for x in (words and "Begriffe: " + words + ".", before) if x) or None
    return {"initial_prompt": prompt, "hotwords": words}


def load(folder, threads):
    from faster_whisper import WhisperModel
    t = time.time()
    model = WhisperModel(folder, device="cpu", compute_type="int8", cpu_threads=threads, num_workers=1)
    return model, time.time() - t


def tidy(text, language):
    """Numbers as a bank writes them, so they come out of the translation as they went in: German
    »11,25%« and »11,25 Prozent« as »11,25 %«."""
    text = text.strip()
    if (language or "").split("-")[0] == "de":
        text = re.sub(r"(\d)\s*(?:%|Prozent\b)", r"\1 %", text)
    return text


def segments_of(result, offset=0.0, language=None):
    return [{"start": round(s.start + offset, 2), "end": round(s.end + offset, 2), "text": tidy(s.text, language)}
            for s in result if s.text.strip()]


def settled(language, info, seconds):
    """The language for the next pieces of a recording: the one asked for; else the one Whisper
    found surely enough in a long enough piece. A piece of two seconds alone is too short to tell
    the language (Whisper then guessed it for every piece anew and may switch to English)."""
    if language:
        return language
    if info is not None and seconds >= SURE_S and (getattr(info, "language_probability", 0) or 0) >= SURE:
        return info.language
    return None


def file_job(path, folder, opts):
    model, took = load(folder, opts["threads"])
    say(event="bereit", laden_s=round(took, 2))
    result, info = model.transcribe(path, language=opts["sprache"], beam_size=5, vad_filter=True, **hints(opts))
    done = []
    for seg in segments_of(result, language=opts["sprache"] or info.language):
        done.append(seg)
        say(event="text", segments=[seg])
        say(event="fortschritt", fertig_s=seg["end"], gesamt_s=round(info.duration, 1))
    say(event="fertig", segments=done, text=" ".join(s["text"] for s in done), sprache=info.language)


class Recording:
    """What came in on stdin so far, as float samples; filled by its own thread."""

    def __init__(self, stream):
        import numpy as np
        self.np, self.parts, self.size, self.closed = np, [], 0, False
        self.lock = threading.Lock()
        threading.Thread(target=self.read, args=(stream,), daemon=True).start()

    def read(self, stream):
        rest = b""
        while True:
            chunk = stream.read(RATE // 2 * 2)  # half a second
            if not chunk:
                break
            chunk = rest + chunk
            cut = len(chunk) - len(chunk) % 2
            rest = chunk[cut:]
            samples = self.np.frombuffer(chunk[:cut], dtype="<i2").astype("float32") / 32768.0
            with self.lock:
                self.parts.append(samples)
                self.size += len(samples)
        with self.lock:
            self.closed = True

    def seconds(self):
        with self.lock:
            return self.size / RATE, self.closed

    def slice(self, start):
        with self.lock:
            audio = self.np.concatenate(self.parts) if self.parts else self.np.zeros(0, dtype="float32")
            self.parts = [audio]
        return audio[int(start * RATE):]


def live_job(folder, opts, stream=None):
    rec = Recording(stream or sys.stdin.buffer)   # recording starts before the model is there
    model, took = load(folder, opts["threads"])
    say(event="bereit", laden_s=round(took, 2))
    committed, done, step = 0.0, [], FIRST_STEP
    language = opts["sprache"]
    while True:
        have, closed = rec.seconds()
        pending = have - committed
        if not closed and pending < step:
            time.sleep(0.2)
            continue
        if pending <= 0.3:
            if closed:
                break
            time.sleep(0.2)
            continue
        audio = rec.slice(committed)[: int(WINDOW * RATE)]
        result, info = model.transcribe(audio, language=language, beam_size=5, vad_filter=True,
                                        condition_on_previous_text=False, **hints(opts, " ".join(s["text"] for s in done[-3:])))
        segs = segments_of(result, committed, language or info.language)
        language = settled(language, info, len(audio) / RATE)
        window_end = committed + len(audio) / RATE
        last_window = closed and window_end >= have - 0.05
        if not last_window and len(segs) > 1:
            keep = segs[:-1]                       # the last one may still go on
        elif not last_window and len(audio) / RATE >= WINDOW - 0.5:
            keep = segs                            # a full window: take it as it is
        else:
            keep = segs if last_window else []
        if keep:
            done += keep
            say(event="text", segments=keep)
            committed = keep[-1]["end"] if not last_window else window_end
        elif last_window:
            committed = window_end
        if not last_window and len(segs) > len(keep):
            say(event="vorlaeufig", segments=segs[len(keep):])  # shown at once, may still change
        if not keep and not closed and not last_window:
            step = min(step + STEP, WINDOW)        # nothing safe yet: wait for more
        else:
            step = STEP
        if closed and committed >= have - 0.3:
            break
    say(event="fertig", segments=done, text=" ".join(s["text"] for s in done), sprache=language or "")


def main(argv):
    rest, opts = options(argv)
    try:
        if len(rest) == 3 and rest[0] == "datei":
            file_job(rest[1], rest[2], opts)
        elif len(rest) == 2 and rest[0] == "live":
            live_job(rest[1], opts)
        else:
            say(event="fehler", error="Aufruf: datei <Datei> <Modell> | live <Modell> [--sprache de] [--threads N]")
            return 2
    except ImportError:
        say(event="fehler", error="Die Spracherkennung ist auf diesem Rechner noch nicht eingerichtet.")
        return 1
    except Exception as error:  # the model or the file could not be read
        say(event="fehler", error="Die Aufnahme ließ sich nicht in Text umwandeln (%s)." % type(error).__name__)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
