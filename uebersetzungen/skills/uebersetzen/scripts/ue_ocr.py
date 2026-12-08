"""Text recognition (OCR) on this computer, for pictures and scanned PDF pages.

Engines, the first that works is used (UEBERSETZEN_OCR=vision|windows|router|tesseract forces one):
  vision     macOS: Apple Vision through the program brain-erkennen (comes with the plugin's package)
  windows    Windows 10/11: Windows.Media.Ocr through the Python packages winrt-* (offline; needs the
             OCR language of the text, which comes with the Windows display language)
  router     macOS without Apple's text models (e.g. a virtual machine): the router's local model
             apple-vision-ocr on the M4 (in the company network, so nothing is masked). Address and
             key as opencode has them (provider llmrouter in opencode.json), or from the app
             (UEBERSETZEN_ROUTER_URL, UEBERSETZEN_ROUTER_KEY). It gives paragraphs without places.
  tesseract  Tesseract, when it is installed (fallback; UEBERSETZEN_TESSERACT names the program)

Result: {"engine", "width", "height", "lines": [{"text", "x", "y", "w", "h", "conf"}]} with the
place of every line in pixels from the top left; the router: "paragraphs" instead of "lines".
"""
import base64
import json
import os
import re
import shutil
import subprocess
import sys
import urllib.error
import urllib.request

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


ROUTER_MODEL = "apple-vision-ocr"


def _config_dir():
    xdg = os.environ.get("XDG_CONFIG_HOME", "")
    return os.path.join(xdg, "opencode") if xdg else os.path.join(os.path.expanduser("~"), ".config", "opencode")


def router_access():
    """(address, key) of the LLM router, or ("", ""). The key is never printed or written anywhere."""
    url, key = os.environ.get("UEBERSETZEN_ROUTER_URL", ""), os.environ.get("UEBERSETZEN_ROUTER_KEY", "")
    if url and key:
        return url.rstrip("/"), key
    conf, options = _config_dir(), {}
    for name in ("opencode.json", "opencode.jsonc"):
        try:
            with open(os.path.join(conf, name), encoding="utf-8") as handle:
                text = re.sub(r"^\s*//.*$", "", handle.read(), flags=re.M)
            options = ((json.loads(text).get("provider") or {}).get("llmrouter") or {}).get("options") or {}
            break
        except (OSError, ValueError, AttributeError):
            continue

    def value(given, file):
        given = (given or "{file:%s}" % file).strip()
        m = re.fullmatch(r"\{file:(.+)\}", given)
        if m:
            name = os.path.expanduser(m.group(1))
            try:
                with open(name if os.path.isabs(name) else os.path.join(conf, name), encoding="utf-8") as handle:
                    return handle.read().strip()
            except OSError:
                return ""
        m = re.fullmatch(r"\{env:(.+)\}", given)
        return os.environ.get(m.group(1), "") if m else given

    url, key = value(options.get("baseURL"), "llmrouter.url"), value(options.get("apiKey"), "llmrouter.key")
    return (url.rstrip("/"), key) if url and key else ("", "")


def markdown_paragraphs(md):
    """The router's Markdown as plain paragraphs; a table row is one paragraph, its cells with » | «."""
    out = []
    for block in re.split(r"\n\s*\n", md or ""):
        rows, text = [], []
        for line in block.splitlines():
            line = line.strip()
            if not line or re.fullmatch(r"[-*_ ]{3,}", line) or re.fullmatch(r"\|?[\s:|-]+\|?", line) and "-" in line:
                continue
            if line.startswith("|"):
                cells = [c.strip() for c in line.strip("|").split("|") if c.strip()]
                # a form's row »Label: | value« stays one line: »Label: value«
                rows.append(" ".join(cells) if len(cells) == 2 and cells[0].endswith(":") else " | ".join(cells))
                continue
            line = re.sub(r"^#{1,6}\s+|^[-*+•]\s+", "", line)
            text.append(re.sub(r"\*\*|__", "", line))
        if text:
            out.append(" ".join(text))
        out += [r for r in rows if r]
    return form_rows([t for t in out if t.strip()])


def form_rows(texts):
    """A label (»Geburtsdatum:«) and its value come as one line; the same line twice (the model
    gives a form as text and as a table) only once."""
    out, seen = [], set()
    for t in texts:
        if out and len(out[-1]) <= 60 and out[-1].endswith(":") and not t.endswith(":") and len(t) <= 100:
            out[-1] = out[-1] + " " + t
            continue
        out.append(t)
    result = []
    for t in out:
        key = re.sub(r"\W+", "", t).lower()
        if key and key not in seen:
            seen.add(key)
            result.append(t)
    return result


