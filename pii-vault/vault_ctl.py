#!/usr/bin/env python3
"""Admin tool for the PII vault. Standard library only.

    vault_ctl.py events [--session <id>] [--kind error] [--limit 50]
    vault_ctl.py stats | sessions | decisions | export <session> | delete-session <session> | purge --days 30
    vault_ctl.py set-decision <TYPE> "<text>" confirmed|false_positive
    vault_ctl.py reset-decision <TYPE> "<text>"
    vault_ctl.py open-pairing        (on the service's machine: lets one client fetch the token)
    vault_ctl.py pair <file>         (on a client: fetches the token into a private file)
    vault_ctl.py set-gui-password    (on the service's machine: the password of the web GUI)

URL from --url or PII_VAULT_URL (default http://127.0.0.1:8765); the token from PII_VAULT_TOKEN,
--token-file, or ~/.pii-vault/token on the service's machine.
"""
import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

HOME = Path(os.environ.get("PII_VAULT_HOME", "~/.pii-vault")).expanduser()


def token(args) -> str:
    if os.environ.get("PII_VAULT_TOKEN"):
        return os.environ["PII_VAULT_TOKEN"]
    path = Path(args.token_file).expanduser() if args.token_file else HOME / "token"
    try:
        return path.read_text().strip()
    except OSError:
        sys.exit(f"Kein Zugangsschlüssel: {path} ist nicht lesbar (PII_VAULT_TOKEN oder --token-file angeben).")


def request(args, method: str, path: str, body=None, auth=True):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    if auth:
        headers["Authorization"] = "Bearer " + token(args)
    req = urllib.request.Request(args.url.rstrip("/") + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as response:
            return json.loads(response.read().decode())
    except urllib.error.HTTPError as error:
        sys.exit(f"HTTP {error.code}: {error.read().decode(errors='replace')}")
    except urllib.error.URLError as error:
        sys.exit(f"PII-Dienst unter {args.url} nicht erreichbar: {error.reason}")


def set_gui_password() -> None:
    """Stores a salted scrypt hash of the web GUI's password in gui_password (owner only).
    The format is the one pii_vault/gui.py reads; the password is never shown or kept."""
    import getpass
    import hashlib
    import secrets
    import unicodedata
    if sys.stdin.isatty():
        password = getpass.getpass("Neues Passwort für die Weboberfläche: ")
        if password != getpass.getpass("Noch einmal: "):
            sys.exit("Die beiden Eingaben stimmen nicht überein. Es wurde nichts geändert.")
    else:
        password = sys.stdin.readline().rstrip("\r\n")
    if len(password) < 12:
        sys.exit("Das Passwort muss mindestens 12 Zeichen haben. Es wurde nichts geändert.")
    salt = secrets.token_bytes(16)
    n, r, p = 2 ** 15, 8, 1
    digest = hashlib.scrypt(unicodedata.normalize("NFKC", password).encode("utf-8"), salt=salt, n=n, r=r, p=p,
                            maxmem=128 * 1024 * 1024, dklen=32)
    HOME.mkdir(parents=True, exist_ok=True)
    os.chmod(HOME, 0o700)
    temporary = HOME / ("gui_password." + secrets.token_hex(4))
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as handle:
        handle.write(json.dumps({"scheme": "scrypt", "n": n, "r": r, "p": p, "salt": salt.hex(), "hash": digest.hex()}) + "\n")
    os.replace(temporary, HOME / "gui_password")
    print(f"Passwort der Weboberfläche gesetzt ({HOME / 'gui_password'}). Es gilt sofort; bestehende Anmeldungen sind beendet.")


def main() -> None:
    parser = argparse.ArgumentParser(description="Admin tool for the PII vault")
    parser.add_argument("--url", default=os.environ.get("PII_VAULT_URL", "http://127.0.0.1:8765"))
    parser.add_argument("--token-file", default=None)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("health")
    sub.add_parser("stats")
    sub.add_parser("decisions")
    sub.add_parser("sessions")
    events = sub.add_parser("events")
    events.add_argument("--session", default="")
    events.add_argument("--kind", default="")
    events.add_argument("--limit", type=int, default=50)
    for name in ("export", "findings", "delete-session"):
        sub.add_parser(name).add_argument("session_id")
    sub.add_parser("erase-user").add_argument("user_id", type=int)
    sub.add_parser("search").add_argument("terms", nargs="+")
    purge = sub.add_parser("purge")
    purge.add_argument("--days", type=int, default=30)
    decide = sub.add_parser("set-decision")
    decide.add_argument("entity_type")
    decide.add_argument("text")
    decide.add_argument("decision", choices=["confirmed", "false_positive"])
    reset = sub.add_parser("reset-decision")
    reset.add_argument("entity_type")
    reset.add_argument("text")
    sub.add_parser("open-pairing")
    sub.add_parser("pair").add_argument("file")
    sub.add_parser("set-gui-password")
    args = parser.parse_args()
    quote = lambda value: urllib.parse.quote(value, safe="")

    if args.command == "set-gui-password":
        set_gui_password()
        return
    if args.command == "open-pairing":
        HOME.mkdir(parents=True, exist_ok=True)
        (HOME / "pairing").touch(mode=0o600)
        print("Kopplung geöffnet: der nächste Aufruf von /pair erhält den Zugangsschlüssel, danach ist sie wieder zu.")
        return
    if args.command == "pair":
        target = Path(args.file).expanduser()
        value = request(args, "POST", "/pair", auth=False)["token"]
        fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "w") as handle:
            handle.write(value + "\n")
        os.chmod(target, 0o600)
        print(f"Zugangsschlüssel gespeichert in {target}")
        return
    if args.command == "health":
        out = request(args, "GET", "/health", auth=False)
    elif args.command == "stats":
        out = request(args, "GET", "/v1/stats")
    elif args.command == "events":
        query = urllib.parse.urlencode({k: v for k, v in (("session_id", args.session), ("kind", args.kind), ("limit", args.limit)) if v})
        out = request(args, "GET", "/v1/events?" + query)
    elif args.command == "sessions":
        out = request(args, "GET", "/v1/sessions")
    elif args.command == "decisions":
        out = request(args, "GET", "/v1/decisions")
    elif args.command in ("export", "findings"):
        out = request(args, "GET", f"/v1/sessions/{quote(args.session_id)}/{args.command}")
    elif args.command == "delete-session":
        out = request(args, "DELETE", f"/v1/sessions/{quote(args.session_id)}")
    elif args.command == "erase-user":
        out = request(args, "POST", f"/v1/admin/erase-user/{args.user_id}")
    elif args.command == "search":
        out = request(args, "POST", "/v1/admin/search", {"begriffe": args.terms})
    elif args.command == "purge":
        out = request(args, "POST", f"/v1/sessions/purge?older_than_days={args.days}")
    elif args.command == "set-decision":
        out = request(args, "POST", "/v1/decisions", {"decisions": [
            {"entity_type": args.entity_type, "text": args.text, "decision": args.decision}]})
    else:
        out = request(args, "POST", "/v1/decisions", {"decisions": [
            {"entity_type": args.entity_type, "text": args.text, "decision": "reset"}]})
    print(json.dumps(out, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
