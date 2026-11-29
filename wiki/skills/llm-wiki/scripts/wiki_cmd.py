#!/usr/bin/env python3
"""Dispatcher for the OpenCode /wiki command.

Usage (through the command template):
    /wiki                     -> status
    /wiki use <name|path>     -> set the active wiki, then show status
    /wiki use                 -> list wikis and the usage hint
    /wiki list                -> table with scope, search mode and rights
    /wiki mode <name> <mode>  -> search mode of an own wiki: always|on-demand|active
    /wiki rename <old> <new>  -> rename an own wiki (entry and folder)
    /wiki search <terms>      -> search the active wiki plus all `always` wikis
                                 (--on-demand, --with <name>, --all, --only-active)
    /wiki lint                -> structural health check
    /wiki sync [name]         -> bring a corpus up to date; announce texts to the PII vault
    /wiki files [name]        -> the files of a corpus with the text to read
"""

from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

W = Path(__file__).resolve().parent / "wiki.py"


def run(*args: str) -> int:
    return subprocess.call([sys.executable, str(W), *args])


def run_quiet(*args: str) -> int:
    return subprocess.call(
        [sys.executable, str(W), *args],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )


def main(argv: list[str]) -> int:
    raw = " ".join(argv).strip().strip('"').strip("'")
    parts = raw.split(None, 1)
    command = parts[0].lower().strip('"\'') if parts else ""
    rest = parts[1].strip().strip('"').strip("'") if len(parts) > 1 else ""

    if command in ("", "status"):
        code = run("status")
        run_quiet("dashboard")
        return code

    if command in ("use", "switch"):
        if not rest:
            run("list")
            print()
            print('Nutzung: /wiki use <name>   (z. B. /wiki use shared)')
            print('Oder Nummer: /wiki use 1   (Reihenfolge der Liste)')
            print('Zurueck zur Automatik: /wiki use auto')
            return 0
        if rest.isdigit():
            registry_path = Path.home() / ".config" / "opencode" / "llm-wiki.json"
            try:
                registry = json.loads(registry_path.read_text(encoding="utf-8"))
                names = sorted(registry.get("wikis", {}))
                index = int(rest) - 1
                if not 0 <= index < len(names):
                    print(f"Keine Nummer {rest}. Verfuegbar: 1-{len(names)}")
                    return 2
                rest = names[index]
            except (OSError, ValueError):
                print("Registry nicht lesbar.")
                return 2
        code = run("use", rest)
        if code == 0:
            run("status")
            run_quiet("dashboard")
        return code

    if command in ("list", "wikis"):
        return run("list")

    if command in ("rename", "umbenennen"):
        # /wiki rename <alt> <neu> [--folder <name> | --keep-folder]
        words = rest.split()
        if len(words) < 2:
            run("list")
            print()
            print("Nutzung: /wiki rename <alt> <neu> [--folder <ordnername> | --keep-folder]")
            print("  Benennt den Listeneintrag um. Der Ordner wird mit umbenannt, wenn er wie das")
            print("  Wiki hieß; sonst bleibt er (mit --folder <name> trotzdem umbenennen).")
            print("Nur für eigene (private) Wikis; zentrale Einträge pflegt die Administration.")
            return 0 if not words else 2
        code = run("rename", *words)
        if code == 0:
            run("list")
        return code

    if command in ("mode", "suchmodus"):
        # /wiki mode <name> always|on-demand|active: Suchmodus eines eigenen Wikis.
        words = rest.split()
        modes = ("always", "on-demand", "active")
        if len(words) != 2 or words[1].lower() not in modes:
            run("list")
            print()
            print("Nutzung: /wiki mode <name> always|on-demand|active")
            print("  always    = bei jeder Suche dabei")
            print("  on-demand = nur auf Wunsch (--on-demand, --with <name>)")
            print("  active    = nur, solange es das aktive Wiki ist")
            print("Nur für eigene (private) Wikis; zentrale Einträge sind fest.")
            return 0 if not words else 2
        code = run("config", "--wiki", words[0], "--search", words[1].lower())
        if code == 0:
            run("list")
        return code

    if command == "dashboard":
        return run("dashboard", "--wiki", rest) if rest else run("dashboard")

    if command == "search":
        # Schalter für den Suchumfang durchreichen, der Rest ist der Suchbegriff.
        flags: list[str] = []
        words: list[str] = []
        tokens = rest.split()
        index = 0
        while index < len(tokens):
            token = tokens[index]
            if token in ("--all", "--on-demand", "--only-active"):
                flags.append(token)
            elif token in ("--with", "--wiki") and index + 1 < len(tokens):
                flags += [token, tokens[index + 1]]
                index += 1
            else:
                words.append(token)
            index += 1
        query = " ".join(words).strip().strip('"').strip("'")
        if not query:
            print("Nutzung: /wiki search <begriff> [--on-demand | --with <name> | --all | --only-active]")
            return 2
        return run("search", query, *flags)

    if command == "lint":
        return run("lint")

    if command in ("sync", "abgleichen"):
        return run("sync", "--wiki", rest) if rest else run("sync")

    if command in ("files", "dateien"):
        return run("files", "--wiki", rest) if rest else run("files")

    if command in ("which", "permissions"):
        return run(command)

    print(f"Unbekannt: {command}")
    print("Verfügbar: status, use <name>, use, list, search <begriff> [--on-demand|--with <name>|--all|--only-active], mode <name> <modus>, rename <alt> <neu>, lint, sync [name], files [name], which, permissions")
    return 2


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
