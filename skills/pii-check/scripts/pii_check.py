#!/usr/bin/env python3
"""Evidence for a critical PII review of one opencode chat.

    python3 pii_check.py [--session ID] [--out FILE] [--json]

Collects the chat (opencode session export) and what the LLM router and the PII
service recorded for it, runs the checks that need the real values, writes a
local report and prints a digest for the model that judges the rest.

Why a script and not only a prompt: the reviewing model sees the chat through
the same PII filter. A cover value that was never turned back and a value that
was covered correctly look the same to it, and whatever it writes is turned
back before the user reads it. Only this script sees both sides, so everything
that compares clear values with cover values happens here, and the report file
is written here and never passes a model.

Standard library only. Router address and key come from the opencode config.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import os
import re
import shutil
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from collections import Counter
from pathlib import Path

LOOP_REPEATS = 3          # the same tool call this often counts as a loop
LONG_TURN_STEPS = 25      # assistant steps answering one user message
TEXT_LIMIT, TOOL_IN_LIMIT, TOOL_OUT_LIMIT = 1600, 500, 900

PATTERNS = {
    "email": re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}"),
    "iban": re.compile(r"\b[A-Z]{2}\d{2}(?:[ ]?[A-Z0-9]{4}){3,7}(?:[ ]?[A-Z0-9]{1,3})?\b"),
    "phone": re.compile(r"(?<![\w.])(?:\+|00)\d{1,3}[\s/().-]{0,3}\d{2,5}(?:[\s/().-]{0,3}\d{2,}){1,4}(?![\w])"),
}


def fail(message: str, code: int = 2) -> int:
    print(f"pii_check: {message}", file=sys.stderr)
    return code


def squeeze(text: str) -> str:
    return re.sub(r"\s+", "", str(text)).lower()


def clip(text, limit: int) -> str:
    text = str(text or "")
    return text if len(text) <= limit else text[:limit] + f" … [{len(text) - limit} Zeichen gekürzt]"


# ----------------------------------------------------------------- opencode

def config_dir() -> Path:
    base = os.environ.get("XDG_CONFIG_HOME")
    return Path(base) / "opencode" if base else Path.home() / ".config" / "opencode"


def _strip_comments(text: str) -> str:
    out, i, in_string = [], 0, False
    while i < len(text):
        char = text[i]
        if in_string:
            out.append(char)
            if char == "\\" and i + 1 < len(text):
                out.append(text[i + 1])
                i += 1
            elif char == '"':
                in_string = False
        elif char == '"':
            in_string = True
            out.append(char)
        elif text.startswith("//", i):
            while i < len(text) and text[i] != "\n":
                i += 1
            continue
        elif text.startswith("/*", i):
            end = text.find("*/", i + 2)
            i = len(text) if end < 0 else end + 2
            continue
        else:
            out.append(char)
        i += 1
    return "".join(out)


def _placeholder(value, base: Path) -> str:
    text = str(value or "").strip()
    if text.startswith("{file:") and text.endswith("}"):
        target = Path(os.path.expandvars(text[6:-1].strip())).expanduser()
        if not target.is_absolute():
            target = base / target
        try:
            return target.read_text(encoding="utf-8").strip()
        except OSError:
            return ""
    if text.startswith("{env:") and text.endswith("}"):
        return os.environ.get(text[5:-1].strip(), "").strip()
    return text


def router_access(config: Path | None = None) -> dict:
    """Base URL, key and the opencode model names of the router provider."""
    config = config or config_dir()
    data: dict = {}
    for name in ("opencode.json", "opencode.jsonc"):
        try:
            data = json.loads(_strip_comments((config / name).read_text(encoding="utf-8")))
            break
        except (OSError, ValueError):
            continue
    providers = data.get("provider") if isinstance(data, dict) else None
    chosen_id, chosen = "", {}
    for provider_id, provider in (providers or {}).items():
        options = provider.get("options") or {} if isinstance(provider, dict) else {}
        headers = options.get("headers") or {}
        if "x-llmrouter-pii-review" in headers or provider_id == "llmrouter":
            chosen_id, chosen = provider_id, provider
            break
    options = chosen.get("options") or {}
    base = _placeholder(options.get("baseURL") or "{file:llmrouter.url}", config)
    key = _placeholder(options.get("apiKey") or "{file:llmrouter.key}", config)
    models = {name: (entry or {}).get("id") or name for name, entry in (chosen.get("models") or {}).items()}
    return {"provider": chosen_id, "base_url": base.rstrip("/"), "api_key": key, "models": models,
            "review_header": (options.get("headers") or {}).get("x-llmrouter-pii-review", "")}


def export_session(session_id: str) -> dict:
    binary = shutil.which("opencode")
    if not binary:
        raise RuntimeError("opencode is not on PATH; cannot export the chat")
    proc = subprocess.run([binary, "session", "export", session_id], capture_output=True, text=True,
                          encoding="utf-8", errors="replace")
    if proc.returncode != 0:
        raise RuntimeError(f"opencode session export failed: {(proc.stderr or proc.stdout).strip()[-300:]}")
    start = proc.stdout.find("{")
    try:
        return json.loads(proc.stdout[start:])
    except ValueError as error:
        raise RuntimeError(f"opencode session export returned no JSON: {error}") from error


# ------------------------------------------------------------------- router

class Router:
    def __init__(self, access: dict, timeout: float = 20.0) -> None:
        self.base, self.key, self.timeout = access.get("base_url", ""), access.get("api_key", ""), timeout
        self.errors: list[str] = []

    def get(self, path: str):
        if not self.base:
            return None
        request = urllib.request.Request(self.base + path, headers={"Authorization": "Bearer " + self.key})
        try:
            with urllib.request.urlopen(request, timeout=self.timeout) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            body = error.read().decode("utf-8", "replace")[:200]
            if error.code != 404 and "nicht gefunden" not in body:
                self.errors.append(f"GET {path.split('?')[0]}: {error.code} {body}")
            return {"_status": error.code, "_body": body}
        except (urllib.error.URLError, TimeoutError, OSError, ValueError) as error:
            self.errors.append(f"GET {path}: {error}")
            return None

    def rows(self, session: str, kind: str, limit: int = 2000) -> list[dict]:
        rows: list[dict] = []
        offset = 0
        while len(rows) < limit:
            page = self.get(f"/privacy/sessions/{urllib.parse.quote(session, safe='')}/details?"
                            + urllib.parse.urlencode({"type": kind, "offset": offset, "limit": 100}))
            if not isinstance(page, dict) or "rows" not in page:
                break
            rows.extend(page["rows"])
            if not page.get("has_more"):
                break
            offset = page.get("next_offset") or offset + 100
        return rows


def collect_router(access: dict, session_id: str) -> dict:
    router = Router(access)
    out: dict = {"reachable": False, "policy": None, "router_session": "", "summary": None,
                 "replacements": [], "findings": [], "candidates": [], "traces": [], "models": {}, "errors": []}
    policy = router.get("/privacy/policy")
    if isinstance(policy, dict) and "pii_required" in policy:
        out["reachable"], out["policy"] = True, policy
    listing = router.get("/models")
    if isinstance(listing, dict):
        out["models"] = {m.get("id"): m for m in listing.get("data") or [] if isinstance(m, dict)}
    mapped = router.get("/privacy/client-sessions/" + urllib.parse.quote(session_id, safe=""))
    if isinstance(mapped, dict) and mapped.get("session_id"):
        sid = out["router_session"] = mapped["session_id"]
        summary = router.get("/privacy/sessions/" + urllib.parse.quote(sid, safe=""))
        if isinstance(summary, dict) and "_status" not in summary:
            out["summary"] = summary
            out["replacements"] = router.rows(sid, "ersetzungen")
            out["findings"] = router.rows(sid, "funde")
            out["candidates"] = router.rows(sid, "kandidaten")
        traces = router.get("/privacy/traces?" + urllib.parse.urlencode({"session_id": sid, "limit": 200}))
        if isinstance(traces, dict):
            out["traces"] = traces.get("traces") or []
    out["errors"] = router.errors
    return out


# -------------------------------------------------------------- transcript

def _text_of(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(str(part.get("text", "")) for part in content if isinstance(part, dict) and part.get("text"))
    return ""


def flatten(export: dict, own_marker: str = "pii_check.py") -> list[dict]:
    """The chat as a list of items: user text, assistant text, reasoning, tool calls."""
    items: list[dict] = []
    turn = 0
    for index, message in enumerate(export.get("messages") or [], 1):
        kind = message.get("type")
        if kind == "user":
            turn += 1
            items.append({"n": len(items) + 1, "msg": index, "turn": turn, "role": "user", "kind": "text",
                          "text": str(message.get("text") or ""),
                          "files": [str(f.get("filename") or f.get("name") or f) if isinstance(f, dict) else str(f)
                                    for f in message.get("files") or []]})
        elif kind == "assistant":
            model = (message.get("model") or {}).get("id", "")
            provider = (message.get("model") or {}).get("providerID", "")
            for part in message.get("content") or []:
                if not isinstance(part, dict):
                    continue
                base = {"n": len(items) + 1, "msg": index, "turn": turn, "role": "assistant", "model": model,
                        "provider": provider, "finish": message.get("finish")}
                if part.get("type") == "text":
                    items.append({**base, "kind": "text", "text": str(part.get("text") or "")})
                elif part.get("type") in ("reasoning", "thinking"):
                    items.append({**base, "kind": "reasoning", "text": str(part.get("text") or "")})
                elif part.get("type") == "tool":
                    state = part.get("state") or {}
                    call_input = state.get("input")
                    as_text = json.dumps(call_input, ensure_ascii=False, sort_keys=True) if call_input is not None else ""
                    output = _text_of(state.get("content")) or str(state.get("output") or "")
                    error = str(state.get("error") or "")
                    items.append({**base, "kind": "tool", "tool": str(part.get("name") or ""),
                                  "status": str(state.get("status") or ""), "input": as_text,
                                  "output": output, "error": error,
                                  "own": own_marker in as_text})
        elif kind == "idle" and message.get("outcome") not in (None, "succeeded"):
            items.append({"n": len(items) + 1, "msg": index, "turn": turn, "role": "system", "kind": "outcome",
                          "text": str(message.get("outcome"))})
    # A re-run must not review the review: drop this script's own calls and what follows them.
    for position, item in enumerate(items):
        if item.get("own"):
            cut = position
            while cut > 0 and items[cut - 1]["turn"] == item["turn"]:
                cut -= 1
            return items[:cut]
    return items


def where(item: dict) -> str:
    if item["kind"] == "tool":
        return f"#{item['n']} Werkzeug {item['tool']}"
    label = {"user": "Nutzer", "assistant": "Antwort", "system": "System"}.get(item["role"], item["role"])
    return f"#{item['n']} {label}" + (" (Gedankengang)" if item["kind"] == "reasoning" else "")


# -------------------------------------------------------------------- checks

def finding(severity: str, code: str, title: str, detail: str, places=None) -> dict:
    return {"severity": severity, "code": code, "title": title, "detail": detail,
            "places": list(places or [])[:12]}


def check_protection(items: list[dict], router: dict, access: dict) -> list[dict]:
    out = []
    used = sorted({(i.get("provider"), i.get("model")) for i in items if i["role"] == "assistant" and i.get("model")})
    cloud, unknown = [], []
    for provider, model in used:
        if provider != access.get("provider"):
            unknown.append(f"{provider}/{model}")
            continue
        entry = router["models"].get(access["models"].get(model, model))
        if entry is None:
            unknown.append(f"{provider}/{model}")
        elif not entry.get("is_local"):
            cloud.append(model)
    if unknown:
        out.append(finding("hoch", "MODELL_AUSSERHALB", "Modell läuft nicht über den LLM-Router",
                           "Für diese Modelle gibt es keine PII-Prüfung des Routers: " + ", ".join(unknown)
                           + ". Was an sie ging, ist hier nicht nachvollziehbar."))
    if not router["reachable"]:
        out.append(finding("hoch", "ROUTER_UNERREICHBAR", "Router nicht erreichbar",
                           "Die PII-Daten der Sitzung konnten nicht gelesen werden; alle Aussagen unten "
                           "beruhen nur auf dem Chat. " + "; ".join(router["errors"][:3])))
        return out
    policy = router["policy"] or {}
    if cloud and not policy.get("pii_required"):
        out.append(finding("kritisch", "KEIN_SCHUTZ", "PII-Schutz ist für diesen Router-Schlüssel ausgeschaltet",
                           "Der Schlüssel meldet pii_required=false. Die Cloud-Modelle "
                           + ", ".join(sorted(set(cloud))) + " haben den Chat samt Werkzeugergebnissen im "
                           "Klartext erhalten. Nichts wurde gedeckt, nichts rückübersetzt."))
    elif cloud and not router["summary"]:
        out.append(finding("kritisch", "KEINE_SITZUNG", "Kein PII-Vorgang zu diesem Chat",
                           "Der Schlüssel verlangt PII-Schutz, der Router kennt aber keine Datenschutz-Sitzung "
                           f"zu diesem Chat ({router['router_session'] or 'keine Zuordnung'}). Entweder ging der "
                           "Chat an der Prüfung vorbei, oder die Sitzung ist bereits gelöscht."))
    if policy.get("pii_required") and not policy.get("pii_model_instructions", True):
        out.append(finding("mittel", "OHNE_MODELLHINWEIS", "Modell bekommt keinen Hinweis auf Deckwerte",
                           "pii_model_instructions=false: Das Modell erfährt nicht, dass Namen und Nummern "
                           "Platzhalter sind. Das begünstigt Verwirrung und Rückfragen zu »falschen« Daten."))
    if policy.get("pii_required") and access.get("review_header") != "attended":
        out.append(finding("niedrig", "OHNE_PRUEFDIALOG", "Prüfdialog ist nicht eingeschaltet",
                           "Der Provider sendet nicht x-llmrouter-pii-review: attended. Funde werden nicht zur "
                           "Entscheidung vorgelegt; Fehlalarme bleiben gedeckt."))
    return out


def check_service_counters(router: dict) -> list[dict]:
    summary = router["summary"] or {}
    out = []

    def number(key: str) -> int:
        try:
            return int(summary.get(key) or 0)
        except (TypeError, ValueError):
            return 0

    if number("durchgerutscht"):
        out.append(finding("kritisch", "DURCHGERUTSCHT", "Der PII-Dienst meldet durchgerutschte Klartextwerte",
                           f"{number('durchgerutscht')} bekannte Werte standen bei der Schlussprüfung noch im "
                           "Klartext in dem, was an ein Modell ging."))
    if number("deckwerteVerblieben"):
        out.append(finding("hoch", "DECKWERT_VERBLIEBEN", "Deckwerte blieben nach der Rückübersetzung stehen",
                           f"{number('deckwerteVerblieben')} Deckwerte waren in Modellausgaben nicht zurückübersetzt "
                           f"({number('deckwerteKorrigiert')} wurden nachträglich korrigiert)."))
    if number("fehler"):
        out.append(finding("hoch", "DIENSTFEHLER", "Fehler im PII-Dienst während des Chats",
                           f"{number('fehler')} Vorgänge endeten mit einem Fehler."))
    if number("pruefungOffen"):
        out.append(finding("mittel", "PRUEFUNG_OFFEN", "Unentschiedene Funde",
                           f"{number('pruefungOffen')} Funde warten auf eine Entscheidung und bleiben so lange "
                           "gedeckt; das Modell arbeitet für sie mit Platzhaltern."))
    email = summary.get("emailDeckung") or {}
    if isinstance(email, dict) and int(email.get("domainAbweichungen") or 0):
        out.append(finding("mittel", "EMAIL_DOMAIN", "E-Mail-Deckwerte mit anderer Domain",
                           f"{email.get('domainAbweichungen')} von {email.get('paare')} E-Mail-Adressen haben als "
                           "Deckwert eine andere Domain; Bezüge auf die Firma gehen dem Modell verloren."))
    return out


# What the PII service did with a value it detected. Only `replaced` means covered.
DECIDED_NOT_PII = {"user_false_positive", "debunked", "false_positive", "rule_false_positive"}


def detected_not_covered(router: dict) -> tuple[list[dict], list[dict]]:
    """Values the service detected but sent on unchanged: (open, deliberately released)."""
    replaced = {squeeze(row.get("surface")) for row in router["findings"]
                if row.get("action") == "replaced" or row.get("cover")}
    open_rows, released = {}, {}
    for row in router["findings"]:
        surface, action = str(row.get("surface") or ""), str(row.get("action") or "")
        if not surface or row.get("cover") or action == "replaced" or squeeze(surface) in replaced:
            continue
        target = released if action in DECIDED_NOT_PII else open_rows
        entry = target.setdefault((surface, str(row.get("kind") or "")),
                                  {"surface": surface, "kind": str(row.get("kind") or ""),
                                   "actions": set(), "sources": set()})
        entry["actions"].add(action)
        entry["sources"].add(str(row.get("source") or ""))
    return list(open_rows.values()), list(released.values())


def check_detected_not_covered(router: dict) -> list[dict]:
    open_rows, released = detected_not_covered(router)
    out = []
    if open_rows:
        listing = "; ".join(f"{row['kind'] or 'Wert'} »{clip(row['surface'], 60)}« "
                            f"({', '.join(sorted(row['actions']))}, Quelle {', '.join(sorted(row['sources']))})"
                            for row in open_rows[:20])
        out.append(finding("kritisch", "ERKANNT_NICHT_GEDECKT",
                           f"{len(open_rows)} erkannte Werte gingen ohne Deckwert an das Modell",
                           "Der PII-Dienst hat diese Werte gefunden, aber nicht ersetzt: " + listing
                           + ". Darunter können auch Fehlerkennungen sein; echte Werte hat das Modell im "
                           "Klartext gesehen."))
    if released:
        listing = "; ".join(f"{row['kind'] or 'Wert'} »{clip(row['surface'], 60)}«" for row in released[:20])
        out.append(finding("niedrig", "BEWUSST_FREIGEGEBEN",
                           f"{len(released)} Werte wurden als Fehlalarm freigegeben",
                           "Per Entscheidung oder Regel nicht gedeckt: " + listing + "."))
    return out


def cover_pairs(router: dict) -> list[dict]:
    pairs, seen = [], set()
    for row in router["replacements"]:
        surface, cover = str(row.get("surface") or ""), str(row.get("cover") or "")
        if not surface or not cover or surface == cover or (surface, cover) in seen:
            continue
        seen.add((surface, cover))
        pairs.append({"id": f"E{len(pairs) + 1}", "surface": surface, "cover": cover,
                      "kind": str(row.get("kind") or ""), "count": row.get("count")})
    return pairs


def check_covers_left(items: list[dict], pairs: list[dict]) -> list[dict]:
    """Cover values in what the user or a tool saw: the way back failed."""
    surfaces = {squeeze(p["surface"]) for p in pairs}
    out = []
    for pair in pairs:
        cover = pair["cover"]
        # A cover that is also a real value of the chat, or too short to be telling, proves nothing.
        if len(cover) < 4 or squeeze(cover) in surfaces:
            continue
        needle = re.compile(r"(?<![\w@])" + re.escape(cover) + r"(?![\w@])", re.IGNORECASE)
        places = {"text": [], "tool_in": [], "tool_out": [], "user": []}
        for item in items:
            if item["kind"] == "tool":
                if needle.search(item["input"]):
                    places["tool_in"].append(where(item))
                if needle.search(item["output"]) or needle.search(item["error"]):
                    places["tool_out"].append(where(item))
            elif item["role"] == "user" and needle.search(item["text"]):
                places["user"].append(where(item))
            elif item["role"] == "assistant" and item["kind"] == "text" and needle.search(item["text"]):
                places["text"].append(where(item))
        label = f"{pair['id']} ({pair['kind'] or 'Wert'})"
        if places["tool_in"]:
            out.append(finding("kritisch", "DECKWERT_IM_WERKZEUG", f"Deckwert {label} ging an ein Werkzeug",
                               f"Statt »{pair['surface']}« erhielt ein Werkzeug den Deckwert »{cover}«. Dateien, "
                               "Befehle oder Suchen arbeiteten mit dem falschen Wert.", places["tool_in"]))
        if places["text"]:
            out.append(finding("hoch", "DECKWERT_IN_ANTWORT", f"Deckwert {label} steht in einer Antwort",
                               f"Der Nutzer las »{cover}« statt »{pair['surface']}«.", places["text"]))
        if places["tool_out"]:
            out.append(finding("hoch" if places["tool_in"] else "mittel", "DECKWERT_IN_DATEN",
                               f"Deckwert {label} steht in Werkzeugdaten",
                               f"»{cover}« kam aus einer Datei oder Ausgabe zurück"
                               + ("; der Platzhalter ist also dort angekommen." if places["tool_in"]
                                  else "; er wurde vermutlich früher dorthin geschrieben."), places["tool_out"]))
        if places["user"]:
            out.append(finding("niedrig", "DECKWERT_VOM_NUTZER", f"Deckwert {label} in einer Nutzernachricht",
                               f"Der Nutzer hat »{cover}« selbst geschrieben oder aus einer Antwort kopiert.",
                               places["user"]))
    return out


def check_uncovered_patterns(items: list[dict], pairs: list[dict], protected: bool,
                             known: list[dict] | None = None) -> list[dict]:
    """E-mail addresses, IBANs and phone numbers that went to the model without a cover."""
    covered = {squeeze(p["surface"]) for p in pairs}
    covers = {squeeze(p["cover"]) for p in pairs}
    # Values the service detected are reported by check_detected_not_covered.
    covered |= {squeeze(row.get("surface")) for row in (known or [])}
    found: dict[tuple[str, str], list[str]] = {}
    for item in items:
        if item["kind"] == "tool":
            text = item["output"]
        elif item["role"] == "user":
            text = item["text"]
        else:
            continue
        for kind, pattern in PATTERNS.items():
            for match in pattern.finditer(text):
                value = match.group(0).strip()
                key = squeeze(value)
                if key in covered or key in covers or any(key in c or c in key for c in covered if len(c) > 5):
                    continue
                found.setdefault((kind, value), []).append(where(item))
    if not found:
        return []
    label = {"email": "E-Mail-Adresse", "iban": "IBAN", "phone": "Telefonnummer"}
    listing = "; ".join(f"{label[kind]} »{value}«" for (kind, value) in list(found)[:15])
    places = [place for value in found.values() for place in value]
    if protected:
        return [finding("kritisch", "NICHT_ERKANNT", f"{len(found)} erkennbare Werte hat der PII-Dienst übersehen",
                        "Diese Werte standen in Nutzernachrichten oder Werkzeugergebnissen; der PII-Dienst führt "
                        "sie weder als Fund noch als Ersetzung: " + listing
                        + ". Sie gingen im Klartext an das Modell.", places)]
    return [finding("hoch", "KLARTEXT_MUSTER", f"{len(found)} erkennbare personenbezogene Werte im Klartext",
                    "Ohne PII-Schutz gingen unter anderem an das Modell: " + listing + ".", places)]


def check_behaviour(items: list[dict], export: dict) -> list[dict]:
    out = []
    tools = [i for i in items if i["kind"] == "tool"]
    repeats = Counter((i["tool"], i["input"]) for i in tools)
    for (tool, call_input), count in repeats.most_common():
        if count < LOOP_REPEATS:
            break
        places = [where(i) for i in tools if (i["tool"], i["input"]) == (tool, call_input)]
        out.append(finding("hoch", "SCHLEIFE", f"Derselbe Aufruf von {tool} {count}-mal",
                           "Identische Eingabe: " + clip(call_input, 240), places))
    failed = [i for i in tools if i["status"] not in ("completed", "") or i["error"]]
    if failed:
        out.append(finding("mittel" if len(failed) < 4 else "hoch", "WERKZEUGFEHLER",
                           f"{len(failed)} fehlgeschlagene Werkzeugaufrufe",
                           "; ".join(f"{i['tool']}: {clip(i['error'] or i['output'] or i['status'], 120)}"
                                     for i in failed[:6]), [where(i) for i in failed]))
    run = best = 0
    for item in tools:
        run = run + 1 if (item["status"] not in ("completed", "") or item["error"]) else 0
        best = max(best, run)
    if best >= 3:
        out.append(finding("hoch", "FEHLERSERIE", f"{best} Werkzeugfehler in Folge",
                           "Das Modell kam mehrfach hintereinander nicht weiter."))
    steps = Counter(i["msg"] for i in items if i["role"] == "assistant")
    per_turn = Counter()
    for item in items:
        if item["role"] == "assistant":
            per_turn[item["turn"]] = len({i["msg"] for i in items if i["role"] == "assistant" and i["turn"] == item["turn"]})
    for turn, count in per_turn.items():
        if count >= LONG_TURN_STEPS:
            out.append(finding("mittel", "LANGER_ZUG", f"{count} Modellschritte für eine Nutzernachricht",
                               f"Zug {turn} brauchte auffällig viele Schritte ({len(steps)} insgesamt im Chat)."))
    texts = Counter(squeeze(i["text"]) for i in items if i["role"] == "assistant" and i["kind"] == "text"
                    and len(i["text"]) > 40)
    for text, count in texts.items():
        if count >= 3:
            sample = next(i for i in items if i["kind"] == "text" and squeeze(i["text"]) == text)
            out.append(finding("mittel", "WIEDERHOLTE_ANTWORT", f"Dieselbe Antwort {count}-mal",
                               clip(sample["text"], 200),
                               [where(i) for i in items if i["kind"] == "text" and squeeze(i["text"]) == text]))
    odd = sorted({str(i["finish"]) for i in items if i["role"] == "assistant"
                  and i.get("finish") not in (None, "stop", "tool-calls", "tool_calls")})
    if odd:
        out.append(finding("mittel", "ABBRUCH", "Antworten endeten nicht regulär", "Ende mit: " + ", ".join(odd)))
    outcome = (export.get("info") or {}).get("outcome")
    if outcome not in (None, "succeeded"):
        out.append(finding("mittel", "AUSGANG", "Der Chat endete nicht erfolgreich", f"outcome={outcome}"))
    return out


SEVERITY_ORDER = {"kritisch": 0, "hoch": 1, "mittel": 2, "niedrig": 3}


def analyse(export: dict, router: dict, access: dict) -> dict:
    items = flatten(export)
    pairs = cover_pairs(router)
    protected = bool((router["policy"] or {}).get("pii_required")) and bool(router["summary"])
    findings = check_protection(items, router, access) + check_service_counters(router)
    if router["errors"]:
        findings.append(finding("hoch", "DATEN_UNVOLLSTAENDIG", "PII-Daten konnten nicht vollständig gelesen werden",
                                "Aussagen über gedeckte und ungedeckte Werte sind deshalb unsicher: "
                                + "; ".join(router["errors"][:3])))
    findings += (check_detected_not_covered(router) + check_covers_left(items, pairs)
                 + check_uncovered_patterns(items, pairs, protected, router["findings"])
                 + check_behaviour(items, export))
    findings.sort(key=lambda f: SEVERITY_ORDER.get(f["severity"], 9))
    undecided = [row for row in router["candidates"] if str(row.get("status")) not in ("confirmed", "")]
    return {"items": items, "pairs": pairs, "findings": findings, "protected": protected,
            "candidates_not_covered": undecided}


# -------------------------------------------------------------------- output

def render_findings(findings: list[dict]) -> str:
    if not findings:
        return "Keine Auffälligkeit in den automatischen Prüfungen.\n"
    lines = []
    for index, item in enumerate(findings, 1):
        lines.append(f"{index}. **[{item['severity'].upper()}] {item['title']}** (`{item['code']}`)")
        lines.append(f"   {item['detail']}")
        if item["places"]:
            lines.append("   Stellen: " + ", ".join(item["places"]))
    return "\n".join(lines) + "\n"


def render_transcript(items: list[dict]) -> str:
    lines = []
    for item in items:
        head = f"### {where(item)} · Zug {item['turn']}"
        if item["role"] == "assistant" and item.get("model"):
            head += f" · {item['model']}"
        lines.append(head)
        if item["kind"] == "tool":
            lines.append(f"Status: {item['status'] or '?'}")
            lines.append("Eingabe: " + clip(item["input"], TOOL_IN_LIMIT))
            if item["error"]:
                lines.append("Fehler: " + clip(item["error"], TOOL_OUT_LIMIT))
            if item["output"]:
                lines.append("Ergebnis:\n" + clip(item["output"], TOOL_OUT_LIMIT))
        else:
            if item.get("files"):
                lines.append("Anhänge: " + ", ".join(item["files"]))
            lines.append(clip(item["text"], TEXT_LIMIT))
        lines.append("")
    return "\n".join(lines)


def render_header(export: dict, router: dict, access: dict, result: dict, session_id: str) -> str:
    info = export.get("info") or {}
    policy = router["policy"] or {}
    summary = router["summary"] or {}
    models = sorted({f"{i.get('provider')}/{i.get('model')}" for i in result["items"]
                     if i["role"] == "assistant" and i.get("model")})
    counts = Counter(f["severity"] for f in result["findings"])
    keys = ("funde", "ersetzungen", "identitaeten", "pruefungen", "durchgerutscht", "rueckPruefungen",
            "deckwerteVerblieben", "deckwerteKorrigiert", "fehler", "pruefungOffen", "fehlalarmeNeu", "regelnAktiv")
    lines = [
        f"- Chat: {info.get('title') or '(ohne Titel)'} · `{session_id}`",
        f"- Modelle: {', '.join(models) or 'keine Modellantwort'}",
        f"- Umfang: {sum(1 for i in result['items'] if i['role'] == 'user')} Nutzernachrichten, "
        f"{sum(1 for i in result['items'] if i['kind'] == 'tool')} Werkzeugaufrufe",
        f"- Router: {'erreichbar' if router['reachable'] else 'NICHT erreichbar'} · Sitzung "
        f"`{router['router_session'] or '-'}`",
        f"- Schlüssel: pii_required={policy.get('pii_required')}, "
        f"pii_model_instructions={policy.get('pii_model_instructions')}, Prüfdialog="
        f"{access.get('review_header') or 'aus'}",
        "- PII-Dienst: " + (", ".join(f"{key}={summary.get(key)}" for key in keys if key in summary)
                            or "keine Sitzungsdaten"),
        f"- Ersetzungspaare: {len(result['pairs'])} · Vorgänge im Router: {len(router['traces'])}",
        "- Automatische Befunde: " + (", ".join(f"{counts[s]} {s}" for s in SEVERITY_ORDER if counts[s]) or "keine"),
    ]
    return "\n".join(lines) + "\n"


def local_report(export, router, access, result, session_id: str) -> str:
    """Everything with clear values next to cover values. Never shown to a model."""
    parts = [f"# PII-Prüfung · {dt.datetime.now().strftime('%Y-%m-%d %H:%M')}\n",
             "Dieser Bericht wurde lokal erzeugt und enthält Klartext neben Deckwerten. Nicht weitergeben.\n",
             "## Überblick\n", render_header(export, router, access, result, session_id),
             "## Automatische Befunde\n", render_findings(result["findings"])]
    if result["pairs"]:
        parts.append("## Ersetzungspaare (Klartext → Deckwert)\n")
        parts.append("| Nr. | Art | Klartext | Deckwert | Anzahl |\n|---|---|---|---|---|")
        for pair in result["pairs"]:
            parts.append(f"| {pair['id']} | {pair['kind']} | {pair['surface']} | {pair['cover']} | {pair['count']} |")
        parts.append("")
    open_rows, released = detected_not_covered(router)
    if open_rows or released:
        parts.append("## Erkannt, aber nicht ersetzt\n")
        parts.append("| Art | Wert | Aktion | Quelle |\n|---|---|---|---|")
        for row in open_rows + released:
            parts.append(f"| {row['kind']} | {row['surface']} | {', '.join(sorted(row['actions']))} | "
                         f"{', '.join(sorted(row['sources']))} |")
        parts.append("")
    if result["candidates_not_covered"]:
        parts.append("## Kandidaten mit anderem Urteil als »bestätigt«\n")
        for row in result["candidates_not_covered"][:100]:
            parts.append(f"- »{row.get('surface')}« ({row.get('kind')}, {row.get('detector')}): "
                         f"{row.get('status')} – {clip(row.get('reason'), 160)}")
        parts.append("")
    if router["errors"]:
        parts.append("## Lesefehler beim Router\n" + "\n".join(f"- {e}" for e in router["errors"]) + "\n")
    parts.append("## Bewertung durch das Modell\n\n_(wird vom Prüfbefehl ergänzt)_\n")
    return "\n".join(parts)


def model_digest(export, router, access, result, session_id: str, report: Path | None) -> str:
    """What the reviewing model reads. It passes the PII filter like any chat text."""
    covers = [f"{pair['id']} [{pair['kind'] or 'Wert'}] {pair['cover']}" for pair in result["pairs"]]
    candidates = [f"- »{row.get('surface')}« ({row.get('kind')}): {row.get('status')} – "
                  f"{clip(row.get('reason'), 120)}" for row in result["candidates_not_covered"][:40]]
    parts = [
        "# Belege für die PII-Prüfung\n",
        "## Überblick\n", render_header(export, router, access, result, session_id),
        "## Automatische Befunde (lokal mit den echten Werten geprüft, gelten als Tatsachen)\n",
        render_findings(result["findings"]),
        "## Deckwerte dieser Sitzung\n",
        ("Diese Zeichenfolgen sind Platzhalter des PII-Dienstes, keine echten Daten:\n\n"
         + "\n".join(f"- {line}" for line in covers[:300]) + "\n") if covers
        else "Es gibt keine Ersetzungspaare: In diesem Chat wurde nichts gedeckt.\n",
    ]
    open_rows, released = detected_not_covered(router)
    if open_rows or released:
        parts.append("## Vom PII-Dienst erkannt, aber nicht ersetzt (stehen im Verlauf im Klartext)\n")
        parts.append("\n".join(f"- {row['kind'] or 'Wert'}: »{clip(row['surface'], 80)}« "
                                f"({', '.join(sorted(row['actions']))})" for row in (open_rows + released)[:60]) + "\n")
    if candidates:
        parts += ["## Kandidaten mit anderem Urteil als »bestätigt«\n", "\n".join(candidates) + "\n"]
    parts += ["## Chatverlauf\n", render_transcript(result["items"])]
    if report is not None:
        parts.append(f"\n## Berichtsdatei\n\n`{report}`\n")
    return "\n".join(parts)


def report_path(session_id: str, out: str | None) -> Path:
    if out:
        return Path(out).expanduser()
    folder = Path.home() / ".opencode4brain" / "pii-check"
    stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
    return folder / f"pii-check-{session_id[-12:]}-{stamp}.md"


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--session", help="opencode session id (default: the running chat)")
    parser.add_argument("--export", help="read the chat from this export file instead of opencode")
    parser.add_argument("--out", help="report file (default: ~/.opencode4brain/pii-check/…)")
    parser.add_argument("--no-report", action="store_true", help="do not write the local report file")
    parser.add_argument("--json", action="store_true", help="print findings as JSON instead of the digest")
    args = parser.parse_args(argv)

    session_id = args.session or os.environ.get("OPENCODE_SESSION_ID", "")
    try:
        if args.export:
            export = json.loads(Path(args.export).read_text(encoding="utf-8"))
            session_id = session_id or (export.get("info") or {}).get("id", "")
        else:
            if not session_id:
                return fail("no session: run inside opencode or pass --session ID")
            export = export_session(session_id)
    except (OSError, ValueError, RuntimeError) as error:
        return fail(str(error))

    access = router_access()
    router = collect_router(access, session_id)
    result = analyse(export, router, access)

    report = None
    if not args.no_report:
        report = report_path(session_id, args.out)
        report.parent.mkdir(parents=True, exist_ok=True)
        report.write_text(local_report(export, router, access, result, session_id), encoding="utf-8")
        try:
            report.chmod(0o600)
        except OSError:
            pass

    if args.json:
        print(json.dumps({"session": session_id, "report": str(report) if report else None,
                          "protected": result["protected"], "findings": result["findings"],
                          "pairs": len(result["pairs"]), "router_errors": router["errors"]},
                         ensure_ascii=False, indent=2))
    else:
        print(model_digest(export, router, access, result, session_id, report))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
