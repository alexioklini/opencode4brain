"""Text recognition (OCR) on this computer, for pictures and scanned PDF pages.

Engines, the first that works is used (UEBERSETZEN_OCR=vision|windows|router|tesseract forces one):
  vision     macOS: Apple Vision through the program brain-erkennen (comes with the plugin's package)
  windows    Windows 10/11: Windows.Media.Ocr through the Python packages winrt-* (offline), only
             when the OCR language of the text (the first one asked for, e.g. de-DE) is installed –
             it comes with the Windows display language; another language misreads (»Ort« → »On«)
  router     a Mac without Apple's text models (e.g. a virtual machine), and Windows without winrt,
             without the OCR language or when its OCR fails: the router's local model
             apple-vision-ocr on the M4 (in the company network, so nothing is masked). Address and
             key as opencode has them (provider llmrouter in ~/.config/opencode/opencode.json, on
             Windows too), or from the app (UEBERSETZEN_ROUTER_URL, UEBERSETZEN_ROUTER_KEY). It
             gives paragraphs without places.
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
            with open(os.path.join(conf, name), encoding="utf-8-sig") as handle:  # Windows editors write a BOM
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
                with open(name if os.path.isabs(name) else os.path.join(conf, name), encoding="utf-8-sig") as handle:
                    return handle.read().strip()
            except OSError:
                return ""
        m = re.fullmatch(r"\{env:(.+)\}", given)
        return os.environ.get(m.group(1), "") if m else given

    url, key = value(options.get("baseURL"), "llmrouter.url"), value(options.get("apiKey"), "llmrouter.key")
    return (url.rstrip("/"), key) if url and key else ("", "")


def person_token():
    """The person's token as opencode sends it (provider llmrouter, header x-user-token): the router
    counts the costs per person with it (»Meine Kosten«). "" = none. Never printed or written."""
    token = os.environ.get("UEBERSETZEN_USER_TOKEN", "")
    if token:
        return token
    conf = _config_dir()
    given = ""
    for name in ("opencode.json", "opencode.jsonc"):
        try:
            with open(os.path.join(conf, name), encoding="utf-8-sig") as handle:
                text = re.sub(r"^\s*//.*$", "", handle.read(), flags=re.M)
            headers = ((((json.loads(text).get("provider") or {}).get("llmrouter") or {}).get("options") or {}).get("headers") or {})
            given = str(headers.get("x-user-token") or "")
            break
        except (OSError, ValueError, AttributeError):
            continue
    m = re.fullmatch(r"\{file:(.+)\}", given.strip() or "{file:nutzer.key}")
    if not m:
        return given.strip()
    name = os.path.expanduser(m.group(1))
    try:
        with open(name if os.path.isabs(name) else os.path.join(conf, name), encoding="utf-8-sig") as handle:
            return handle.read().strip()
    except OSError:
        return ""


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
                                                  **({"x-user-token": person_token()} if person_token() else {}),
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


def on_windows():
    return os.name == "nt"


def windows_engine(OcrEngine, Language, languages):
    """The Windows OCR engine for the text's language (the first asked for), else OcrError: then the
    router reads it. Not the profile's languages: an English engine misread the German form."""
    code = (list(languages) or ["de-DE"])[0]
    lang = Language(code)
    if not OcrEngine.is_language_supported(lang):
        raise OcrError("Für diese Sprache (%s) fehlt unter Windows die Texterkennung (Einstellungen → Sprache)." % code)
    engine = OcrEngine.try_create_from_language(lang)
    if engine is None:
        raise OcrError("Für diese Sprache (%s) fehlt unter Windows die Texterkennung (Einstellungen → Sprache)." % code)
    return engine


def _windows(path, languages):
    if not on_windows():
        raise OcrError("windows")
    try:
        import asyncio
        from winrt.windows.globalization import Language
        from winrt.windows.graphics.imaging import BitmapDecoder
        from winrt.windows.media.ocr import OcrEngine
        from winrt.windows.storage import FileAccessMode, StorageFile
    except ImportError:
        raise OcrError("windows")

    engine = windows_engine(OcrEngine, Language, languages)  # before the picture is read

    async def run():
        file = await StorageFile.get_file_from_path_async(os.path.abspath(path))
        stream = await file.open_async(FileAccessMode.READ)
        decoder = await BitmapDecoder.create_async(stream)
        bitmap = await decoder.get_software_bitmap_async()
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
            lines.append({"text": line.text, "conf": 1, "x": x0, "y": y0, "w": x1 - x0, "h": y1 - y0, "tight": True})
        return {"engine": "windows", "width": bitmap.pixel_width, "height": bitmap.pixel_height, "lines": lines}

    try:
        return asyncio.run(run())
    except OcrError:
        raise
    except Exception:  # winrt fails with OSError or RuntimeError: the next engine reads it
        raise OcrError("Die Texterkennung von Windows hat nicht geklappt.")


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
            "w": l["x1"] - l["x0"], "h": l["y1"] - l["y0"], "tight": True} for l in lines.values()]
    return {"engine": "tesseract", "width": W, "height": H, "lines": out}


