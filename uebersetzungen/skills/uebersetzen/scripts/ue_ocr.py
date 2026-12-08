"""Text recognition (OCR) on this computer, for pictures and scanned PDF pages.

Engines, the first that works is used (UEBERSETZEN_OCR=vision|windows|tesseract forces one):
  vision     macOS: Apple Vision through the program brain-erkennen (comes with the plugin's package)
  windows    Windows 10/11: Windows.Media.Ocr through the Python packages winrt-* (offline; needs the
             OCR language of the text, which comes with the Windows display language)
  tesseract  Tesseract, when it is installed (fallback; UEBERSETZEN_TESSERACT names the program)

Result: {"engine", "width", "height", "lines": [{"text", "x", "y", "w", "h", "conf"}]} with the
place of every line in pixels from the top left.
"""
import json
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


class OcrError(Exception):
    pass


def helper():
    """brain-erkennen: next to the plugin's environment, or named in UEBERSETZEN_HELPER."""
    named = os.environ.get("UEBERSETZEN_HELPER", "")
    if named and os.path.isfile(named):
        return named
    for base in [os.environ.get("UEBERSETZEN_ENV", ""), os.path.join(os.path.dirname(sys.executable), "..", "..")]:
        if base:
            path = os.path.join(base, "bin", "brain-erkennen")
            if os.path.isfile(path):
                return os.path.abspath(path)
    found = shutil.which("brain-erkennen")
    return found or ""


def _vision(path):
    prog = helper()
    if sys.platform != "darwin" or not prog:
        raise OcrError("vision")
    p = subprocess.run([prog, "bild", path], capture_output=True, text=True, timeout=300)
    try:
        data = json.loads(p.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError):
        raise OcrError("Die Texterkennung des Mac hat nicht geantwortet.")
    if not data.get("ok"):
        raise OcrError(data.get("error") or "Die Texterkennung hat nicht geklappt.")
    W, H = data.get("width") or 1, data.get("height") or 1
    lines = [{"text": l["text"], "conf": l.get("conf", 1), "x": l["x"] * W, "y": l["y"] * H, "w": l["w"] * W, "h": l["h"] * H}
             for l in data.get("lines", [])]
    return {"engine": "vision", "width": W, "height": H, "lines": lines}


def _windows(path, languages):
    if os.name != "nt":
        raise OcrError("windows")
    try:
        import asyncio
        from winrt.windows.globalization import Language
        from winrt.windows.graphics.imaging import BitmapDecoder
        from winrt.windows.media.ocr import OcrEngine
        from winrt.windows.storage import FileAccessMode, StorageFile
    except ImportError:
        raise OcrError("windows")

    async def run():
        file = await StorageFile.get_file_from_path_async(os.path.abspath(path))
        stream = await file.open_async(FileAccessMode.READ)
        decoder = await BitmapDecoder.create_async(stream)
        bitmap = await decoder.get_software_bitmap_async()
        engine = None
        for code in languages:
            lang = Language(code)
            if OcrEngine.is_language_supported(lang):
                engine = OcrEngine.try_create_from_language(lang)
                break
        engine = engine or OcrEngine.try_create_from_user_profile_languages()
        if engine is None:
            raise OcrError("Für diese Sprache fehlt unter Windows die Texterkennung (Einstellungen → Sprache).")
        if max(bitmap.pixel_width, bitmap.pixel_height) > OcrEngine.max_image_dimension:
            raise OcrError("Das Bild ist für die Texterkennung zu groß.")
        result = await engine.recognize_async(bitmap)
        lines = []
        for line in result.lines:
            rects = [w.bounding_rect for w in line.words]
            if not rects:
                continue
            x0 = min(r.x for r in rects); y0 = min(r.y for r in rects)
            x1 = max(r.x + r.width for r in rects); y1 = max(r.y + r.height for r in rects)
            lines.append({"text": line.text, "conf": 1, "x": x0, "y": y0, "w": x1 - x0, "h": y1 - y0})
        return {"engine": "windows", "width": bitmap.pixel_width, "height": bitmap.pixel_height, "lines": lines}

    return asyncio.run(run())


TESS_LANG = {"de": "deu", "en": "eng", "fr": "fra", "es": "spa", "it": "ita", "pt": "por", "nl": "nld", "pl": "pol", "uk": "ukr",
             "ru": "rus", "tr": "tur", "ar": "ara", "zh": "chi_sim", "ja": "jpn"}