def _router(path):
    if sys.platform != "darwin":
        raise OcrError("router")
    url, key = router_access()
    if not url:
        raise OcrError("router")
    kind = {".jpg": "jpeg", ".jpeg": "jpeg", ".tif": "tiff", ".tiff": "tiff", ".bmp": "bmp", ".heic": "heic"}.get(
        os.path.splitext(path)[1].lower(), "png")
    with open(path, "rb") as handle:
        data = "data:image/%s;base64,%s" % (kind, base64.b64encode(handle.read()).decode("ascii"))
    body = json.dumps({"model": ROUTER_MODEL, "stream": False,
                       "messages": [{"role": "user", "content": [{"type": "image_url", "image_url": {"url": data}}]}]}).encode()
    request = urllib.request.Request(url + "/chat/completions", data=body, method="POST",
                                     headers=dict({"Authorization": "Bearer " + key, "Content-Type": "application/json"},
                                                  **({"X-Request-Id": os.environ["UEBERSETZEN_REQUEST_ID"]} if os.environ.get("UEBERSETZEN_REQUEST_ID") else {})))
    try:
        with urllib.request.urlopen(request, timeout=300) as res:
            answer = json.loads(res.read().decode("utf-8"))
    except urllib.error.HTTPError as error:
        error.close()
        if error.code in (401, 403, 404):
            raise OcrError("Die Texterkennung im Firmennetz ist für dich nicht freigegeben.")
        raise OcrError("Die Texterkennung im Firmennetz hat nicht geklappt (%d)." % error.code)
    except (urllib.error.URLError, OSError, ValueError):
        raise OcrError("Die Texterkennung im Firmennetz ist gerade nicht erreichbar.")
    try:
        md = answer["choices"][0]["message"]["content"] or ""
    except (KeyError, IndexError, TypeError):
        raise OcrError("Die Texterkennung im Firmennetz hat nicht geantwortet.")
    return {"engine": "router", "width": 0, "height": 0, "lines": [], "paragraphs": markdown_paragraphs(md)}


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
    """The first engine that finds text. Vision failing or finding nothing on a Mac goes on to the
    router (a Mac without Apple's text models finds nothing), then Tesseract."""
    forced = os.environ.get("UEBERSETZEN_OCR", "")
    order = [forced] if forced else ["vision", "windows", "router", "tesseract"]
    engines = {"vision": _vision, "router": _router, "windows": lambda p: _windows(p, languages),
               "tesseract": lambda p: _tesseract(p, languages)}
    last = empty = None
    for name in order:
        try:
            found = engines[name](path)
        except KeyError:
            continue
        except OcrError as error:
            if str(error) not in engines:
                last = error
            continue
        except (OSError, subprocess.SubprocessError) as error:
            last = last or OcrError(str(error))
            continue
        if found.get("lines") or found.get("paragraphs"):
            return found
        empty = empty or found
    if empty:
        return empty
    raise last or OcrError("Auf diesem Rechner ist keine Texterkennung eingerichtet.")


def soft_hyphens(text):
    """A soft hyphen (U+00AD) at a line's end is a hyphen (the lines are joined as »Kredit-« »rahmen«);
    inside a word it is dropped: it is invisible and the model wrote it as »­« into the translation."""
    return re.sub("\u00ad\\s*$", "-", text).replace("\u00ad", "")


def same_row(lines):
    """A form's label and its value on one row (»Geburtsdatum:« … »14.02.1968«) become one line,
    so they are translated and set together."""
    lines = sorted((dict(l, text=soft_hyphens(l["text"])) for l in lines if l["text"].strip()), key=lambda l: (l["y"], l["x"]))
    out = []
    for l in lines:
        h = max(l["h"], 1)
        for o in reversed(out[-4:]):
            middle, other = l["y"] + l["h"] / 2, o["y"] + o["h"] / 2
            gap = l["x"] - (o["x"] + o["w"])
            if abs(middle - other) < h * 0.4 and abs(l["h"] - o["h"]) < h * 0.4 and 0 <= gap and (o["text"].rstrip().endswith(":") or gap < h * 2):
                o["text"] = o["text"].rstrip() + " " + l["text"].strip()
                top, bottom = min(o["y"], l["y"]), max(o["y"] + o["h"], l["y"] + l["h"])
                o["w"], o["y"], o["h"] = l["x"] + l["w"] - o["x"], top, bottom - top
                break
        else:
            out.append(l)
    return out


def paragraphs(lines):
    """Lines of one paragraph (same height, left edge close, small gap) come together; order: top to bottom."""
    lines = sorted(same_row(lines), key=lambda l: (l["y"], l["x"]))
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