def recognize(path, languages=("de-DE", "en-US")):
    """The first engine that finds text. Vision failing or finding nothing on a Mac goes on to the
    router (a Mac without Apple's text models finds nothing), then Tesseract; on Windows: Windows
    OCR (with the text's language), then the router, then Tesseract."""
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
    return re.sub("­\\s*$", "-", text).replace("­", "")


# Windows.Media.Ocr and Tesseract give boxes around the letters only (their lines say "tight"),
# Apple Vision boxes with room above and below: the gap between two lines of one paragraph looks
# larger with tight boxes.


def _mid(l):
    return l["y"] + l["h"] / 2


def rows(lines):
    """The lines in rows, top to bottom, each row left to right. A line is in a row when its middle
    is close to the row's middle – not when its top is: a value box is often taller than its label
    (»Beispielweg 12« with the form's line under it) and a scan is a little skewed, so sorting by
    the top put the value before its label and the two were never joined (beta 71)."""
    out = []
    for l in sorted(lines, key=lambda l: (_mid(l), l["x"])):
        for r in reversed(out[-3:]):
            small, big = sorted((max(l["h"], 1), r["h"]))
            near = abs(_mid(l) - r["mid"]) < min(big * 0.5, small * 0.9)
            apart = all(l["x"] >= o["x"] + o["w"] - max(l["h"], 1) * 0.3 or o["x"] >= l["x"] + l["w"] - max(l["h"], 1) * 0.3
                        for o in r["lines"])
            if near and apart:
                r["lines"].append(l)
                break
        else:
            out.append({"mid": _mid(l), "h": max(l["h"], 1), "lines": [l]})
    return [sorted(r["lines"], key=lambda l: l["x"]) for r in out]


def same_row(lines):
    """A form's label and its value on one row (»Geburtsdatum:« … »14.02.1968«) become one line,
    so they are translated and set together; words of one line the engine gave in pieces too.
    Order: rows top to bottom, in a row left to right."""
    lines = [dict(l, text=soft_hyphens(l["text"]).strip()) for l in lines if l["text"].strip()]
    out = []
    for row in rows(lines):
        current = None
        for l in row:
            if current is not None:
                h = max(current["h"], l["h"], 1)
                ratio = h / max(min(current["h"], l["h"]), 1)
                gap = l["x"] - (current["x"] + current["w"])
                label = current["text"].endswith(":")
                if gap > -h * 0.3 and (label and ratio < 2.5 or gap < h * 2 and ratio < 1.6):
                    current["text"] = current["text"] + " " + l["text"]
                    top, bottom = min(current["y"], l["y"]), max(current["y"] + current["h"], l["y"] + l["h"])
                    current["w"] = max(current["x"] + current["w"], l["x"] + l["w"]) - current["x"]
                    current["y"], current["h"] = top, bottom - top
                    continue
                out.append(current)
            current = dict(l)
        if current is not None:
            out.append(current)
    return out


def _balance(text):
    return text.count("(") - text.count(")") + text.count("[") - text.count("]")


def _goes_on(before, after):
    """The text after continues the sentence before: no full stop, colon or the like at its end,
    and the next line starts small, with a bracket or after a comma or hyphen."""
    if re.search(r"[.!?:;]\W*$", before):
        return False
    return bool(re.match(r"[a-zäöüß(\[„\"']", after)) or before.endswith((",", "-", "–")) or _balance(before) > 0


def paragraphs(lines):
    """Lines of one paragraph (same height, left edge close, small gap) come together; order: top to
    bottom. A sentence over two lines stays one piece (»… auf eigene Rechnung handle« »(wirtschaftlich
    Berechtigter bin ich selbst).«): translated apart, the model guessed at each half and the bracket
    was lost or doubled (beta 71); with the tight boxes of Windows the gap between them looked large."""
    blocks = []
    for l in same_row(lines):
        h = max(l["h"], 1)
        tight = l.get("tight", False)
        for b in reversed(blocks[-3:]):
            gap = l["y"] - b["y1"]
            limit = h * (1.0 if tight else 0.55)
            if _goes_on(b["text"], l["text"]):
                limit += h * 0.4
            if -h * 0.3 < gap < limit and abs(l["h"] - b["h"]) < h * (0.5 if tight else 0.35) and abs(l["x"] - b["x0"]) < h * 1.5:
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


if __name__ == "__main__":  # measuring: ue_ocr.py <picture> [--zeilen] → the text, the engine (and the raw lines)
    t = __import__("time").time()
    data = recognize(sys.argv[1])
    result = {"engine": data["engine"], "seconds": round(__import__("time").time() - t, 2),
              "text": "\n".join(b["text"] for b in paragraphs(data["lines"])) if data["lines"] else "\n".join(data.get("paragraphs", []))}
    if "--zeilen" in sys.argv[2:]:
        result["lines"] = [dict(l, x=round(l["x"]), y=round(l["y"]), w=round(l["w"]), h=round(l["h"])) for l in data["lines"]]
    print(json.dumps(result, ensure_ascii=False))