def _tesseract(path, languages):
    prog = os.environ.get("UEBERSETZEN_TESSERACT") or shutil.which("tesseract")
    if not prog:
        raise OcrError("tesseract")
    langs = "+".join(dict.fromkeys(TESS_LANG.get(l.split("-")[0], "eng") for l in languages)) or "deu+eng"
    p = subprocess.run([prog, path, "-", "-l", langs, "--psm", "3", "tsv"], capture_output=True, text=True, timeout=600)
    if p.returncode:
        raise OcrError("Tesseract: " + p.stderr.strip()[-200:])
    rows = [r.split("\t") for r in p.stdout.splitlines()[1:]]
    lines, W, H = {}, 0, 0
    for r in rows:
        if len(r) < 12:
            continue
        level, x, y, w, h, conf, text = int(r[0]), int(r[6]), int(r[7]), int(r[8]), int(r[9]), float(r[10]), r[11]
        if level == 1:
            W, H = w, h
        if level != 5 or not text.strip():
            continue
        key = (r[2], r[3], r[4])
        l = lines.setdefault(key, {"words": [], "x0": x, "y0": y, "x1": x + w, "y1": y + h, "conf": []})
        l["words"].append(text); l["conf"].append(conf)
        l["x0"], l["y0"] = min(l["x0"], x), min(l["y0"], y)
        l["x1"], l["y1"] = max(l["x1"], x + w), max(l["y1"], y + h)
    out = [{"text": " ".join(l["words"]), "conf": sum(l["conf"]) / len(l["conf"]) / 100, "x": l["x0"], "y": l["y0"],
            "w": l["x1"] - l["x0"], "h": l["y1"] - l["y0"]} for l in lines.values()]
    return {"engine": "tesseract", "width": W, "height": H, "lines": out}


def recognize(path, languages=("de-DE", "en-US")):
    forced = os.environ.get("UEBERSETZEN_OCR", "")
    order = [forced] if forced else ["vision", "windows", "tesseract"]
    last = None
    for name in order:
        try:
            if name == "vision":
                return _vision(path)
            if name == "windows":
                return _windows(path, languages)
            if name == "tesseract":
                return _tesseract(path, languages)
        except OcrError as error:
            if str(error) not in ("vision", "windows", "tesseract"):
                last = error
        except (OSError, subprocess.SubprocessError) as error:
            last = OcrError(str(error))
    raise last or OcrError("Auf diesem Rechner ist keine Texterkennung eingerichtet.")


def paragraphs(lines):
    """Lines of one paragraph (same height, left edge close, small gap) come together; order: top to bottom."""
    lines = sorted((l for l in lines if l["text"].strip()), key=lambda l: (round(l["y"] / max(l["h"], 1) / 0.6), l["x"]))
    lines = sorted(lines, key=lambda l: (l["y"], l["x"]))
    blocks = []
    for l in lines:
        h = max(l["h"], 1)
        for b in reversed(blocks[-3:]):
            gap = l["y"] - b["y1"]
            if -h * 0.3 < gap < h * 0.55 and abs(l["h"] - b["h"]) < h * 0.35 and abs(l["x"] - b["x0"]) < h * 1.5:
                text = b["text"]
                b["text"] = text[:-1] + l["text"] if text.endswith("-") and l["text"][:1].islower() else text + " " + l["text"]
                b["x0"], b["x1"] = min(b["x0"], l["x"]), max(b["x1"], l["x"] + l["w"])
                b["y1"] = l["y"] + l["h"]
                b["lines"].append([l["x"], l["y"], l["x"] + l["w"], l["y"] + l["h"]])
                break
        else:
            blocks.append({"text": l["text"], "x0": l["x"], "y0": l["y"], "x1": l["x"] + l["w"], "y1": l["y"] + l["h"], "h": l["h"],
                           "lines": [[l["x"], l["y"], l["x"] + l["w"], l["y"] + l["h"]]]})
    return blocks


if __name__ == "__main__":  # measuring: ue_ocr.py <picture> → the text and the engine
    t = __import__("time").time()
    data = recognize(sys.argv[1])
    print(json.dumps({"engine": data["engine"], "seconds": round(__import__("time").time() - t, 2),
                      "text": "\n".join(l["text"] for l in sorted(data["lines"], key=lambda l: (l["y"], l["x"])))}, ensure_ascii=False))
