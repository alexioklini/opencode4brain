#!/usr/bin/env python3
"""Dispatcher for the OpenCode /wiki command.

    /wiki                     -> all collections (list)
    /wiki mode <name> <mode>  -> visibility of an own collection: always|on-demand
    /wiki rename <old> <new>  -> rename an own collection (entry and folder)
    /wiki search <terms>      -> search the preset for this folder (--with <name>, --all)
    /wiki status [name]       -> status of one collection
    /wiki sync [name]         -> take in what changed in the sources
    /wiki files [name]        -> the files with their summary status
    /wiki pending [name]      -> what is to be summarised
    /wiki lint [name]         -> structural health check
"""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

W = Path(__file__).resolve().parent / "wiki.py"


def run(*args: str) -> int:
    return subprocess.call([sys.executable, str(W), *args])


def named(command: str, rest: str) -> int:
    return run(command, "--wiki", rest) if rest else run(command)


def main(argv: list[str]) -> int:
    raw = " ".join(argv).strip().strip('"').strip("'")
    parts = raw.split(None, 1)
    command = parts[0].lower().strip('"\'') if parts else ""
    rest = parts[1].strip().strip('"').strip("'") if len(parts) > 1 else ""

    if command in ("", "list", "wikis"):
        return run("list")

    if command in ("rename", "umbenennen"):
        words = rest.split()
        if len(words) < 2:
            run("list")
            print()
            print("Nutzung: /wiki rename <alt> <neu> [--folder <ordnername> | --keep-folder]")
            print("Nur für eigene Sammlungen; zentrale Einträge pflegt die Administration.")
            return 0 if not words else 2
        code = run("rename", *words)
        if code == 0:
            run("list")
        return code

    if command in ("mode", "sichtbar"):
        words = rest.split()
        if len(words) != 2 or words[1].lower() not in ("always", "on-demand"):
            run("list")
            print()
            print("Nutzung: /wiki mode <name> always|on-demand")
            print("  always    = in jedem Chat dabei")
            print("  on-demand = nur, wenn für den Chat gewählt")
            return 0 if not words else 2
        code = run("config", "--wiki", words[0], "--search", words[1].lower())
        if code == 0:
            run("list")
        return code

    if command == "search":
        flags: list[str] = []
        words: list[str] = []
        tokens = rest.split()
        index = 0
        while index < len(tokens):
            token = tokens[index]
            if token in ("--all", "--on-demand"):
                flags.append(token)
            elif token in ("--with", "--wiki") and index + 1 < len(tokens):
                flags += [token, tokens[index + 1]]
                index += 1
            else:
                words.append(token)
            index += 1
        query = " ".join(words).strip().strip('"').strip("'")
        if not query:
            print("Nutzung: /wiki search <begriff> [--with <name> | --all | --wiki <name>]")
            return 2
        return run("search", query, *flags)

    if command in ("status", "sync", "files", "pending", "lint", "sources"):
        return named(command, rest)
    if command == "abgleichen":
        return named("sync", rest)
    if command == "dateien":
        return named("files", rest)
    if command == "dashboard":
        return named("dashboard", rest)
    if command in ("which", "permissions"):
        return named(command, rest)

    print(f"Unbekannt: {command}")
    print("Verfügbar: list, status [name], search <begriff> [--with <name>|--all], mode <name> always|on-demand, "
          "rename <alt> <neu>, sync [name], files [name], pending [name], sources [name], lint [name]")
    return 2


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
