#!/usr/bin/env python3
"""Knowledge collections for OpenCode (stdlib only).

A collection has one storage location (collection.json, index.md, files.md, log.md, page
folders, .wiki-cache/) and any number of sources (folders or files) that are read where they
lie. The file layer (file list, converted texts, sync, PII preparation) always exists; summary
pages are written by the agent, only for chosen file kinds or files.

Which collections a chat sees: `chat --session ID` (LLM_WIKI_SESSION / LLM_WIKI_DIR in the
environment). Registry: ~/.config/opencode/llm-wiki.json (override LLM_WIKI_REGISTRY).
`wiki.py -h` lists the commands.
"""

from __future__ import annotations

import argparse
import contextlib
import datetime as dt
import getpass
import html
import io
import json
import os
import re
import shutil
import subprocess
import sys
import time
import unicodedata
import uuid
from pathlib import Path
from urllib.parse import quote

EXCLUDED_NAMES = {"index.md", "files.md", "log.md", "schema.md", "agents.md", "readme.md"}
EXCLUDED_DIRS = {".wiki-cache", ".git", "raw", "assets", "node_modules", ".obsidian"}
LINK_RE = re.compile(r"\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]")
FM_RE = re.compile(r"\A---\s*\n(.*?)\n---\s*(?:\n|$)", re.S)
TOKEN_RE = re.compile(r"[^\W_]+", re.UNICODE)
STALE_DAYS = 365
SOFT_LINES, HARD_LINES = 400, 800

# The one table of file kinds: every readable extension belongs to exactly one kind.
FILE_KINDS = {
    "pdf": (".pdf",),
    "word": (".docx", ".doc", ".docm", ".odt", ".rtf", ".epub"),
    "excel": (".xlsx", ".xls", ".xlsm", ".ods", ".csv", ".tsv"),
    "ppt": (".pptx", ".ppt", ".pptm", ".odp"),
    "mail": (".msg",),
    "text": (".txt", ".md", ".markdown", ".rst", ".log"),
    "image": (".png", ".jpg", ".jpeg", ".tif", ".tiff", ".bmp", ".webp", ".gif"),
    "code": (".xml", ".json", ".jsonl", ".yaml", ".yml", ".ini", ".cfg", ".conf", ".properties",
             ".html", ".htm", ".css", ".scss", ".js", ".ts", ".jsx", ".tsx", ".vue",
             ".py", ".ipynb", ".sql", ".ddl", ".dml", ".jcl", ".cbl", ".cob", ".cpy", ".rexx", ".rex",
             ".sh", ".bash", ".ps1", ".bat", ".cmd", ".java", ".cs", ".go", ".rs", ".rb", ".php", ".scl"),
}
KIND_BY_EXT = {ext: kind for kind, exts in FILE_KINDS.items() for ext in exts}
CHAT_KEEP_DAYS = 90


def file_kind(path) -> str:
    """pdf, word, excel, ppt, mail, text, image or code; an unknown extension counts as text."""
    return KIND_BY_EXT.get(Path(str(path).replace("\\", "/")).suffix.lower(), "text")


def parse_kinds(value) -> list[str]:
    """`pdf,word` -> ["pdf", "word"]; empty or `none` -> []. Unknown kinds end the command."""
    if value is None:
        return []
    parts = [part.strip().lower() for chunk in ([value] if isinstance(value, str) else value)
             for part in str(chunk).split(",") if part.strip()]
    parts = [part for part in parts if part != "none"]
    unknown = sorted(set(parts) - set(FILE_KINDS))
    if unknown:
        die(f"unknown file kind: {', '.join(unknown)}. Kinds: {', '.join(FILE_KINDS)}")
    return list(dict.fromkeys(parts))


JSON_ERRORS = False  # set by main() for --json: errors also go to stdout as {"error", "code", "reason"}
# Why a command failed, for surfaces that say it in their own words (docs/plan-wissen-vereint.md).
REASONS = ("off_in_chat", "unknown", "exists", "invalid_name", "not_empty", "inside_source", "not_source", "unreachable",
           "no_permission", "several_writable", "busy", "user_only", "other")


def die(message: str, code: int = 2, reason: str = "other") -> None:
    print(f"wiki: {message}", file=sys.stderr)
    if JSON_ERRORS:
        print(json.dumps({"error": message, "code": code, "reason": reason if reason in REASONS else "other"},
                         ensure_ascii=False), flush=True)
    raise SystemExit(code)


class Parser(argparse.ArgumentParser):
    """Argument errors end like every other error (also as JSON with --json)."""

    def error(self, message: str) -> None:  # type: ignore[override]
        self.print_usage(sys.stderr)
        die(f"{self.prog}: {message}", 2)


def nfc(name):
    """Names compare in one Unicode form (macOS hands over decomposed umlauts)."""
    return unicodedata.normalize("NFC", name) if isinstance(name, str) else name


def configure_streams() -> None:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")


def retry_io(func, attempts: int = 5, delay: float = 0.5):
    """Retry flaky network-share calls (WinError 59 and friends)."""
    last: OSError | None = None
    for attempt in range(attempts):
        try:
            return func()
        except OSError as exc:
            last = exc
            time.sleep(delay * (attempt + 1))
    raise last  # type: ignore[misc]


def status(args, message: str) -> None:
    """Progress output; stderr so --json on stdout stays parseable."""
    if getattr(args, "verbose", False):
        print(message, file=sys.stderr, flush=True)


PERMISSIONS = ("read", "write", "create")


# --------------------------------------------------------------------------
# registry and resolution


def registry_file() -> Path:
    override = os.environ.get("LLM_WIKI_REGISTRY")
    if override:
        return Path(override).expanduser()
    return Path.home() / ".config" / "opencode" / "llm-wiki.json"


def shared_root() -> Path:
    override = os.environ.get("LLM_WIKI_SHARED")
    if override:
        return Path(override).expanduser()
    if os.name == "nt":
        public = os.environ.get("PUBLIC") or r"C:\Users\Public"
        return Path(public) / "llm-wiki"
    return Path("/srv/llm-wiki")


SEARCH_MODES = ("always", "on-demand")
MANAGED_SCOPES = ("global", "team")
PRIVATE_LIST = "llm-wiki.private.json"


def normalize_search(value, scope: str) -> str:
    """Visibility of a collection: `always` (in every chat) or `on-demand` (only when chosen,
    or when its storage lies in the chat's folder). The earlier `active` reads as `on-demand`;
    central lists default to `always`."""
    text = str(value or "").strip().lower().replace("_", "-")
    if text in ("ondemand", "active"):
        text = "on-demand"
    if text in SEARCH_MODES:
        return text
    return "always" if scope in MANAGED_SCOPES else "on-demand"


def search_mode(value: str) -> str:
    """argparse type for --search; `active` is taken as `on-demand`."""
    if str(value).strip().lower() not in ("always", "on-demand", "ondemand", "active"):
        raise argparse.ArgumentTypeError("always or on-demand")
    return normalize_search(value, "private")


def _list_path(value: str, base: Path) -> Path:
    target = Path(os.path.expandvars(str(value))).expanduser()
    return target if target.is_absolute() else base / target


def load_registry() -> dict:
    """The user's view of all wikis.

    Without `sources` the registry file holds everything (one user, one file).
    With `sources` it only points at list files: lists with scope `global` or
    `team` are maintained centrally and read-only here, the `private` list is
    the user's own and also keeps personal rights.
    Keys starting with `_` are bookkeeping and never written back.
    """
    path = registry_file()
    main: dict = {}
    if path.is_file():
        try:
            main = json.loads(path.read_text(encoding="utf-8"))
        except (ValueError, OSError) as exc:
            die(f"cannot read registry {path}: {exc}")
        if not isinstance(main, dict):
            main = {}
    registry: dict = {
        "permissions": dict(main.get("permissions") or {}),
        "wikis": {},
        "_main": main,
        "_user": {},
        "_private_file": None,
        "_warnings": [],
    }

    def add(name: str, entry, scope: str, source: Path, managed: bool, team: str = "") -> None:
        if not isinstance(entry, dict) or not entry.get("path"):
            return
        name = nfc(name)
        if name in registry["wikis"]:
            registry["_warnings"].append(
                f"'{name}' in {source} is hidden by the entry from {registry['wikis'][name]['_source']}"
            )
            return
        item = dict(entry)
        item["scope"] = scope or str(entry.get("scope") or "private")
        item["search"] = normalize_search(entry.get("search"), item["scope"])
        item["_source"] = str(source)
        item["_managed"] = managed
        if managed and item["scope"] == "team":
            # The router's team id: whose heads keep this collection (entry, else its list).
            item["team"] = str(entry.get("team") or team or "").strip()
        registry["wikis"][name] = item

    sources = main.get("sources")
    if not isinstance(sources, list):
        for name, entry in (main.get("wikis") or {}).items():
            add(name, entry, "", path, False)
        return registry

    private_file: Path | None = None
    loaded: list[tuple[str, Path, dict]] = []
    for item in sources:
        if isinstance(item, str):
            item = {"file": item}
        if not isinstance(item, dict) or not item.get("file"):
            continue
        file = _list_path(item["file"], path.parent)
        scope = str(item.get("scope") or "").strip().lower()
        data = None
        if file.is_file():
            try:
                data = json.loads(file.read_text(encoding="utf-8"))
            except (ValueError, OSError) as exc:
                registry["_warnings"].append(f"list {file} is unreadable: {exc}")
        if not isinstance(data, dict):
            if scope == "private":
                data = {}
            else:
                if data is None and not file.is_file():
                    registry["_warnings"].append(f"list {file} is not reachable")
                continue
        scope = scope or str(data.get("scope") or "team").strip().lower()
        if scope == "private":
            if private_file is not None:
                registry["_warnings"].append(f"second private list {file} is ignored")
                continue
            private_file = file
        loaded.append((scope, file, data))

    if private_file is None:
        private_file = path.parent / PRIVATE_LIST
        data = {}
        if private_file.is_file():
            try:
                data = json.loads(private_file.read_text(encoding="utf-8"))
            except (ValueError, OSError) as exc:
                die(f"cannot read private wiki list {private_file}: {exc}")
        loaded.append(("private", private_file, data if isinstance(data, dict) else {}))

    rank = {"global": 0, "team": 1}
    loaded.sort(key=lambda row: rank.get(row[0], 2))
    for scope, file, data in loaded:
        for name, entry in (data.get("wikis") or {}).items():
            add(name, entry, scope, file, scope != "private", str(data.get("team") or ""))
        if file == private_file:
            registry["_user"] = data
    # Entries a single-file registry already had stay usable as private ones.
    for name, entry in (main.get("wikis") or {}).items():
        add(name, entry, "", path, False)

    user = registry["_user"]
    registry["_private_file"] = private_file
    base = main.get("permissions") or {}
    mine = user.get("permissions") or {}
    rights: dict[str, bool] = {}
    for key in PERMISSIONS:
        if base.get(key) is False:
            rights[key] = False  # a central deny is a ceiling
        elif isinstance(mine.get(key), bool):
            rights[key] = mine[key]
        elif isinstance(base.get(key), bool):
            rights[key] = base[key]
    registry["permissions"] = rights
    return registry


def _stored(entry: dict) -> dict:
    item = {key: value for key, value in entry.items() if not key.startswith("_")}
    if item.get("search") == normalize_search(None, str(item.get("scope") or "private")):
        item.pop("search", None)
    return item


def _write_text(path: Path, text: str) -> None:
    """Whole or not at all; a temporary name of its own, so two writers never share one."""
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_name(f"{path.name}.{os.getpid()}.{uuid.uuid4().hex[:8]}.tmp")
    try:
        temp.write_text(text, encoding="utf-8")
        os.replace(temp, path)
    finally:
        with contextlib.suppress(OSError):
            temp.unlink()


@contextlib.contextmanager
def file_lock(path: Path, timeout: float = 10.0, stale: float = 30.0):
    """A lock file made with O_EXCL (works on every system and share); a lock older than
    `stale` seconds is left from a crashed run and is taken over."""
    path.parent.mkdir(parents=True, exist_ok=True)
    deadline = time.time() + timeout
    while True:
        try:
            handle = os.open(str(path), os.O_CREAT | os.O_EXCL | os.O_WRONLY)
            os.write(handle, str(os.getpid()).encode())
            os.close(handle)
            break
        except FileExistsError:
            with contextlib.suppress(OSError):
                if time.time() - path.stat().st_mtime > stale:
                    path.unlink()
                    continue
            if time.time() > deadline:
                die(f"{path.name} is held by another run", 1, "busy")
            time.sleep(0.02)
    try:
        yield
    finally:
        with contextlib.suppress(OSError):
            path.unlink()


def _write_json(path: Path, data: dict) -> None:
    _write_text(path, json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def save_registry(data: dict) -> Path:
    """Writes what belongs to the user; central lists are never touched."""
    private = data.get("_private_file")
    if private is None:
        # Start from the file as it is: settings this script does not manage
        # (such as `ocr`) must survive a write.
        out = dict(data.get("_main") or {})
        out.update({key: value for key, value in data.items() if not key.startswith("_")})
        for key in ("active", "default"):  # the earlier selection; chats choose now
            out.pop(key, None)
        out["wikis"] = {name: _stored(entry) for name, entry in data["wikis"].items()}
        if not out.get("permissions"):
            out.pop("permissions", None)
        path = registry_file()
        _write_json(path, out)
        return path

    main = data.get("_main") or {}
    out = dict(data.get("_user") or {})
    out["scope"] = "private"
    out["wikis"] = {
        name: _stored(entry) for name, entry in data["wikis"].items() if not entry.get("_managed")
    }
    for key in ("active", "default"):  # the earlier selection; chats choose now
        out.pop(key, None)
    base = main.get("permissions") or {}
    mine = {
        key: value
        for key, value in (data.get("permissions") or {}).items()
        if isinstance(value, bool) and base.get(key) is not False and value != base.get(key)
    }
    if mine:
        out["permissions"] = mine
    else:
        out.pop("permissions", None)
    _write_json(Path(private), out)
    return Path(private)


def head_names() -> set[str]:
    """Central collections the caller keeps as their head (»Verantwortliche«). Only brain-setup
    says so, after asking the router: LLM_WIKI_HEAD for its own calls, `chat --head` for the
    chat it opens to write the summaries. Who may keep what is decided there, not here."""
    names = {nfc(part.strip()) for part in os.environ.get("LLM_WIKI_HEAD", "").split(",") if part.strip()}
    session = session_from_env()
    if session:
        with contextlib.suppress(OSError, ValueError):
            data = json.loads(head_file(session).read_text(encoding="utf-8"))
            names.update(nfc(str(name)) for name in data.get("head") or [])
    return names


def head_file(session: str) -> Path:
    return chat_file(session).with_suffix(".head.json")


def require_own_entry(registry: dict, name: str, head: bool = False) -> None:
    entry = registry["wikis"].get(name) or {}
    if entry.get("_managed") and not (head and name in head_names()):
        die(
            f"wiki '{name}' comes from the central list {entry.get('_source')} "
            f"(scope {entry.get('scope')}) and cannot be changed here.",
            3, "no_permission",
        )


def is_wiki(path: Path) -> bool:
    """A collection: its marker, or index.md and log.md (collections from before the marker)."""
    try:
        return path.is_dir() and ((path / "collection.json").is_file() or (path / "corpus.json").is_file()
                                  or ((path / "index.md").is_file() and (path / "log.md").is_file()))
    except OSError:
        return False


def corpus_module():
    """corpus.py (file layer, PII preparation); loaded only where it is needed."""
    here = str(Path(__file__).resolve().parent)
    if here not in sys.path:
        sys.path.insert(0, here)
    import corpus
    corpus.FILE_KIND = file_kind
    return corpus


def pii_prepare(root: Path, args) -> dict:
    """Announces the texts an agent reads from this wiki or corpus to the PII vault service.
    Never fails: without the service everything else works the same."""
    try:
        pages = [(page.rel + ".md", page.path) for page in collect_pages(root)]
        pages += [(name, root / name) for name in ("index.md", "files.md") if (root / name).is_file()]
        return corpus_module().pii_sync(root, pages, say=lambda message: status(args, message))
    except Exception as exc:  # noqa: BLE001 - preparation is an extra, never a reason to fail
        return {"status": "failed", "error": str(exc)[:200]}


def pii_line(report: dict) -> str:
    if report.get("status") in ("ok", "interrupted"):
        line = (f"{report['status']}: sent {report.get('sent', 0)}, released {report.get('released', 0)}, "
                f"texts {report.get('held', 0)}")
        for key in ("skipped", "refused"):
            if report.get(key):
                line += f", {key} {report[key]}"
    else:
        line = str(report.get("status"))
    return line + (f" ({report['error']})" if report.get("error") else "")


# --------------------------------------------------------------------------
# permissions


def current_user() -> str:
    return os.environ.get("LLM_WIKI_USER") or getpass.getuser()


def policy_file(root: Path) -> Path:
    return root / ".wiki-policy.json"


def load_policy(root: Path | None) -> dict:
    if root is None:
        return {}
    path = policy_file(root)
    if not path.is_file():
        return {}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (ValueError, OSError) as exc:
        die(f"cannot read wiki policy {path}: {exc} (deny until fixed)")
    return data if isinstance(data, dict) else {}


def effective_permissions(root: Path | None, registry: dict) -> dict:
    """General user rights, per-wiki override, then the central wiki policy.

    The per-wiki override replaces the general default for that wiki, so it may
    loosen it. The wiki policy is a ceiling: a deny there always wins.
    """
    user = current_user()
    general = registry.get("permissions") or {}
    override: dict = {}
    if root is not None:
        for name, entry in registry.get("wikis", {}).items():
            try:
                same = Path(entry.get("path", "")).expanduser().resolve() == root
            except OSError:
                same = False
            if same:
                override = dict(entry.get("permissions") or {})
                if entry.get("_managed") and name in head_names():
                    override.pop("write", None)  # the head keeps it: central »write: false« is for the others
                break

    permissions: dict[str, bool] = {}
    origin: dict[str, list[str]] = {}
    for key in PERMISSIONS:
        if isinstance(general.get(key), bool):
            permissions[key] = general[key]
            origin[key] = ["general"]
        else:
            permissions[key] = True
            origin[key] = ["default"]
        if key != "create" and isinstance(override.get(key), bool):
            permissions[key] = override[key]
            origin[key] = ["wiki-override"]

    def apply(layer: dict, label: str) -> None:
        if not isinstance(layer, dict):
            return
        for key in ("read", "write"):
            value = layer.get(key)
            if isinstance(value, bool):
                permissions[key] = permissions[key] and value
                origin[key].append(label)

    if root is not None:
        policy = load_policy(root)
        apply(policy.get("default") or {}, "policy:default")
        apply((policy.get("users") or {}).get(user) or {}, f"policy:{user}")

    return {
        "user": user,
        "wiki": str(root) if root else None,
        "permissions": permissions,
        "origin": {key: value for key, value in origin.items() if value},
        "policy_file": str(policy_file(root)) if root else None,
        "policy_exists": bool(root and policy_file(root).is_file()),
    }


def require_permission(root: Path | None, right: str, registry: dict | None = None) -> dict:
    info = effective_permissions(root, registry if registry is not None else load_registry())
    if not info["permissions"].get(right):
        target = str(root) if root else "new wikis"
        die(
            f"permission denied: '{right}' on {target} for user '{info['user']}'. "
            "See `wiki.py permissions` and the policy file.",
            3, "no_permission",
        )
    return info


def looks_like_path(value: str) -> bool:
    return (
        os.sep in value
        or "/" in value
        or (os.altsep and os.altsep in value)
        or value.startswith("~")
        or Path(value).is_dir()
    )


PROJECT_CONFIG_FILES = (
    ".opencode/llm-wiki.json",
    "llm-wiki.json",
    ".wiki.json",
    ".opencode/config.json",
)


def find_project_wiki_config(start: Path) -> tuple[Path, dict] | None:
    """Nearest project file that pins a wiki: {"wiki": "name"} or {"path": "..."}."""
    for base in [start, *start.parents]:
        for relative in PROJECT_CONFIG_FILES:
            path = base / relative
            if not path.is_file():
                continue
            try:
                data = json.loads(path.read_text(encoding="utf-8"))
            except (ValueError, OSError) as exc:
                die(f"cannot read project config {path}: {exc}")
            if isinstance(data, str):
                data = {"wiki": data}
            if not isinstance(data, dict):
                continue
            if relative == ".opencode/config.json":
                block = data.get("llmWiki")
                if isinstance(block, str):
                    block = {"wiki": block}
            else:
                block = data
            if isinstance(block, dict) and (block.get("wiki") or block.get("path")):
                return path, block
    return None


def entry_root(registry: dict, name: str) -> Path | None:
    entry = registry["wikis"].get(name)
    if not entry:
        return None
    path = Path(os.path.expandvars(str(entry["path"]))).expanduser()
    try:
        return path.resolve()
    except OSError:
        return path


def find_wiki(explicit: str | None, right: str = "read") -> Path:
    """The collection a command works on.

    --wiki NAME|PATH > LLM_WIKI > a project config > the collections of this chat (one that
    has `right`; several end the command with exit 2 and their names) > a `wiki/` or `.wiki/`
    folder upwards from here.
    """
    registry = load_registry()

    if explicit:
        if looks_like_path(explicit) and explicit not in registry["wikis"]:
            root = Path(explicit).expanduser().resolve()
            if not is_wiki(root):
                die(f"not a collection: {root}", reason="unreachable")
            # a path is no way around the chat's choice
            for name in registry["wikis"]:
                if entry_root(registry, name) == root:
                    refuse_off(registry, name)
            return root
        root = entry_root(registry, explicit)
        if root is None:
            die(f"unknown collection '{explicit}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}",
                reason="unknown")
        if not is_wiki(root):
            die(f"collection '{explicit}' is not reachable: {root}", reason="unreachable")
        refuse_off(registry, explicit)
        return root

    env = os.environ.get("LLM_WIKI")
    if env and not looks_like_path(env):
        env = nfc(env)
    if env:
        if looks_like_path(env):
            root = Path(env).expanduser().resolve()
            if not is_wiki(root):
                die(f"LLM_WIKI points at no collection: {root}", reason="unreachable")
            return root
        root = entry_root(registry, env)
        if root is None:
            die(f"LLM_WIKI names unknown collection '{env}'", reason="unknown")
        return root

    project = find_project_wiki_config(Path.cwd())
    if project is not None:
        source, block = project
        base = source.parent.parent if source.parent.name == ".opencode" else source.parent
        value = block.get("wiki") or block.get("path")
        if looks_like_path(str(value)):
            root = Path(str(value)).expanduser()
            if not root.is_absolute():
                root = (base / root).resolve()
            if not is_wiki(root):
                die(f"project config {source}: not a collection: {root}", reason="unreachable")
            return root
        root = entry_root(registry, str(value))
        if root is None:
            die(f"project config {source}: unknown collection '{value}'", reason="unknown")
        return root

    state = chat_state(registry, session_from_env())
    usable = []
    for name in state["selected"]:
        root = entry_root(registry, name)
        if root is not None and is_wiki(root) and effective_permissions(root, registry)["permissions"].get(right):
            usable.append((name, root))
    if len(usable) == 1:
        return usable[0][1]
    if len(usable) > 1:
        label = "writable " if right == "write" else ""
        die(f"several {label}collections in this chat: {', '.join(sorted(name for name, _ in usable))}. "
            "Ask which one is meant and pass --wiki NAME.", 2, "several_writable")

    cwd = Path.cwd()
    home = Path.home().resolve()
    for base in [cwd, *cwd.parents]:
        if base == home and cwd != home:
            continue
        for name in ("wiki", ".wiki"):
            candidate = base / name
            if is_wiki(candidate):
                return candidate.resolve()
        if is_wiki(base):
            return base.resolve()

    label = "writable " if right == "write" else ""
    if in_agent_chat() and session_from_env():
        # no pointer to `list` and --wiki: a model went through every collection from there (beta 112)
        if right == "write":
            die("no writable collection is on in this chat; write only into one that is on – "
                + SWITCH_ON + ".", 2, "off_in_chat")
        die("knowledge is not on in this chat (no collection is on). " + NO_WAY_ROUND, 2, "off_in_chat")
    die(f"no {label}collection in this chat. Pass --wiki NAME; `wiki.py chat` shows the chat's "
        f"collections, `wiki.py list` all of them.", 2)


# --------------------------------------------------------------------------
# knowledge per chat


def chats_dir() -> Path:
    override = os.environ.get("LLM_WIKI_CHATS")
    if override:
        return Path(override).expanduser()
    return Path.home() / ".config" / "opencode" / "llm-wiki-chats"


def session_from_env() -> str:
    """The chat a command runs in: LLM_WIKI_SESSION (set by the plugin), else the session id
    opencode gives every shell command of a chat."""
    return (os.environ.get("LLM_WIKI_SESSION") or os.environ.get("OPENCODE_SESSION_ID") or "").strip()


# What the model is told when what it asked for is off in its chat: no way round, the user switches.
SWITCH_ON = "the user switches collections on in the bar above the chat (Wissen)"
NO_WAY_ROUND = ("Do not look for its content another way (other commands, paths, file search, the web); "
                "answer from what you have and tell the user which collection to switch on if it is needed – " + SWITCH_ON + ".")


def in_agent_chat() -> bool:
    """The command runs in the shell of a chat's agent (opencode names the chat in every one, the
    plugin sets LLM_WIKI_SESSION), not in a terminal, brain-setup or the plugin's own calls."""
    return bool((os.environ.get("OPENCODE_SESSION_ID") or os.environ.get("LLM_WIKI_SESSION") or "").strip())


def off_here(registry: dict) -> set[str]:
    """The collections off in the chat whose agent runs this command; empty outside such a chat.
    Their places are not shown there (wiki 2.0.12): a model that saw them searched those folders
    with grep and find (skills-wissen, beta 109/112, Rhapsody 4.1)."""
    session = session_from_env()
    return set(chat_state(registry, session)["off"]) if session and in_agent_chat() else set()


def chat_file(session: str) -> Path:
    return chats_dir() / (re.sub(r"[^A-Za-z0-9_-]", "_", session)[:120] + ".json")


def read_chat(session: str) -> dict | None:
    if not session:
        return None
    try:
        data = json.loads(chat_file(session).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    if not isinstance(data, dict) or not isinstance(data.get("selected"), list):
        return None
    return data


def write_chat(session: str, directory: str, selected: list[str], off: list[str] | None = None) -> None:
    data = {"directory": directory, "selected": selected}
    if off:
        data["off"] = off
    _write_json(chat_file(session), data)
    cutoff = time.time() - CHAT_KEEP_DAYS * 86400
    with contextlib.suppress(OSError):
        for old in chats_dir().glob("*.json"):
            with contextlib.suppress(OSError):
                if old.stat().st_mtime < cutoff:
                    old.unlink()


def _same_or_below(path: Path, base: Path) -> bool:
    left = os.path.normcase(str(path))
    right = os.path.normcase(str(base)).rstrip("\\/")
    return left == right or left.startswith(right + os.sep) or left.startswith(right + "/")


def preset_names(registry: dict, directory: str) -> list[str]:
    """What a new chat starts with: every `always` collection, plus the `on-demand` ones whose
    storage lies in the chat's folder (or is it). Not for the home folder: every collection
    under ~/Wissen would be in it."""
    base = None
    if directory:
        try:
            base = Path(directory).expanduser().resolve()
        except OSError:
            base = Path(directory).expanduser()
        with contextlib.suppress(OSError):
            if base == Path.home().resolve():
                base = None
    out = []
    for name, entry in sorted(registry["wikis"].items()):
        if entry.get("search") == "always":
            out.append(name)
        elif base is not None:
            root = entry_root(registry, name)
            if root is not None and _same_or_below(root, base):
                out.append(name)
    return out


def chat_state(registry: dict, session: str, directory: str | None = None) -> dict:
    """The collections of a chat: the stored choice, else the preset for its folder."""
    stored = read_chat(session)
    directory = (directory or (stored or {}).get("directory") or os.environ.get("LLM_WIKI_DIR")
                 or str(Path.cwd()))
    preset = preset_names(registry, directory)
    if stored is not None:
        selected = [name for name in dict.fromkeys(nfc(str(item)) for item in stored["selected"])
                    if name in registry["wikis"]]
    else:
        selected = preset
    # Off in this chat: every collection that is not on – switched off by the user, or never chosen
    # (an `on-demand` one the chat did not pick). Such a collection is used only when the user names
    # it (NAMED). Until 2.0.6 only a stored choice made one off, so a chat without a choice reached
    # every on-demand collection through --with, --wiki and --on-demand (skills-wissen, 10.12.2026).
    off: list[str] = []
    if session:
        off = [name for name in sorted(registry["wikis"]) if name not in selected]
    return {"session": session, "directory": directory, "changed": stored is not None,
            "selected": selected, "preset": preset, "off": off}


# Set by `--named` (main): the user named the collection(s) of this command in their own message, so
# one switched off in the chat may be used for it.
NAMED = False


def named_by_user() -> list[str] | None:
    """The collections the user named in their last message, as the plugin hands them over
    (LLM_WIKI_NAMED, a JSON list); None when it does not (a terminal, an older plugin)."""
    raw = os.environ.get("LLM_WIKI_NAMED")
    if raw is None:
        return None
    try:
        value = json.loads(raw)
    except ValueError:
        return []
    return [nfc(str(item)) for item in value] if isinstance(value, list) else []


def refuse_off(registry: dict, name: str) -> None:
    """Ends the command when `name` is switched off in the chat the command runs in. `--named`
    opens it, but in a chat of the plugin only when the user's last message names it (wiki 2.0.8:
    a model set --named on its own, skills-wissen beta 102)."""
    session = session_from_env()
    if not session or not name:
        return
    if name not in chat_state(registry, session)["off"]:
        return
    named = named_by_user()
    if named is not None and nfc(name) in named:
        return  # the user named it: no need for the model to say so
    if NAMED:
        if named is None:
            return
        die(f"collection '{name}' is not on in this chat, and the user's message does not name it, so "
            "--named does not apply. " + NO_WAY_ROUND, 2, "off_in_chat")
    die(f"collection '{name}' is not on in this chat. " + NO_WAY_ROUND + " Only when the user named it "
        "in their own message: repeat the command with --named.", 2, "off_in_chat")


def page_files(root: Path) -> list[Path]:
    """The page files of a collection, sorted; never walks the cache, `raw/` or dot folders."""
    root = Path(root)
    # An earlier corpus converted where it lay can be its own source: then the user's files around
    # it are no pages, only the page folders count.
    own = not any(not item["file"] and real(item["path"]) == real(root)
                  for item in corpus_module().load_marker(root)["sources"])
    out = []
    for folder, dirs, names in os.walk(root, onerror=lambda error: None):
        top = folder == str(root)
        dirs[:] = sorted(name for name in dirs if not name.startswith(".") and not (top and name in EXCLUDED_DIRS)
                         and (own or not top or name in PAGE_DIRS))
        if top and not own:
            continue
        for name in names:
            if name.lower().endswith(".md") and name.lower() not in EXCLUDED_NAMES:
                out.append(Path(folder) / name)
    return sorted(out)


def count_pages(root: Path) -> int:
    """Pages without reading them (a list of many collections stays fast)."""
    return len(page_files(root))


def source_paths(module, root: Path) -> list[str]:
    """The paths of a collection's sources; none when its marker cannot be read."""
    try:
        return [str(item["path"]) for item in module.load_marker(root)["sources"]]
    except Exception:
        return []


def cmd_chat(args) -> int:
    registry = load_registry()
    session = args.session or session_from_env()
    if not session and (args.set or args.reset or args.head):
        die("which chat? Pass --session ID (or set LLM_WIKI_SESSION)")
    if (args.set or args.reset or args.head) and os.environ.get("OPENCODE_SESSION_ID"):
        # The agent's own shell (opencode names its chat in every one): which collections are on is the user's choice, made in the app
        # (beta 105: a model switched two collections on itself and answered from them).
        die("switching collections is the user's choice, in the bar above the chat (Wissen); "
            "tell the user which one to switch on", reason="user_only")
    if args.head:
        # The chat brain-setup opens for a head to write a central collection's summaries.
        if args.head not in registry["wikis"]:
            die(f"unknown collection '{args.head}'", reason="unknown")
        _write_json(head_file(session), {"head": [nfc(args.head)]})
    if args.set and args.set not in registry["wikis"]:
        die(f"unknown collection '{args.set}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}",
            reason="unknown")
    if args.set and args.on is None:
        die("--set needs --on or --off")
    if args.reset or args.set:
        # Two switches at once (two windows, quick clicks) must not lose one: read and write under a lock.
        with file_lock(chat_file(session).with_suffix(".lock")):
            if args.reset:
                args.dir = args.dir or (read_chat(session) or {}).get("directory")
                chat_file(session).unlink(missing_ok=True)
            else:
                state = chat_state(registry, session, args.dir)
                selected = [name for name in state["selected"] if name != args.set]
                off = [name for name in (read_chat(session) or {}).get("off") or [] if name != args.set]
                if args.on:
                    selected.append(args.set)
                else:
                    off.append(args.set)
                write_chat(session, state["directory"], selected, off)
    state = chat_state(registry, session, args.dir)
    module = corpus_module()
    # the agent's own `wiki.py chat`: where an off collection lies stays unsaid (the plugin asks
    # without the chat's variables and gets every place, for its lock)
    hidden = set() if not in_agent_chat() else {name for name in registry["wikis"] if name not in state["selected"]}
    rows = []
    for name in sorted(registry["wikis"]):
        root = entry_root(registry, name)
        reachable = root is not None and is_wiki(root)
        rights = effective_permissions(root, registry)["permissions"] if reachable else {}
        rows.append({
            "name": name,
            "files": module.stored_count(root) if reachable and rights.get("read") else 0,
            "pages": count_pages(root) if reachable and rights.get("read") else 0,
            "on": name in state["selected"],
            "preset": name in state["preset"],
            "writable": bool(reachable and rights.get("write")),
            "reachable": reachable,
            "search": registry["wikis"][name].get("search"),
            "description": registry["wikis"][name].get("description", ""),
            # where its pages lie: the plugin keeps the agent's own reads out of it while it is off
            "root": str(root) if root is not None and name not in hidden else "",
            # the user's files it is made from: closed too while it is off (wiki 2.0.8)
            "sources": source_paths(module, root) if reachable and name not in hidden else [],
        })
    report = {"session": session, "directory": state["directory"], "changed": state["changed"],
              "collections": rows}
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 0
    print(f"chat:    {session or '-'}" + ("  (own choice)" if state["changed"] else "  (preset)"))
    print(f"folder:  {state['directory']}")
    for row in rows:
        flags = ("writable" if row["writable"] else "read only") if row["reachable"] else "not reachable"
        print(f"  [{'x' if row['on'] else ' '}] {row['name']:<20} {row['files']:>5} files {row['pages']:>4} pages  {flags}")
    return 0


# --------------------------------------------------------------------------
# pages


def parse_frontmatter(text: str) -> tuple[dict, str]:
    match = FM_RE.match(text)
    if not match:
        return {}, text
    data: dict = {}
    for line in match.group(1).splitlines():
        if not line.strip() or line.lstrip().startswith("#") or ":" not in line:
            continue
        key, _, value = line.partition(":")
        key = key.strip().lower()
        value = value.strip()
        if value.startswith("[") and value.endswith("]"):
            data[key] = [v.strip().strip("'\"") for v in value[1:-1].split(",") if v.strip()]
        else:
            data[key] = value.strip("'\"")
    return data, text[match.end():]


def as_list(value) -> list[str]:
    if isinstance(value, list):
        return value
    if isinstance(value, str) and value:
        return [v.strip() for v in value.split(",") if v.strip()]
    return []


class Page:
    def __init__(self, root: Path, path: Path):
        self.path = path
        self.rel = path.relative_to(root).as_posix()[: -len(".md")]
        self.slug = path.stem
        self.text = path.read_text(encoding="utf-8", errors="replace")
        self.meta, self.body = parse_frontmatter(self.text)
        self.type = (self.meta.get("type") or "").strip().lower()
        self.title = (self.meta.get("title") or self.slug).strip()
        self.tags = [t.lower() for t in as_list(self.meta.get("tags"))]
        self.links = [m.strip() for m in LINK_RE.findall(self.body)]

    @property
    def lines(self) -> int:
        return len(self.text.splitlines())

    @property
    def original_url(self) -> str:
        raw = (self.meta.get("raw") or "").strip()
        if not raw or self.type != "source":
            return ""
        return file_url(raw)


def collect_pages(root: Path) -> list[Page]:
    return [Page(root, path) for path in page_files(root)]


def normalize_link(target: str) -> str:
    target = target.strip().replace("\\", "/").lstrip("/")
    target = re.sub(r"\.md$", "", target, flags=re.I)
    return target.lower().replace(" ", "-")


def link_index(pages: list[Page]) -> tuple[dict[str, Page], dict[str, list[Page]]]:
    by_path = {p.rel.lower(): p for p in pages}
    by_slug: dict[str, list[Page]] = {}
    for page in pages:
        by_slug.setdefault(page.slug.lower(), []).append(page)
    return by_path, by_slug


def resolve(target: str, by_path, by_slug) -> tuple[Page | None, str]:
    key = normalize_link(target)
    if key in by_path:
        return by_path[key], ""
    hits = by_slug.get(key) or by_slug.get(Path(key).name)
    if hits and len(hits) == 1:
        return hits[0], ""
    if hits:
        return None, "ambiguous"
    return None, "missing"


def tokenize(text: str) -> list[str]:
    return [t for t in TOKEN_RE.findall(text.lower()) if len(t) > 1]


# --------------------------------------------------------------------------
# commands


def text_versions(root: Path) -> dict[str, str]:
    """Original (as `raw:` names it) -> the converted text an agent reads instead of it.
    Text files are left out: they are read where they lie."""
    try:
        index = json.loads((root / ".wiki-cache" / "imports" / "index.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    out: dict[str, str] = {}
    module = None
    for entry in index.values() if isinstance(index, dict) else []:
        if not isinstance(entry, dict) or not entry.get("markdown") or (entry.get("kind") or "text") == "text":
            continue
        module = module or corpus_module()
        text = str(module.local_text(root, str(entry["markdown"])))
        for key in [entry.get("source"), entry.get("raw"), *(entry.get("seen") or {})]:
            if key:
                out[str(key).replace("\\", "/").lower()] = text
    return out


def text_version(versions: dict[str, str], raw: str) -> str:
    return versions.get(raw.strip().replace("\\", "/").lower(), "") if raw and versions else ""


def search_pages(root: Path, query: str, limit: int, type_filter: str | None,
                 wiki_name: str) -> list[dict]:
    pages = [p for p in collect_pages(root) if not type_filter or p.type == type_filter]
    if not pages:
        return []
    terms = tokenize(query)
    if not terms:
        return []
    versions = text_versions(root)

    docs = []
    for page in pages:
        body_tokens = tokenize(page.body)
        docs.append((page, body_tokens, {t: body_tokens.count(t) for t in terms}))

    avgdl = sum(len(tokens) for _, tokens, _ in docs) / len(docs) or 1.0
    df = {t: sum(1 for _, _, tf in docs if tf.get(t)) for t in terms}
    n = len(docs)
    k1, b = 1.2, 0.75

    results = []
    for page, tokens, tf in docs:
        score = 0.0
        dl = len(tokens) or 1
        haystack_title = f"{page.title} {page.slug}".lower()
        haystack_tags = " ".join(page.tags)
        for term in terms:
            freq = tf.get(term, 0)
            if not freq:
                if term in haystack_title:
                    freq = 1
                elif term in haystack_tags:
                    freq = 0.5
                else:
                    continue
            idf = 1 + (n - df.get(term, 0) + 0.5) / (df.get(term, 0) + 0.5)
            idf = max(0.1, idf)
            score += idf * (freq * (k1 + 1)) / (freq + k1 * (1 - b + b * dl / avgdl))
            if term in haystack_title:
                score += 2.0 * idf
            if term in haystack_tags:
                score += 1.0 * idf
        if score > 0:
            snippet = ""
            for line in page.body.splitlines():
                stripped = re.sub(r"\[\[([^\]|#]+)(?:\|[^\]]*)?\]\]", r"\1", line)
                stripped = stripped.strip(" #>*-|\t`_")
                stripped = stripped.replace("**", "")
                if stripped and any(t in stripped.lower() for t in terms):
                    snippet = re.sub(r"\s+", " ", stripped)[:160]
                    break
            results.append(
                {
                    "wiki": str(root),
                    "wiki_name": wiki_name,
                    "kind": "page",
                    "path": page.rel,
                    "title": page.title,
                    "type": page.type,
                    "score": round(score, 2),
                    "snippet": snippet,
                    "original": page.original_url,
                    "updated": page.meta.get("updated", ""),
                }
            )
            text = text_version(versions, page.meta.get("raw") or "") if page.type == "source" else ""
            if text:
                results[-1]["text"] = text

    results.sort(key=lambda r: r["score"], reverse=True)
    return results[:limit]


def norm_path(value) -> str:
    return os.path.normcase(os.path.normpath(str(value).replace("\\", "/")))


def pages_by_original(root: Path, pages: list[Page]) -> dict[str, Page]:
    """Normalised original path (frontmatter `raw:` of a source page) -> its page."""
    out: dict[str, Page] = {}
    for page in pages:
        raw = str(page.meta.get("raw") or "").strip() if page.type == "source" else ""
        if raw:
            out[norm_path(raw)] = page
            if not Path(raw).is_absolute() and not raw.startswith("\\\\"):
                out[norm_path(root / raw)] = page  # `raw/<file>` of collections that copied
    return out


def page_of(by_raw: dict[str, Page], original: str, entry: dict | None = None) -> Page | None:
    page = by_raw.get(norm_path(original))
    if page is None and entry and entry.get("raw"):
        page = by_raw.get(norm_path(entry["raw"]))
    return page


def iso_time(timestamp: float) -> str:
    return dt.datetime.fromtimestamp(timestamp).isoformat(timespec="seconds")


def is_current(summarized: str, modified: str) -> bool:
    """summarized >= modified; a date without time compares by day."""
    left = str(summarized or "").strip().replace(" ", "T")
    right = str(modified or "").strip().replace(" ", "T")
    if not left:
        return False
    if "T" not in left or "T" not in right:
        return left[:10] >= right[:10]
    return left[:19] >= right[:19]


STATUSES = ("ok", "old", "miss", "none")
ORDER = {"old": 0, "miss": 1, "ok": 2, "none": 3}  # how `files` and `pending` list them


def file_rows(root: Path, pages: list[Page] | None = None) -> list[dict]:
    """The files of a collection with their summary status.

    ok: the page is as new as the file · old: the file changed after its page · miss: meant to
    be summarised (`summaries`), no page yet · none: not meant to be, no page."""
    module = corpus_module()
    marker = module.load_marker(root)
    kinds = set(marker["summaries"]["kinds"])
    picked = {norm_path(file) for file in marker["summaries"]["files"]}
    index = module.imports_index(root)
    by_raw = pages_by_original(root, collect_pages(root) if pages is None else pages)
    rows = []
    for row in module.listing(root):
        original = str(row.get("original") or "")
        entry = index.get(row.get("sha256")) if isinstance(index.get(row.get("sha256")), dict) else None
        page = page_of(by_raw, original, entry)
        kind = file_kind(original)
        modified = str(row.get("modified") or "")
        summarized = ""
        if page is not None:
            summarized = str(page.meta.get("updated") or "").strip()
            if not summarized:
                with contextlib.suppress(OSError):
                    summarized = iso_time(page.path.stat().st_mtime)
            state = "ok" if is_current(summarized, modified) else "old"
        else:
            state = "miss" if kind in kinds or norm_path(original) in picked else "none"
        rows.append({
            "name": row.get("name") or Path(original).name,
            "original": original,
            "folder": row.get("folder") or "",
            "kind": kind,
            "text": row.get("text") or "",
            "bytes": int(row.get("bytes") or 0),
            "modified": modified,
            "summarized": summarized,
            "page": page.rel + ".md" if page is not None else "",
            "status": state,
            "title": row.get("title") or "",
        })
    return rows


def status_counts(rows: list[dict]) -> dict[str, int]:
    counts = {key: 0 for key in STATUSES}
    for row in rows:
        counts[row["status"]] = counts.get(row["status"], 0) + 1
    return counts


def format_size(size: int) -> str:
    return f"{size / 1048576:.1f} MB" if size >= 1048576 else f"{max(1, round(size / 1024))} KB"


def wiki_label(registry: dict, root: Path) -> str:
    for name, entry in registry["wikis"].items():
        try:
            if Path(entry["path"]).expanduser().resolve() == root:
                return name
        except OSError:
            continue
    return ""


def search_targets(args, registry: dict | None = None) -> list[tuple[str, Path]]:
    """Which collections a search covers.

    --wiki X      only X
    --all         every readable collection
    default       the collections of this chat (LLM_WIKI_SESSION), without a chat the preset
                  for this folder: every `always` one plus the `on-demand` ones stored here
    --on-demand   additionally every `on-demand` collection
    --with A,B    additionally the named ones
    Unreadable or unreachable collections are skipped.
    """
    registry = registry if registry is not None else load_registry()
    if getattr(args, "wiki", None):
        root = find_wiki(args.wiki)
        require_permission(root, "read", registry)
        return [(wiki_label(registry, root), root)]

    extra: list[str] = []
    for chunk in getattr(args, "with_wikis", None) or []:
        extra += [part.strip() for part in str(chunk).split(",") if part.strip()]
    unknown = sorted(set(extra) - set(registry["wikis"]))
    if unknown:
        die(f"unknown collection in --with: {', '.join(unknown)}. Known: {', '.join(sorted(registry['wikis'])) or 'none'}",
            reason="unknown")

    for name in extra:
        refuse_off(registry, name)
    state = chat_state(registry, session_from_env())
    # --all and --on-demand never bring in what the user switched off in this chat
    off = set() if NAMED or not session_from_env() else set(state["off"])
    if getattr(args, "all", False):
        names = sorted(name for name in registry["wikis"] if name not in off)
    else:
        names = list(state["selected"])
        if getattr(args, "on_demand", False):
            names += sorted(name for name, entry in registry["wikis"].items()
                            if entry.get("search") == "on-demand" and name not in off)
        names += extra
    roots: list[tuple[str, Path]] = []
    seen: set[Path] = set()
    for name in dict.fromkeys(names):
        target = entry_root(registry, name)
        if target is None or target in seen:
            continue
        if not is_wiki(target):
            status(args, f"skip {name}: not reachable ({target})")
            continue
        if not effective_permissions(target, registry)["permissions"].get("read"):
            status(args, f"skip {name}: no read permission")
            continue
        seen.add(target)
        roots.append((name, target))

    if not roots:
        if in_agent_chat() and session_from_env():
            die("knowledge is not on in this chat (no collection is on). " + NO_WAY_ROUND, 2, "off_in_chat")
        die("no readable collection in this chat. Pass --wiki NAME or --with NAME; see `wiki.py chat`.", 2)
    return roots


def scope_note(registry: dict, roots: list[tuple[str, Path]]) -> str:
    """One line that tells the reader what was searched and what else exists."""
    searched = {name for name, _ in roots}
    others = sorted(name for name in registry["wikis"] if name not in searched)
    line = "searched: " + ", ".join(name or "(selected)" for name, _ in roots)
    if others:
        shown = ", ".join(others[:8]) + (", …" if len(others) > 8 else "")
        line += f" | not in this chat: {shown} (add --with NAME)"
    return line


CONTENT_FILES, CONTENT_BYTES, CONTENT_SECONDS = 5, 40_000_000, 4.0


def search_content(roots, query: str) -> list[dict]:
    """The files whose text holds the words of the query, best first: `search` finds files by name and
    headings only, and models then needed several more calls (measured 23.12.2026). A word counts by its
    first letters (»Fristen« finds »Frist«); bounded in bytes and time, so a large collection stays quick.
    Only the numbers of the lines come back, never their text: the output of a program is searched for
    personal data only quickly, a file that is read in full (docs/pii-schutz.md)."""
    words = [w for w in re.findall(r"[^\W_]{3,}", query.lower()) if w not in {"der", "die", "das", "und", "für", "mit", "von", "ein", "eine", "the", "and", "for"}]
    stems = list(dict.fromkeys(w[:6] if len(w) > 7 else w[:5] if len(w) > 5 else w for w in words))[:8]
    if not stems:
        return []
    end, left, found = time.monotonic() + CONTENT_SECONDS, CONTENT_BYTES, []
    for name, root in roots:
        try:
            index = json.loads((root / ".wiki-cache" / "imports" / "index.json").read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        for entry in index.values():
            if left <= 0 or time.monotonic() > end:
                break
            markdown = entry.get("markdown")
            path = corpus_module().local_text(root, str(markdown)) if markdown else None
            try:
                text = path.read_text(encoding="utf-8", errors="replace") if path and path.is_file() else ""
            except OSError:
                continue
            left -= len(text)
            low = text.lower()
            has = [s for s in stems if s in low]
            if not has or len(has) * 2 < len(stems):
                continue
            lines = []
            for number, line in enumerate(text.splitlines(), 1):
                here = sum(1 for s in has if s in line.lower())
                if here and line.strip():
                    lines.append((-here, line.lstrip().startswith("#"), number))
            lines.sort()
            source = entry.get("source", "")
            found.append({"wiki_name": name, "title": Path(source).name, "path": str(path), "original": file_url(source),
                          "score": len(has), "lines": sorted(n for _, _, n in lines[:5]), "hits": len(lines)})
    found.sort(key=lambda r: (-r["score"], -r["hits"], r["title"].lower()))
    return found[:CONTENT_FILES]


def cmd_search(args) -> int:
    """Files and pages together; a file that has a page shows up through its page."""
    registry = load_registry()
    roots = search_targets(args, registry)
    several = len(roots) > 1
    results: list[dict] = []
    files: list[dict] = []
    module = corpus_module()
    for name, root in roots:
        label = name
        found = search_pages(root, args.query, args.limit, args.type, label)
        if args.type and args.type != "file":
            results.extend(found)
            continue
        pages = collect_pages(root)
        by_raw = pages_by_original(root, pages)
        shown = {row["path"] for row in found}
        for row in module.search(root, args.query, args.limit, label):
            page = None if args.type == "file" else page_of(by_raw, row["original"])
            if page is None:
                files.append(row)
            elif page.rel not in shown:
                shown.add(page.rel)
                found.append({"wiki": str(root), "wiki_name": label, "kind": "page", "path": page.rel,
                              "title": page.title, "type": page.type, "score": row["score"], "snippet": "",
                              "original": page.original_url, "updated": page.meta.get("updated", ""),
                              "text": row["path"]})
        results.extend(found)
    results.sort(key=lambda r: r["score"], reverse=True)
    results = results[: args.limit]
    files.sort(key=lambda r: (-r["score"], r["title"].lower()))
    files = files[: args.limit]
    for row in files:
        row["source"] = row["original"]
        row["original"] = file_url(row["source"])
    status(args, f"searched {len(roots)} collections, {len(results)} pages, {len(files)} files")

    if args.json:
        print(json.dumps(results + files, ensure_ascii=False, indent=2))
    else:
        for rank, row in enumerate(results, 1):
            prefix = f"[{row['wiki_name']}] " if several else ""
            print(f"{rank:2}. {row['score']:6.2f}  {prefix}{row['title']}")
            if row.get("original"):
                print(f"      Original: {row['original']}")
            if row.get("text"):
                print(f"      Text:     {row['text']}")
            print(f"      Wiki:     {row['path']}")
            if row["snippet"]:
                print(f"      {row['snippet']}")
        if files:
            print(("\n" if results else "") + "files (found by name and headings, not by content; read `Text:`, never the original):")
        for rank, row in enumerate(files, 1):
            prefix = f"[{row['wiki_name']}] " if several else ""
            title = "" if row["document_title"] == Path(row["title"]).stem else f" — {row['document_title']}"
            print(f"{rank:2}. {row['score']:6.2f}  {prefix}{row['title']}{title}")
            print(f"      Text:     {row['path']}")
            print(f"      Original: {row['original']}")
            print(f"      {row['folder']}, {format_size(row['bytes'])}, {str(row['updated'])[:10]}")
        content = [] if args.type and args.type != "file" else search_content(roots, args.query)
        if content:
            print(("\n" if results or files else "") + "with the words in the text (read `Text:` at these lines):")
        for rank, row in enumerate(content, 1):
            prefix = f"[{row['wiki_name']}] " if several else ""
            print(f"{rank:2}. {prefix}{row['title']}")
            print(f"      Text:     {row['path']}")
            print(f"      Original: {row['original']}")
            print(f"      Lines:    {', '.join(map(str, row['lines']))}" + (f" ({row['hits']} in all)" if row["hits"] > len(row["lines"]) else ""))
        if not results and not files and not content:
            print("no matches")
        if not args.wiki:
            print(scope_note(registry, roots))
    return 0


def cmd_grep(args) -> int:
    """Search the converted originals (and text sources), not just the pages."""
    roots = search_targets(args)
    wikis = roots if len(roots) > 1 else [("", roots[0][1])]

    try:
        pattern = re.compile(args.pattern, re.IGNORECASE)
    except re.error as exc:
        die(f"invalid pattern: {exc}")

    output: list[dict] = []
    for name, root in wikis:
        pages = collect_pages(root)
        by_raw = {
            (page.meta.get("raw") or "").strip().lower(): page
            for page in pages
            if (page.meta.get("raw") or "").strip()
        }
        index_path = root / ".wiki-cache" / "imports" / "index.json"
        if not index_path.is_file():
            continue
        try:
            index = json.loads(index_path.read_text(encoding="utf-8"))
        except ValueError:
            continue

        for entry in index.values():
            markdown = entry.get("markdown")
            if not markdown:
                continue
            path = corpus_module().local_text(root, str(markdown))
            if not path.is_file():
                continue
            try:
                text = path.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            hits = [
                {"line": number, "text": re.sub(r"\s+", " ", line).strip()}
                for number, line in enumerate(text.splitlines(), 1)
                if pattern.search(line)
            ]
            if not hits:
                continue
            source = entry.get("source", "")
            page = by_raw.get(source.lower())
            output.append(
                {
                    "wiki": name,
                    "page": page.rel if page else "",
                    "title": page.title if page else Path(source).stem,
                    "source": source,
                    "text": str(path),
                    "original": file_url(source),
                    "hits": hits[: args.max_hits],
                    "total_hits": len(hits),
                }
            )

    output.sort(key=lambda row: row["total_hits"], reverse=True)
    output = output[: args.limit]

    if args.json:
        print(json.dumps(output, ensure_ascii=False, indent=2))
        return 0

    for row in output:
        prefix = f"[{row['wiki']}] " if row["wiki"] else ""
        print(f"{prefix}{row['title']}  - {row['total_hits']} hits")
        print(f"  Original: {row['original']}")
        if row["text"] != row["source"]:
            print(f"  Text:     {row['text']}")
        if row["page"]:
            print(f"  Wiki:     {row['page']}")
        for hit in row["hits"]:
            print(f"  L{hit['line']}: {hit['text'][:180]}")
        print()
    if not output:
        print("no matches in converted originals")
    return 0


def cmd_lint(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    pages = collect_pages(root)
    status(args, f"lint: {root}  pages={len(pages)}")
    by_path, by_slug = link_index(pages)
    inbound: dict[str, set[str]] = {p.rel: set() for p in pages}
    broken: list[tuple[str, str]] = []
    ambiguous: list[tuple[str, str]] = []

    for page in pages:
        for target in page.links:
            hit, problem = resolve(target, by_path, by_slug)
            if hit is not None:
                if hit.rel != page.rel:
                    inbound[hit.rel].add(page.rel)
            elif problem == "ambiguous":
                ambiguous.append((page.rel, target))
            elif not target.lower().startswith(("http:", "https:", "mailto:")):
                broken.append((page.rel, target))

    orphans = [p.rel for p in pages if not inbound[p.rel]]
    missing_meta = [p.rel for p in pages if not p.meta or not p.type]
    oversized = [
        {"path": p.rel, "lines": p.lines, "level": "hard" if p.lines > HARD_LINES else "soft"}
        for p in pages
        if p.lines > SOFT_LINES
    ]
    stale = []
    cutoff = dt.date.today() - dt.timedelta(days=STALE_DAYS)
    for page in pages:
        raw = (page.meta.get("updated") or "").strip()
        try:
            updated = dt.date.fromisoformat(raw[:10])
        except ValueError:
            continue
        if updated < cutoff:
            stale.append({"path": page.rel, "updated": updated.isoformat()})

    report = {
        "wiki": str(root),
        "pages": len(pages),
        "broken_links": [{"page": p, "target": t} for p, t in broken],
        "ambiguous_links": [{"page": p, "target": t} for p, t in ambiguous],
        "orphans": orphans,
        "missing_frontmatter": missing_meta,
        "oversized": oversized,
        "stale": stale,
    }
    problems = len(broken) + len(ambiguous) + len(missing_meta)

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(f"wiki: {root}  ({len(pages)} pages)")
        if broken:
            print(f"\nbroken links ({len(broken)}):")
            for page, target in broken[: args.max_items]:
                print(f"  {page} -> [[{target}]]")
        if ambiguous:
            print(f"\nambiguous links ({len(ambiguous)}):")
            for page, target in ambiguous[: args.max_items]:
                print(f"  {page} -> [[{target}]] (matches several pages)")
        if orphans:
            print(f"\norphans ({len(orphans)}):")
            for page in orphans[: args.max_items]:
                print(f"  {page}")
        if missing_meta:
            print(f"\nmissing frontmatter/type ({len(missing_meta)}):")
            for page in missing_meta[: args.max_items]:
                print(f"  {page}")
        if oversized:
            print(f"\noversized pages ({len(oversized)}):")
            for row in oversized[: args.max_items]:
                print(f"  {row['path']} ({row['lines']} lines, {row['level']} cap)")
        if stale:
            print(f"\nstale (> {STALE_DAYS} days, {len(stale)}):")
            for row in stale[: args.max_items]:
                print(f"  {row['path']} (updated {row['updated']})")
        if not any([broken, ambiguous, orphans, missing_meta, oversized, stale]):
            print("clean")
    return 1 if problems else 0


def cmd_stats(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    pages = collect_pages(root)
    status(args, f"stats: {root}  pages={len(pages)}")
    by_path, by_slug = link_index(pages)
    inbound: dict[str, int] = {p.rel: 0 for p in pages}
    total_links = 0
    for page in pages:
        for target in page.links:
            hit, _ = resolve(target, by_path, by_slug)
            if hit is not None and hit.rel != page.rel:
                inbound[hit.rel] += 1
                total_links += 1

    by_type: dict[str, int] = {}
    for page in pages:
        by_type[page.type or "untyped"] = by_type.get(page.type or "untyped", 0) + 1

    words = sum(len(page.body.split()) for page in pages)
    hubs = sorted(inbound.items(), key=lambda kv: kv[1], reverse=True)[:5]
    report = {
        "wiki": str(root),
        "pages": len(pages),
        "by_type": by_type,
        "words": words,
        "links": total_links,
        "orphans": sum(1 for count in inbound.values() if count == 0),
        "hubs": [{"path": path, "inbound": count} for path, count in hubs if count],
    }
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(f"wiki:      {root}")
        print(f"pages:     {len(pages)}  " + ", ".join(f"{k}={v}" for k, v in sorted(by_type.items())))
        print(f"words:     {words}")
        print(f"links:     {total_links}  (orphans: {report['orphans']})")
        if report["hubs"]:
            print("hubs:      " + ", ".join(f"{h['path']} ({h['inbound']})" for h in report["hubs"]))
    return 0


SKIP_DIRS = {
    ".git", ".svn", ".hg", "node_modules", "__pycache__", ".wiki-cache",
    "system volume information", "$recycle.bin", "lost+found",
}
SKIP_NAMES = {"thumbs.db", "desktop.ini", ".ds_store"}
INVALID_PATH_CHARS = re.compile(r'[<>:"|?*\x00-\x1f]')


def safe_relative(rel: Path) -> Path:
    parts = []
    for part in rel.parts:
        clean = INVALID_PATH_CHARS.sub("_", part).strip(" .")
        parts.append(clean or "_")
    return Path(*parts)


def iter_source_files(base: Path, recursive: bool = True, exclude=()):
    """Yield (path, rel, size, mtime_ns) via scandir attributes.

    Directory listings carry the file attributes on Windows, so this avoids
    extra stat calls that flake out on some SMB shares (WinError 59).
    Subfolders only with `recursive`; folders in `exclude` (absolute paths) are left out.
    """
    skip = {norm_path(folder) for folder in exclude}
    stack = [base]
    while stack:
        current = stack.pop()
        try:
            with os.scandir(current) as entries:
                for entry in entries:
                    try:
                        if entry.is_dir(follow_symlinks=False):
                            if not recursive or entry.name.lower() in SKIP_DIRS or (
                                entry.name.startswith(".") and entry.name not in (".", "..")
                            ) or norm_path(entry.path) in skip:
                                continue
                            stack.append(Path(entry.path))
                        elif entry.is_file(follow_symlinks=False):
                            try:
                                info = entry.stat(follow_symlinks=False)
                                size, mtime = info.st_size, info.st_mtime_ns
                            except OSError:
                                size = mtime = None
                            path = Path(entry.path)
                            yield path, path.relative_to(base), size, mtime
                    except OSError:
                        continue
        except OSError:
            continue


def source_spec(path: Path, args=None, before: dict | None = None) -> dict:
    """A source with its filters: from the switches given, else as it was, else the defaults."""
    spec = dict(before or {"path": str(path), "recursive": True, "exclude": [],
                           "types": {"mode": "all", "kinds": []}, "max_size": 50})
    spec["path"] = str(path)
    with contextlib.suppress(OSError):
        spec["file"] = path.is_file()
    if args is not None:
        if getattr(args, "recursive", None) is not None:
            spec["recursive"] = args.recursive
        if getattr(args, "clear_exclude", False):
            spec["exclude"] = []
        if getattr(args, "exclude", None):
            spec["exclude"] = list(dict.fromkeys(
                str(Path(os.path.abspath(path / Path(folder).expanduser()))) for folder in args.exclude))
        if getattr(args, "types", None) or getattr(args, "kinds", None) is not None:
            mode = getattr(args, "types", None) or (spec.get("types") or {}).get("mode") or "all"
            kinds = parse_kinds(args.kinds) if getattr(args, "kinds", None) is not None \
                else list((spec.get("types") or {}).get("kinds") or [])
            if mode != "all" and not kinds:
                die("--types only/except needs --kinds k,k")
            spec["types"] = {"mode": mode, "kinds": kinds if mode != "all" else []}
        if getattr(args, "max_size", None) is not None:
            spec["max_size"] = args.max_size
    return corpus_module().normalize_source(spec)


def kind_allowed(spec: dict, path: Path) -> bool:
    types = spec.get("types") or {}
    mode, kinds = types.get("mode") or "all", set(types.get("kinds") or [])
    if mode == "only":
        return file_kind(path) in kinds
    if mode == "except":
        return file_kind(path) not in kinds
    return True


def run_import(args, root: Path, source: Path, sync: bool = False, spec: dict | None = None) -> dict:
    """Scans, converts and records the files of `source`, read where they lie; returns the
    manifest. `manifest["_kept"]` holds every file the filters took in (for `prune`).

    `sync` is the repeated run over a remembered source: a file that gave no text before and
    has not changed is not tried again (unless the OCR setting changed), and a run that found
    nothing new leaves no manifest behind.
    """
    spec = spec or source_spec(source, args)
    try:
        is_dir = source.is_dir()
    except OSError:
        is_dir = False
    # The storage location as it is reached through this source: a collection never takes in itself.
    storage = None
    with contextlib.suppress(ValueError):
        storage = source / real(root).relative_to(real(source))
    own_files: set[Path] = set()
    if storage == source:
        # An earlier corpus that lies in its own source (converted in place): only its own files stay out.
        own_files = {source / name for name in ("collection.json", "corpus.json", "files.md", "log.md", "index.md")}
        storage = None
    if is_dir:
        base = source
        candidates = list(iter_source_files(source, spec["recursive"], [*spec["exclude"], *([storage] if storage else [])]))
    elif source.suffix:
        base = source.parent
        candidates = [(source, Path(source.name), None, None)]
    else:
        die(f"source not found: {source}", reason="unreachable")

    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import markitdown_convert as converter
    ocr_mode = converter.ocr_settings()["mode"]
    # Versions the office-files skill keeps beside the originals (`.opencode/files`): one
    # version per original, so what is there is referred to and not converted again.
    shared = converter.shared_store()

    # Images are only taken in when OCR goes to a model (ocr.mode = router).
    convertible = converter.CONVERTIBLE | converter.ocr_image_sources()
    allowed = convertible | converter.TEXT_SOURCES | {".msg"}
    max_size = float(spec.get("max_size") or 0)
    max_bytes = int(max_size * 1024 * 1024) if max_size > 0 else None
    cache_dir = root / ".wiki-cache" / "parsed"
    converter_script = Path(__file__).resolve().parent / "markitdown_convert.py"
    mode = "in-place"
    kept: set[str] = set()

    imports_dir = root / ".wiki-cache" / "imports"
    index_path = imports_dir / "index.json"
    index: dict = {}
    index_before = ""
    if index_path.is_file():
        try:
            index_before = index_path.read_text(encoding="utf-8")
            index = json.loads(index_before)
        except ValueError:
            index = {}
    # Where each file was last seen with which size and change time: an unchanged file is
    # not read again to compute its checksum.
    by_path: dict[str, tuple[str, object]] = {}
    for known_digest, record in index.items():
        if isinstance(record, dict) and isinstance(record.get("seen"), dict):
            for seen_path, seen_stat in record["seen"].items():
                by_path[seen_path] = (known_digest, seen_stat)
    hashed = 0

    entries: list[dict] = []
    counts = {"new": 0, "duplicate": 0, "already": 0, "renamed": 0,
              "converted": 0, "text": 0, "errors": 0}
    skipped = {"unsupported": 0, "too_large": 0, "lock_or_system": 0, "excluded_dir": 0, "filtered": 0}
    if sync:
        skipped["failed_before"] = 0

    total = len(candidates)
    status(args, f"scan: {source}  ({total} entries, mode={mode})")

    for position, (path, rel, known_size, known_mtime) in enumerate(candidates, 1):
        if args.limit and len(entries) >= args.limit:
            break
        if any(
            part.lower() in SKIP_DIRS or (part.startswith(".") and part not in (".", ".."))
            for part in rel.parts[:-1]
        ) or (storage is not None and (storage in path.parents or root in path.parents)) or path in own_files:
            skipped["excluded_dir"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  (excluded dir)")
            continue
        name = path.name
        if name.lower() in SKIP_NAMES or name.startswith("~$"):
            skipped["lock_or_system"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  (lock/system file)")
            continue
        ext = path.suffix.lower()
        if ext not in allowed:
            skipped["unsupported"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  (unsupported {ext or 'file'})")
            continue
        if not kind_allowed(spec, path):
            skipped["filtered"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  (kind {file_kind(path)} left out)")
            continue
        size = known_size
        if size is None:
            try:
                size = retry_io(lambda: path.stat().st_size)
            except OSError:
                size = 0
        if max_bytes is not None and size > max_bytes:
            skipped["too_large"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  ({size / 1048576:.1f} MB too large)")
            continue

        kept.add(str(path))
        t0 = time.perf_counter()
        mtime = known_mtime
        if mtime is None:
            try:
                mtime = retry_io(lambda: path.stat().st_mtime_ns)
            except OSError:
                mtime = None
        stat_now = [size, mtime]
        before = by_path.get(str(path))

        try:
            if before and mtime and before[1] == stat_now and before[0] in index:
                digest = before[0]
            else:
                hashed += 1
                digest = retry_io(lambda: converter.file_sha256(path))
        except OSError as exc:
            counts["errors"] += 1
            entries.append(
                {
                    "source": str(path),
                    "raw": None,
                    "mode": mode,
                    "status": "error",
                    "error": str(exc),
                }
            )
            continue
        known = index.get(digest)
        if (sync and known and before and before[0] == digest and not known.get("markdown")
                and known.get("error") and known.get("ocr") == ocr_mode):
            skipped["failed_before"] += 1
            status(args, f"[{position:>4}/{total}] skip    {rel.as_posix()}  (gave no text before, unchanged)")
            continue

        target = path
        if known and known.get("source") == str(path):
            state = "already"
        elif known:
            state = "duplicate"
        else:
            state = "new"

        entry = {
            "source": str(path),
            "raw": str(target),
            "mode": mode,
            "bytes": size,
            "sha256": digest,
            "status": state,
            "kind": "office-pdf" if ext in convertible else ("msg" if ext == ".msg" else "text"),
            "markdown": str(target) if ext in converter.TEXT_SOURCES else None,
        }

        if not args.dry_run:
            reusable = (
                state in ("already", "duplicate")
                and known
                and known.get("markdown")
                and Path(known["markdown"]).is_file()
            )
            if reusable:
                entry["markdown"] = known["markdown"]
                entry["kind"] = known.get("kind", entry["kind"])
                entry["converted"] = entry["kind"] in ("markitdown", "msg", "office-pdf", "ocr")
                if entry["converted"]:
                    counts["converted"] += 1
            elif ext in convertible or ext == ".msg":
                existing = None
                convert_into = cache_dir
                if shared is not None:
                    try:
                        existing = shared.lookup(path, digest)
                        earlier = index.get(before[0]) if before and before[0] != digest else None
                        if (existing is None and isinstance(earlier, dict) and earlier.get("markdown")
                                and shared.in_store(Path(earlier["markdown"]))):
                            # The file changed and its text lay beside it: the new one goes there too.
                            convert_into = Path(earlier["markdown"]).parent
                    except OSError:
                        existing = None
                if existing is not None:
                    entry["markdown"] = str(existing)
                    entry["kind"] = "msg" if ext == ".msg" else "markitdown"
                    entry["converted"] = True
                    entry["shared"] = True
                    counts["converted"] += 1
                    counts["shared"] = counts.get("shared", 0) + 1
                else:
                    proc = subprocess.run(
                        [sys.executable, str(converter_script), str(target),
                         "--json", "--cache-dir", str(convert_into)],
                        capture_output=True,
                        text=True,
                        encoding="utf-8",
                        errors="replace",
                    )
                    try:
                        info = json.loads(proc.stdout.strip().splitlines()[-1])
                    except (ValueError, IndexError):
                        counts["errors"] += 1
                        entry["error"] = (proc.stderr or "").strip()[-300:]
                    else:
                        entry["markdown"] = info.get("markdown")
                        entry["kind"] = info.get("kind", entry["kind"])
                        entry["converted"] = bool(info.get("converted"))
                        if entry["converted"]:
                            counts["converted"] += 1
                    if convert_into != cache_dir:
                        with contextlib.suppress(OSError):
                            shared.cleanup(convert_into, path.parent)  # the stale version goes

            seen = dict(known.get("seen") or {}) if known else {}
            if known and "seen" not in known and known.get("source") and known["source"] != str(path):
                seen[str(known["source"])] = None
            seen[str(path)] = stat_now
            if before and before[0] != digest and isinstance(index.get(before[0]), dict):
                # The file changed: its earlier state no longer belongs to this path.
                index[before[0]].get("seen", {}).pop(str(path), None)
            by_path[str(path)] = (digest, stat_now)
            unchanged = bool(state == "already" and known and known.get("imported")
                             and known.get("markdown") == entry["markdown"])
            index[digest] = {
                "source": str(path),
                "raw": entry["raw"],
                "markdown": entry["markdown"],
                "kind": entry["kind"],
                "imported": known["imported"] if unchanged else dt.datetime.now().isoformat(timespec="seconds"),
                "seen": seen,
            }
            if not entry["markdown"]:
                index[digest]["error"] = str(entry.get("error") or "no text")[:300]
                index[digest]["ocr"] = ocr_mode

        key = "already" if state == "already" else state
        counts[key] = counts.get(key, 0) + 1
        entries.append(entry)
        detail = f" -> {Path(entry['markdown']).name}" if entry.get("markdown") else ""
        if entry.get("error"):
            detail = "  !! " + str(entry["error"]).splitlines()[0][:80]
        status(
            args,
            f"[{position:>4}/{total}] {entry['kind']:<9} {rel.as_posix()}{detail}"
            f"  ({state}, {time.perf_counter() - t0:.1f}s)",
        )

    counts["text"] = sum(1 for entry in entries if entry["kind"] == "text")
    if args.dry_run:
        counts["converted"] = sum(1 for entry in entries if entry["kind"] in ("office-pdf", "msg"))

    manifest = {
        "source": str(source),
        "wiki": str(root),
        "mode": mode,
        "created": dt.datetime.now().isoformat(timespec="seconds"),
        "dry_run": args.dry_run,
        "counts": counts,
        "skipped": skipped,
        "hashed": hashed,
        "files": entries,
        "_kept": kept,
    }
    news = counts["new"] + counts["duplicate"] + counts["renamed"] + counts["errors"]
    if not args.dry_run:
        imports_dir.mkdir(parents=True, exist_ok=True)
        if news or not sync:
            manifest_path = imports_dir / f"import-{dt.datetime.now():%Y%m%d-%H%M%S}.json"
            number = 1
            while manifest_path.exists():
                number += 1
                manifest_path = manifest_path.with_name(f"{manifest_path.stem.split('.')[0]}.{number}.json")
            saved = {key: value for key, value in manifest.items() if not key.startswith("_")}
            manifest_path.write_text(json.dumps(saved, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            manifest["manifest"] = str(manifest_path)
        index_after = json.dumps(index, ensure_ascii=False, indent=2) + "\n"
        if index_after != index_before:
            _write_text(index_path, index_after)
    return manifest


def mark_synced(root: Path) -> None:
    module = corpus_module()
    marker = module.load_marker(root)
    marker["last_sync"] = dt.datetime.now().isoformat(timespec="seconds")
    module.save_marker(root, marker)


def taken_by(spec: dict, path: Path) -> bool:
    """Whether the source `spec` takes in `path` with its filters (the size limit aside)."""
    base = Path(spec["path"])
    if spec.get("file"):
        return norm_path(base) == norm_path(path)
    try:
        rel = Path(os.path.relpath(path, base))
    except ValueError:  # another drive
        return False
    if rel.parts[:1] == ("..",) or str(rel) == ".":
        return False
    folders = rel.parts[:-1]
    if folders and not spec.get("recursive", True):
        return False
    if any(part.lower() in SKIP_DIRS or part.startswith(".") for part in folders):
        return False
    skip = {norm_path(folder) for folder in spec.get("exclude") or []}
    if skip and any(norm_path(parent) in skip for parent in path.parents):
        return False
    return kind_allowed(spec, path)


def other_sources(root: Path, but: str = ""):
    """A test for prune: is a file taken in by another source of the collection (its filters applied)?"""
    specs = [item for item in corpus_module().load_marker(root)["sources"] if item["path"] != but]
    return lambda original: any(taken_by(spec, Path(original)) for spec in specs)


def take_in(args, root: Path, source: Path, spec: dict) -> dict:
    """Imports one source and brings the file list, the indexes and the PII preparation up to
    date; files below it the filters no longer take in go."""
    manifest = run_import(args, root, source, spec=spec)
    kept = manifest.pop("_kept")
    manifest["source_spec"] = spec
    if args.dry_run:
        return manifest
    module = corpus_module()
    module.add_source(root, spec)
    mark_synced(root)
    removed = [] if getattr(args, "limit", 0) else module.prune(
        root, [source], kept=kept, protect=other_sources(root, but=str(source)))
    listing = rebuild_all(root)
    info = {"files": len(listing), "unreadable": len(module.unreadable(root)), "removed": len(removed)}
    manifest["corpus"] = manifest["collection"] = info
    counts = manifest["counts"]
    if counts["new"] + counts["duplicate"] + len(removed):
        log_line(root, f"import | {source} ({len(manifest['files'])} files, {len(listing)} in the collection)")
    if not getattr(args, "no_pii", False):
        manifest["pii"] = pii_prepare(root, args)
    return manifest


def print_import(manifest: dict, root: Path) -> None:
    counts, skipped, entries = manifest["counts"], manifest["skipped"], manifest["files"]
    spec = manifest.get("source_spec") or {}
    print(f"source:    {manifest['source']}")
    print(f"wiki:      {root}")
    filters = []
    if not spec.get("recursive", True):
        filters.append("no subfolders")
    if spec.get("exclude"):
        filters.append(f"{len(spec['exclude'])} folders left out")
    if (spec.get("types") or {}).get("mode", "all") != "all":
        filters.append(f"{spec['types']['mode']} {','.join(spec['types']['kinds'])}")
    if filters:
        print("filters:   " + ", ".join(filters))
    print(f"files:     {len(entries)}  new={counts['new']} already={counts['already']} duplicate={counts['duplicate']}")
    print(f"converted: {counts['converted']}  text={counts['text']}  errors={counts['errors']}"
          + (f"  ({counts['shared']} already had a Markdown version in .opencode/files)" if counts.get("shared") else ""))
    print("skipped:   " + (", ".join(f"{key}={value}" for key, value in skipped.items() if value) or "none"))
    if manifest.get("dry_run"):
        print("dry run:   nothing converted or recorded")
    if manifest.get("collection"):
        info = manifest["collection"]
        print(f"listed:    {info['files']} files to read"
              + (f", {info['unreadable']} gave no text (`wiki.py files --unreadable`)" if info["unreadable"] else "")
              + (f", {info['removed']} removed" if info["removed"] else ""))
        print("next:      `wiki.py search \"<words>\"` or `wiki.py files`; summaries only for chosen kinds or "
              "files (`wiki.py pending`)")
    if manifest.get("pii") and manifest["pii"].get("status") != "not configured":
        print(f"pii:       {pii_line(manifest['pii'])}")


def cmd_import(args) -> int:
    """`source add` and its earlier name `import`: remember a source and take it in."""
    root = find_wiki(args.wiki, "write")
    require_permission(root, "write")
    source = Path(os.path.abspath(Path(args.source).expanduser()))
    try:
        exists = source.exists()
    except OSError:
        exists = False
    if not exists:
        die(f"source not found: {source}", reason="unreachable")
    if storage_clash(root, source):
        die(f"the source {source} is the storage location of the collection or lies inside it", reason="inside_source")
    module = corpus_module()
    before = next((item for item in module.load_marker(root)["sources"] if item["path"] == str(source)), None)
    if getattr(args, "action", "") == "set" and before is None:
        known = ", ".join(item["path"] for item in module.load_marker(root)["sources"]) or "none"
        die(f"not a source of this collection: {source}. Sources: {known}", reason="not_source")
    manifest = take_in(args, root, source, source_spec(source, args, before))
    if args.json:
        print(json.dumps(manifest, ensure_ascii=False, indent=2))
    else:
        print_import(manifest, root)
    return 0


def cmd_source_remove(args) -> int:
    root = find_wiki(args.wiki, "write")
    require_permission(root, "write")
    source = Path(os.path.abspath(Path(args.source).expanduser()))
    module = corpus_module()
    if not module.drop_source(root, source):
        known = ", ".join(item["path"] for item in module.load_marker(root)["sources"]) or "none"
        die(f"not a source of this collection: {source}. Sources: {known}", reason="not_source")
    removed = module.prune(root, [], dropped=[source], protect=other_sources(root))
    listing = rebuild_all(root)
    log_line(root, f"source removed | {source} ({len(removed)} files)")
    report = {"wiki": str(root), "source": str(source), "removed": removed, "files": len(listing)}
    if not args.no_pii:
        report["pii"] = pii_prepare(root, args)
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(f"removed:   {source} and {len(removed)} files; {len(listing)} files remain")
    return 0


def cmd_source(args) -> int:
    if args.action == "remove":
        return cmd_source_remove(args)
    return cmd_import(args)


def log_line(root: Path, text: str) -> None:
    """One line for log.md."""
    try:
        with (root / "log.md").open("a", encoding="utf-8") as handle:
            handle.write(f"\n## [{dt.date.today().isoformat()}] {text} [{current_user()}]\n")
    except OSError:
        pass


_DRIVE_CACHE: dict[str, str | None] = {}


def _unc_for_drive(drive: str) -> str | None:
    """Map W: to server/share via `net use` so links survive drive changes."""
    drive = drive.upper()
    if drive in _DRIVE_CACHE:
        return _DRIVE_CACHE[drive]
    value = None
    if os.name == "nt":
        try:
            proc = subprocess.run(
                ["net", "use", f"{drive}:"],
                capture_output=True,
                text=True,
                errors="replace",
            )
            match = re.search(r"\\\\([^\\\s]+)\\([^\\\s]+)", proc.stdout or "")
            if match:
                value = f"{match.group(1)}/{match.group(2)}"
        except OSError:
            value = None
    _DRIVE_CACHE[drive] = value
    return value


def file_url(raw: str) -> str:
    """Turn a Windows path into a clickable file:// URL (UNC when possible)."""
    raw = raw.strip()
    match = re.match(r"^([A-Za-z]):[\\/](.*)$", raw)
    if match:
        drive, rest = match.group(1), match.group(2).replace("\\", "/")
        unc = _unc_for_drive(drive)
        if unc:
            return "file://" + quote(f"{unc}/{rest}", safe="/:$")
        return "file:///" + drive.upper() + ":/" + quote(rest, safe="/:$")
    if raw.startswith("\\\\"):
        return "file://" + quote(raw[2:].replace("\\", "/"), safe="/:$")
    try:
        return Path(raw).as_uri()
    except ValueError:
        return raw


def first_summary(body: str) -> str:
    for line in body.splitlines():
        text = re.sub(r"^[#>*\-\s]+", "", line).strip()
        text = re.sub(r"\s+", " ", text)
        if len(text) > 20 and not text.startswith("[["):
            return text[:140]
    return ""


def wiki_overview(root: Path | None = None, registry: dict | None = None) -> dict:
    """Where each wiki comes from and whether a plain search covers it.

    Shared by `status`, the dashboard file (desktop side panel) and `list`.
    """
    registry = registry if registry is not None else load_registry()
    rows = []
    current: dict | None = None
    for name, entry in sorted(registry["wikis"].items()):
        try:
            path = Path(entry["path"]).expanduser().resolve()
        except OSError:
            path = Path(entry["path"]).expanduser()
        reachable = is_wiki(path)
        readable = bool(effective_permissions(path, registry)["permissions"].get("read"))
        is_current = root is not None and path == root
        mode = entry.get("search") or "on-demand"
        row = {
            "name": name,
            "scope": entry.get("scope", "private"),
            "search": mode,
            "description": entry.get("description", ""),
            "team": entry.get("team", ""),
            "managed": bool(entry.get("_managed")),
            "current": is_current,
            "reachable": reachable,
            "readable": readable,
            "in_search": reachable and readable and mode == "always",
            "path": str(path),
            "kind": "collection",
        }
        rows.append(row)
        if is_current:
            current = row
    if root is not None and current is None:
        # A wiki found by folder or project config that is in no list.
        current = {"name": "(unregistered)", "scope": "private", "search": "on-demand", "managed": False,
                   "current": True, "reachable": True, "readable": True, "in_search": False, "path": str(root),
                   "kind": "collection"}
        rows.insert(0, current)
    import markitdown_convert as converter
    ocr = converter.ocr_settings()
    return {
        "current": current,
        "wikis": rows,
        "ocr": {"mode": ocr["mode"], "model": ocr.get("model") or ""},
        "warnings": list(registry.get("_warnings", [])),
    }


SCOPE_LABEL = {"global": "global", "team": "Team", "private": "privat", "shared": "geteilt"}
SEARCH_LABEL = {"always": "immer dabei", "on-demand": "auf Anfrage"}


def cmd_status(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    pages = collect_pages(root)
    by_path, by_slug = link_index(pages)
    inbound: dict[str, set[str]] = {page.rel: set() for page in pages}
    broken = 0

    for page in pages:
        for target in page.links:
            hit, _ = resolve(target, by_path, by_slug)
            if hit is not None:
                if hit.rel != page.rel:
                    inbound[hit.rel].add(page.rel)
            elif not target.lower().startswith(("http:", "https:", "mailto:")):
                broken += 1

    orphans = sum(1 for value in inbound.values() if not value)
    by_type: dict[str, int] = {}
    for page in pages:
        key = page.type or "untyped"
        by_type[key] = by_type.get(key, 0) + 1
    links = sum(len(value) for value in inbound.values())

    cache_dir = root / ".wiki-cache" / "parsed"
    cache_files = [f for f in cache_dir.glob("*") if f.is_file()] if cache_dir.is_dir() else []
    cache_bytes = sum(f.stat().st_size for f in cache_files)

    imports = sorted((root / ".wiki-cache" / "imports").glob("import-*.json"))
    last_import = None
    if imports:
        try:
            data = json.loads(imports[-1].read_text(encoding="utf-8"))
        except ValueError:
            data = {}
        last_import = {
            "manifest": imports[-1].name,
            "created": data.get("created"),
            "source": data.get("source"),
            "mode": data.get("mode"),
            "counts": data.get("counts", {}),
        }

    log_lines = [
        line.strip() for line in (root / "log.md").read_text(encoding="utf-8", errors="replace").splitlines()
        if line.startswith("## [") and "YYYY-MM-DD" not in line
    ][-args.limit:]

    recent = sorted(pages, key=lambda page: page.path.stat().st_mtime, reverse=True)[: args.limit]
    recent_rows = [
        {
            "path": page.rel,
            "title": page.title,
            "modified": dt.datetime.fromtimestamp(page.path.stat().st_mtime).strftime("%Y-%m-%d %H:%M"),
        }
        for page in recent
    ]

    report = {
        "wiki": str(root),
        "pages": len(pages),
        "by_type": by_type,
        "words": sum(len(page.body.split()) for page in pages),
        "links": links,
        "orphans": orphans,
        "broken_links": broken,
        "cache": {"files": len(cache_files), "bytes": cache_bytes},
        "last_import": last_import,
        "log": log_lines,
        "recent": recent_rows,
    }
    overview = wiki_overview(root)
    report.update({"name": (overview["current"] or {}).get("name"),
                   "scope": (overview["current"] or {}).get("scope"),
                   "search": (overview["current"] or {}).get("search"),
                   "description": (overview["current"] or {}).get("description", ""),
                   "managed": bool((overview["current"] or {}).get("managed")),
                   "team": (overview["current"] or {}).get("team", ""),
                   "wikis": overview["wikis"], "ocr": overview["ocr"],
                   "warnings": overview["warnings"]})
    module = corpus_module()
    rows = file_rows(root, pages)
    marker = module.load_marker(root)
    report.update(kind="collection", files=len(rows), unreadable=len(module.unreadable(root)),
                  counts=status_counts(rows), sources=marker["sources"], summaries=marker["summaries"],
                  last_sync=marker.get("last_sync") or (last_import or {}).get("created") or "")

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 0

    print(f"wiki:    {root}")
    print(f"name:    {report['name']} (origin {report['scope']}, visible {report['search']})")
    counts = report["counts"]
    print(f"files:   {report['files']} to read, {report['unreadable']} gave no text; summaries ok={counts['ok']} "
          f"old={counts['old']} miss={counts['miss']} none={counts['none']}")
    for item in report["sources"]:
        print(f"source:  {item['path']}" + ("" if item["recursive"] else " (no subfolders)"))
    wanted = report["summaries"]
    if wanted["kinds"] or wanted["files"]:
        print(f"summarise: kinds {','.join(wanted['kinds']) or '-'}; {len(wanted['files'])} chosen files")
    types = ", ".join(f"{k}={v}" for k, v in sorted(by_type.items()))
    print(f"pages:   {len(pages)}" + (f" ({types})" if types else ""))
    print(f"words:   {report['words']}")
    print(f"links:   {links} (orphans={orphans}, broken={broken})")
    print(f"cache:   {len(cache_files)} converted files, {cache_bytes / 1048576:.1f} MB")
    print("all:     name / origin / visibility / in every chat")
    for row in overview["wikis"]:
        note = "" if row["reachable"] else "  (not reachable)"
        if row["reachable"] and not row["readable"]:
            note = "  (no read permission)"
        print(f"  {'>' if row['current'] else ' '} {row['name']:<16} {row['scope']:<8} {row['search']:<10} "
              f"{'yes' if row['in_search'] else 'no'}{note}")
    ocr = overview["ocr"]
    print("ocr:     " + (f"router, model {ocr['model'] or '(missing)'}" if ocr["mode"] == "router"
                         else "reject (scanned PDFs and images are refused)"))
    for warning in overview["warnings"]:
        print(f"warning: {warning}")
    if last_import:
        counts = last_import["counts"]
        summary = ", ".join(f"{k}={v}" for k, v in counts.items())
        print(f"import:  {last_import['created']}  {last_import['source']}")
        print(f"         {last_import['mode']} - {summary}")
    else:
        print("import:  none")
    if log_lines:
        print("log:")
        for line in log_lines:
            print(f"  {line}")
    if recent_rows:
        print("recent:")
        for row in recent_rows:
            print(f"  {row['modified']}  {row['path']}")
    return 0


def cmd_dashboard(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    pages = collect_pages(root)
    sources = [p for p in pages if p.type == "source"]
    concepts = [p for p in pages if p.type == "concept"]
    by_path, by_slug = link_index(pages)
    inbound: dict[str, set[str]] = {p.rel: set() for p in pages}
    for page in pages:
        for target in page.links:
            hit, _ = resolve(target, by_path, by_slug)
            if hit is not None and hit.rel != page.rel:
                inbound[hit.rel].add(page.rel)
    links = sum(len(v) for v in inbound.values())
    orphans = sum(1 for v in inbound.values() if not v)

    cache_dir = root / ".wiki-cache" / "parsed"
    cache_files = [f for f in cache_dir.glob("*") if f.is_file()] if cache_dir.is_dir() else []
    files = corpus_module().stored_count(root)

    imports = sorted((root / ".wiki-cache" / "imports").glob("import-*.json"))
    last_import = None
    if imports:
        try:
            data = json.loads(imports[-1].read_text(encoding="utf-8"))
        except ValueError:
            data = {}
        last_import = data

    log_lines = [
        line.strip()[4:] for line in (root / "log.md").read_text(encoding="utf-8", errors="replace").splitlines()
        if line.startswith("## [") and "YYYY-MM-DD" not in line
    ][-6:]

    def esc(value: str) -> str:
        return html.escape(str(value), quote=True)

    concept_rows = []
    concept_data = []
    for concept in sorted(concepts, key=lambda p: p.title.lower()):
        count = concept.text.count("- [[sources/")
        summary = first_summary(concept.body)
        concept_data.append(
            {"title": concept.title, "count": count, "summary": summary,
             "page": file_url(str(concept.path))}
        )
        concept_rows.append(
            f'<a class="card" href="{esc(file_url(str(concept.path)))}">'
            f'<span class="count">{count}</span>'
            f'<span class="ctitle">{esc(concept.title)}</span>'
            f'<span class="csum">{esc(summary)}</span></a>'
        )

    source_rows = []
    source_data = []
    for source in sorted(sources, key=lambda p: p.title.lower()):
        match = re.search(r"\*\*Dokument:\*\*\s*(.+)", source.body)
        doc = match.group(1).strip() if match else ""
        original = file_url(source.meta.get("raw") or "")
        page_url = file_url(str(source.path))
        source_data.append(
            {"title": source.title, "doc": doc, "tags": source.tags,
             "original": original, "page": page_url}
        )
        source_rows.append(
            "<tr>"
            f'<td><a href="{esc(page_url)}">{esc(source.title)}</a></td>'
            f"<td class=\"muted\">{esc(doc)}</td>"
            f'<td class="muted">{esc(", ".join(source.tags))}</td>'
            f'<td><a class="orig" href="{esc(original)}">Original</a></td>'
            "</tr>"
        )

    log_items = "".join(f"<li>{esc(line)}</li>" for line in log_lines)
    meta_refresh = (
        f'<meta http-equiv="refresh" content="{args.refresh}">'
        if args.refresh and args.refresh > 0
        else ""
    )
    import_line = "kein Import"
    if last_import:
        counts = last_import.get("counts", {})
        summary = ", ".join(f"{k}={v}" for k, v in counts.items())
        import_line = f"{esc(last_import.get('created', ''))} · {esc(last_import.get('source', ''))} · {esc(summary)}"

    overview = wiki_overview(root)
    wiki_rows = "".join(
        f"<tr><td>{'<b>' if row['current'] else ''}{esc(row['name'])}{'</b>' if row['current'] else ''}</td>"
        f"<td>{esc(SCOPE_LABEL.get(row['scope'], row['scope']))}</td>"
        f"<td>{esc(SEARCH_LABEL.get(row['search'], row['search']))}</td>"
        f"<td>{'ja' if row['in_search'] else 'nein'}"
        f"{'' if row['reachable'] else ' (nicht erreichbar)'}</td></tr>"
        for row in overview["wikis"]
    ) or '<tr><td colspan="4">noch keine Sammlung</td></tr>'

    document = f"""<!doctype html>
<html lang="de">
<head>
<meta charset="utf-8">
{meta_refresh}
<title>Wissen · {esc(root.name)}</title>
<style>
  :root {{ --ink:#123a54; --teal:#0f8b8d; --muted:#5c7f92; --line:#dbe8ef; --bg:#f4fafb; }}
  * {{ box-sizing: border-box; }}
  body {{ margin:0; font-family:'Segoe UI','Helvetica Neue',Arial,sans-serif; color:var(--ink); background:#fff; }}
  header {{ background:linear-gradient(120deg,#0d2f45,#123a54); color:#fff; padding:28px 34px; }}
  header h1 {{ margin:0 0 6px; font-size:26px; }}
  header p {{ margin:0; color:#b9d6e2; font-size:14px; }}
  .kpis {{ display:flex; gap:14px; padding:22px 34px; background:var(--bg); border-bottom:1px solid var(--line); flex-wrap:wrap; }}
  .kpi {{ background:#fff; border:1px solid var(--line); border-radius:12px; padding:12px 18px; min-width:130px; }}
  .kpi b {{ display:block; font-size:24px; }}
  .kpi span {{ color:var(--muted); font-size:12px; text-transform:uppercase; letter-spacing:.08em; }}
  main {{ padding:24px 34px 48px; }}
  h2 {{ font-size:18px; margin:26px 0 12px; }}
  .cards {{ display:grid; grid-template-columns:repeat(auto-fill,minmax(260px,1fr)); gap:12px; }}
  .card {{ display:flex; flex-direction:column; gap:4px; padding:14px 16px; border:1px solid var(--line); border-radius:12px; text-decoration:none; color:inherit; background:#fff; }}
  .card:hover {{ border-color:var(--teal); box-shadow:0 4px 14px rgba(15,139,141,.12); }}
  .count {{ color:var(--teal); font-weight:700; font-size:12px; }}
  .ctitle {{ font-weight:700; }}
  .csum {{ color:var(--muted); font-size:12.5px; line-height:1.35; }}
  table {{ width:100%; border-collapse:collapse; font-size:13.5px; }}
  th {{ text-align:left; color:var(--muted); font-size:11.5px; text-transform:uppercase; letter-spacing:.06em; border-bottom:1px solid var(--line); padding:8px 10px; }}
  td {{ padding:8px 10px; border-bottom:1px solid #edf4f7; vertical-align:top; }}
  td a {{ color:var(--ink); text-decoration:none; font-weight:600; }}
  td a:hover {{ color:var(--teal); }}
  .orig {{ color:var(--teal); font-weight:600; }}
  .muted {{ color:var(--muted); }}
  ul.log {{ margin:0; padding-left:18px; color:#33586c; font-size:13.5px; line-height:1.6; }}
  footer {{ color:var(--muted); font-size:12px; padding:0 34px 28px; }}
</style>
</head>
<body>
<header>
  <h1>Wissen</h1>
  <p>{esc((overview["current"] or {}).get("name") or root.name)}</p>
</header>
<section class="kpis">
  <div class="kpi"><b>{len(pages)}</b><span>Seiten</span></div>
  <div class="kpi"><b>{len(sources)}</b><span>Quellen</span></div>
  <div class="kpi"><b>{len(concepts)}</b><span>Themen</span></div>
  <div class="kpi"><b>{links}</b><span>Verweise</span></div>
  <div class="kpi"><b>{orphans}</b><span>Ohne Verweis</span></div>
  <div class="kpi"><b>{files}</b><span>Dateien</span></div>
</section>
<main>
  <h2>Letzter Import</h2>
  <p class="muted" style="margin:0 0 4px">{import_line}</p>

  <h2>Themen</h2>
  <div class="cards">{"".join(concept_rows)}</div>

  <h2>Wissen</h2>
  <table>
    <thead><tr><th>Name</th><th>Herkunft</th><th>Sichtbar</th><th>In jedem Chat</th></tr></thead>
    <tbody>{wiki_rows}</tbody>
  </table>

  <h2>Aktuelle Aktivitäten</h2>
  <ul class="log">{log_items or "<li>keine Einträge</li>"}</ul>

  <h2>Quellen ({len(sources)})</h2>
  <table>
    <thead><tr><th>Titel</th><th>Dokument</th><th>Tags</th><th></th></tr></thead>
    <tbody>{"".join(source_rows)}</tbody>
  </table>
</main>
<footer>Stand {esc(dt.datetime.now().strftime("%d.%m.%Y %H:%M"))}</footer>
</body>
</html>
"""
    out = Path(args.out).expanduser() if args.out else root / ".wiki-cache" / "dashboard.html"
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(document, encoding="utf-8")

    payload = {
        "generated": dt.datetime.now().isoformat(timespec="seconds"),
        "wiki": str(root),
        "name": (overview["current"] or {}).get("name"),
        "scope": (overview["current"] or {}).get("scope"),
        "search": (overview["current"] or {}).get("search"),
        "wikis": overview["wikis"],
        "ocr": overview["ocr"],
        "warnings": overview["warnings"],
        "kpis": {
            "pages": len(pages),
            "sources": len(sources),
            "concepts": len(concepts),
            "links": links,
            "orphans": orphans,
            "cache_files": len(cache_files),
            "files": files,
        },
        "import": last_import,
        "concepts": concept_data,
        "sources": source_data,
        "log": log_lines,
    }
    out.with_suffix(".json").write_text(
        json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    status(args, f"dashboard: {out}")
    print(out)
    return 0


def write_pages_index(root: Path, pages: list[Page] | None = None) -> int:
    """index.md: one line per page, grouped by type."""
    pages = collect_pages(root) if pages is None else pages
    groups = [("source", "Sources"), ("entity", "Entities"),
              ("concept", "Concepts"), ("synthesis", "Synthesis")]
    lines = [
        "# Index",
        "",
        "One line per page, `- [[path]] — summary`. The files of this collection are in files.md.",
        "",
    ]
    seen: set[str] = set()
    for page_type, heading in groups:
        items = [p for p in pages if p.type == page_type]
        if not items:
            continue
        lines.append(f"## {heading}")
        for page in sorted(items, key=lambda item: item.title.lower()):
            entry = f"- [[{page.rel}]] — {first_summary(page.body) or page.title}"
            if page.original_url:
                entry += f" — [Original]({page.original_url})"
            lines.append(entry)
            seen.add(page.rel)
        lines.append("")
    rest = [p for p in pages if p.rel not in seen]
    if rest:
        lines.append("## Other")
        for page in sorted(rest, key=lambda item: item.rel):
            lines.append(f"- [[{page.rel}]] — {first_summary(page.body) or page.title}")
        lines.append("")
    if not pages:
        lines.append("No pages yet.")
    if own_index(root / "index.md"):
        _write_text(root / "index.md", "\n".join(lines).rstrip() + "\n")
    return len(pages)


GENERATED_INDEX = ("# Index", "# Wiki Index", "# Corpus Index")  # what this script and its earlier versions wrote


def own_index(path: Path) -> bool:
    """index.md is missing or was written by this script: an index.md of the user stays as it is."""
    try:
        with path.open("r", encoding="utf-8", errors="replace") as handle:
            return handle.readline().strip() in GENERATED_INDEX
    except FileNotFoundError:
        return True
    except OSError:
        return False


def rebuild_all(root: Path) -> list[dict]:
    """files.md (file list), index.md (pages) and the stored counts `list` shows; returns the
    file list."""
    module = corpus_module()
    listing = module.rebuild(root)
    pages = collect_pages(root)
    write_pages_index(root, pages)
    write_counts(root, pages)
    return listing


def write_counts(root: Path, pages: list[Page] | None = None) -> None:
    pages = collect_pages(root) if pages is None else pages
    rows = file_rows(root, pages)
    with contextlib.suppress(OSError):
        corpus_module().write_json(counts_file(root), {
            "files": len(rows), "pages": len(pages), "counts": status_counts(rows),
            "summaries": corpus_module().load_marker(root)["summaries"]})


def counts_file(root: Path) -> Path:
    return root / ".wiki-cache" / "corpus" / "counts.json"


def stored_counts(root: Path) -> dict:
    """Files, pages and summary status as the last sync, source change or reindex left them;
    computed (pages read) only when there is nothing stored or pages were added or removed since."""
    pages = count_pages(root)
    try:
        data = json.loads(counts_file(root).read_text(encoding="utf-8"))
        if (isinstance(data, dict) and data.get("pages") == pages and isinstance(data.get("counts"), dict)
                and data.get("summaries") == corpus_module().load_marker(root)["summaries"]):
            return {"files": int(data.get("files") or 0), "pages": pages,
                    "counts": {key: int(data["counts"].get(key) or 0) for key in STATUSES}}
    except (OSError, ValueError, TypeError):
        pass
    rows = file_rows(root)
    return {"files": len(rows), "pages": pages, "counts": status_counts(rows)}


def cmd_reindex(args) -> int:
    root = find_wiki(args.wiki, "write")
    require_permission(root, "write")
    listing = rebuild_all(root)
    pages = count_pages(root)
    status(args, f"reindex: {pages} pages, {len(listing)} files")
    print(f"index rebuilt: {pages} pages, {len(listing)} files")
    return 0


ORIGINAL_RE = re.compile(r"^- \*\*Original:\*\*.*$", re.M)
TEXT_RE = re.compile(r"^- \*\*Text:\*\*.*\n?", re.M)
QUELLE_RE = re.compile(r"^- \*\*Quelle:\*\*.*$", re.M)


def cmd_relink(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "write")
    pages = collect_pages(root)
    sources = {page.slug: page for page in pages if page.type == "source"}
    urls: dict[str, str] = {}
    changed = 0
    versions = text_versions(root)

    for slug, page in sources.items():
        raw = (page.meta.get("raw") or "").strip()
        if not raw:
            continue
        url = file_url(raw)
        urls[slug] = url
        name = Path(raw.replace("\\", "/")).name
        line = f"- **Original:** [{name}]({url})"
        text = page.text
        if ORIGINAL_RE.search(text):
            new_text = ORIGINAL_RE.sub(line, text, count=1)
        elif QUELLE_RE.search(text):
            new_text = QUELLE_RE.sub(line, text, count=1)
        else:
            new_text = text.replace("\n## Where this fits", f"\n{line}\n\n## Where this fits", 1)
        # The text to read instead of the original (a PDF or Office file gives `read` nothing).
        version = text_version(versions, raw)
        if version and line in new_text:
            try:
                version = Path(version).relative_to(root).as_posix()
            except ValueError:
                pass
            new_text = TEXT_RE.sub("", new_text)
            new_text = new_text.replace(line, f"{line}\n- **Text:** `{version}`", 1)
        if new_text != text:
            page.path.write_text(new_text, encoding="utf-8")
            changed += 1

    for page in pages:
        if page.type != "concept":
            continue
        text = page.text

        def replace(match):
            slug = match.group(1)
            if slug in urls:
                return f"- [[sources/{slug}]] – [Original]({urls[slug]})"
            return match.group(0)

        new_text = re.sub(r"^- \[\[sources/([^\]|]+)\]\].*$", replace, text, flags=re.M)
        if new_text != text:
            page.path.write_text(new_text, encoding="utf-8")
            changed += 1

    status(args, f"relink: {len(urls)} sources, {changed} pages updated")
    print(f"relinked {len(urls)} sources ({changed} pages changed)")
    return 0


LOG_TEMPLATE = """# Log

Append-only. One entry per operation:

## [YYYY-MM-DD] ingest | <source title>
"""

PAGE_DIRS = ("sources", "entities", "concepts", "synthesis")


def knowledge_home() -> Path:
    """Where new collections are stored by default: ~/Wissen (override LLM_WIKI_HOME)."""
    override = os.environ.get("LLM_WIKI_HOME")
    return Path(override).expanduser() if override else Path.home() / "Wissen"


IGNORED_FILES = {".ds_store", "thumbs.db", "desktop.ini"}


def empty_folder(path: Path) -> bool:
    """Missing, or a folder with nothing in it but what the system leaves there."""
    try:
        with os.scandir(path) as entries:
            return not any(entry.name.lower() not in IGNORED_FILES for entry in entries)
    except FileNotFoundError:
        return True
    except OSError:
        return False


def real(path) -> Path:
    """The path as the file system resolves it (symlinks, /var -> /private/var, ~)."""
    path = Path(os.path.expandvars(str(path))).expanduser()
    try:
        return path.resolve()
    except OSError:
        return Path(os.path.abspath(path))


def storage_clash(root: Path, source) -> bool:
    """The storage location is the source, or the source lies inside the storage location (a
    collection would take in itself). A storage location inside a source is fine: it is left out."""
    storage, folder = real(root), real(source)
    return storage == folder or storage in folder.parents


def ensure_layout(root: Path, created: list[str], skipped: list[str], folders: bool = True) -> None:
    """collection.json, page folders, log.md, index.md and files.md; nothing of the user is
    overwritten (an index.md this script did not write stays). `folders=False`: no page folders
    and no .gitignore (a collection that lies in a folder of the user's)."""
    module = corpus_module()
    root.mkdir(parents=True, exist_ok=True)
    if not (root / module.MARKER).is_file():
        module.save_marker(root, module.load_marker(root))  # takes over corpus.json, if any
        created.append(module.MARKER)
    for name in PAGE_DIRS if folders else ():
        target = root / name
        if target.is_dir():
            skipped.append(name + "/")
        else:
            target.mkdir()
            created.append(name + "/")
    if (root / "log.md").exists():
        skipped.append("log.md")
    else:
        (root / "log.md").write_text(LOG_TEMPLATE, encoding="utf-8")
        created.append("log.md")
    gitignore = root / ".gitignore"
    if folders and not gitignore.exists():
        gitignore.write_text(".wiki-cache/\n", encoding="utf-8")
        created.append(".gitignore")
    fresh = [name for name in ("index.md", "files.md") if not (root / name).exists()]
    if (root / "index.md").exists() and not own_index(root / "index.md"):
        skipped.append("index.md")
    if fresh or (root / module.LEGACY_MARKER).is_file():
        rebuild_all(root)
        created += fresh


def cmd_init(args) -> int:
    if args.path:
        root = Path(args.path).expanduser()
    elif args.shared:
        root = shared_root()
    elif args.name:
        root = knowledge_home() / folder_name(args.name)
    else:
        root = Path.cwd() / "wiki"
    root = root.resolve()

    name = args.name
    if not name and args.shared:
        name = "shared"
    if not name and args.global_scope:
        name = "global"
    if name:
        if not valid_name(name):
            die(f"the name may contain {NAME_RULE}", reason="invalid_name")
        known = entry_root(load_registry(), name)
        if known is not None and known != root:
            die(f"a collection named '{name}' already exists ({known})", reason="exists")

    require_permission(None, "create")
    if is_wiki(root):
        require_permission(root, "write")
        for item in corpus_module().load_marker(root)["sources"]:
            if storage_clash(root, item["path"]):
                die(f"the storage location {root} is the source {item['path']} or holds it", reason="inside_source")
    elif not empty_folder(root):
        die(f"{root} is not empty and no collection; choose an empty folder", reason="not_empty")

    created: list[str] = []
    skipped: list[str] = []
    ensure_layout(root, created, skipped)
    legacy = root / corpus_module().LEGACY_MARKER
    if legacy.is_file():
        legacy.unlink()

    if args.shared:
        policy = policy_file(root)
        if not policy.exists():
            policy.write_text(
                json.dumps({"default": {"read": True, "write": True}, "users": {}},
                           ensure_ascii=False, indent=2) + "\n",
                encoding="utf-8",
            )
            created.append(".wiki-policy.json")

    registered = None
    if name:
        registry = load_registry()
        require_own_entry(registry, name)
        scope_value = "shared" if (args.shared or name == "shared") else "private"
        before = registry["wikis"].get(name) or {}
        registry["wikis"][name] = {**{k: v for k, v in before.items() if not k.startswith("_")},
                                   "path": str(root), "scope": scope_value,
                                   "search": args.search or before.get("search") if before else args.search or "always"}
        registry["wikis"][name].pop("kind", None)
        save_registry(registry)
        registered = {"name": name, "scope": scope_value}

    report = {"name": name or "", "path": str(root), "wiki": str(root), "kind": "collection",
              "created": created, "skipped": skipped, "registered": registered}
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(f"collection ready: {root}")
        if created:
            print("created: " + ", ".join(created))
        if skipped:
            print("kept:    " + ", ".join(skipped))
        if registered:
            print(f"registered as '{registered['name']}' ({registered['scope']})")
        print(f"next:    wiki.py source add --wiki {name or root} <folder or file>")
    return 0


def cmd_list(args) -> int:
    registry = load_registry()
    hidden = off_here(registry)
    entries = []
    for name, entry in sorted(registry["wikis"].items()):
        path = Path(os.path.expandvars(str(entry["path"]))).expanduser()
        exists = is_wiki(path)
        rights = effective_permissions(path, registry)["permissions"]
        stored = stored_counts(path) if exists and rights.get("read") else \
            {"files": 0, "pages": 0, "counts": status_counts([])}
        entries.append(
            {
                "name": name,
                "path": "" if name in hidden else str(path),
                "off_in_chat": name in hidden,
                "scope": entry.get("scope", "private"),
                "search": entry.get("search", "on-demand"),
                "description": entry.get("description", ""),
                "team": entry.get("team", ""),
                "managed": bool(entry.get("_managed")),
                "source": entry.get("_source", ""),
                "exists": exists,
                "kind": "collection",
                "files": stored["files"],
                "pages": stored["pages"],
                "counts": stored["counts"],
                "permissions": rights,
            }
        )

    private = None if hidden else registry.get("_private_file")  # the lists name the places too
    if args.json:
        print(json.dumps({"registry": "" if hidden else str(registry_file()),
                          "private_list": str(private) if private else None,
                          "wikis": entries,
                          "warnings": registry.get("_warnings", [])},
                         ensure_ascii=False, indent=2))
        return 0

    if not hidden:
        print(f"registry: {registry_file()}")
    if private:
        print(f"private:  {private}")
    print(f"  {'name':<16} {'scope':<8} {'visible':<10} {'read':<5} {'write':<5} {'files':>6} {'pages':>6}  path")
    if not entries:
        print("no collections registered yet")
    for row in entries:
        perms = row["permissions"]
        files = str(row["files"]) if row["exists"] else "-"
        pages = str(row["pages"]) if row["exists"] else "-"
        print(
            f"  {row['name']:<16} {row['scope']:<8} {row['search']:<10} "
            f"{'yes' if perms['read'] else 'no':<5} {'yes' if perms['write'] else 'no':<5} "
            f"{files:>6} {pages:>6}  {row['path'] or '(not on in this chat)'}"
        )
    print("visible:  always = in every chat, on-demand = only when chosen for a chat "
          "(or stored in the chat's folder)")
    import markitdown_convert as converter
    ocr = converter.ocr_settings()
    print("ocr:      " + (f"router, model {ocr.get('model') or '(missing)'}" if ocr["mode"] == "router"
                          else "reject (scanned PDFs and images are refused)"))
    for warning in registry.get("_warnings", []):
        print(f"warning:  {warning}")
    return 0


def cmd_which(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    if args.json:
        print(json.dumps({"wiki": str(root)}, ensure_ascii=False))
    else:
        print(root)
    return 0


def cmd_permissions(args) -> int:
    registry = load_registry()
    root = None
    if args.wiki:
        root = find_wiki(args.wiki)
    else:
        try:
            root = find_wiki(None)
        except SystemExit:
            root = None
    info = effective_permissions(root, registry)
    if args.json:
        print(json.dumps(info, ensure_ascii=False, indent=2))
        return 0
    print(f"user:   {info['user']}")
    print(f"wiki:   {info['wiki'] or 'none'}")
    for key, value in info["permissions"].items():
        sources = ", ".join(info["origin"].get(key, [])) or "default"
        print(f"  {key:<7} {'allowed' if value else 'DENIED':<8} ({sources})")
    if info["policy_file"]:
        state = "" if info["policy_exists"] else " (missing)"
        print(f"policy: {info['policy_file']}{state}")
    return 0


def cmd_guard(args) -> int:
    registry = load_registry()
    root = None
    if args.right != "create":
        root = find_wiki(args.wiki)
    elif args.wiki:
        candidate = Path(args.wiki).expanduser()
        root = candidate if candidate.is_dir() else None
    info = effective_permissions(root, registry)
    allowed = bool(info["permissions"].get(args.right))
    if args.json:
        print(json.dumps({"allowed": allowed, "right": args.right, **info},
                         ensure_ascii=False, indent=2))
    else:
        print(f"{args.right}: {'allowed' if allowed else 'denied'} "
              f"(user {info['user']}, wiki {info['wiki'] or '-'})")
    return 0 if allowed else 3


def cmd_grant(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "write")
    path = policy_file(root)
    data = load_policy(root) or {}
    data.setdefault("default", {})
    data.setdefault("users", {})
    if args.user in (None, "default"):
        target = data["default"]
        label = "default (all users)"
    else:
        target = data["users"].setdefault(args.user, {})
        label = f"user {args.user}"
    changes = {
        key: getattr(args, key)
        for key in ("read", "write")
        if getattr(args, key) is not None
    }
    if not changes:
        die("nothing to change: pass --read/--no-read and/or --write/--no-write")
    target.update(changes)
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    summary = ", ".join(f"{key}={'on' if value else 'off'}" for key, value in changes.items())
    print(f"updated {path} for {label}: {summary}")
    return 0


def cmd_register(args) -> int:
    path = Path(args.path).expanduser().resolve()
    if not is_wiki(path):
        die(f"not a collection: {path}", reason="unreachable")
    registry = load_registry()
    require_own_entry(registry, args.name)
    registry["wikis"][args.name] = {"path": str(path), "scope": args.scope}
    if args.search:
        registry["wikis"][args.name]["search"] = args.search
    target = save_registry(registry)
    mode = registry["wikis"][args.name].get("search") or "on-demand"
    print(f"registered '{args.name}' -> {path} ({args.scope}, search {mode}) in {target}")
    return 0


def one_line(text: str) -> str:
    return " ".join(str(text).split())[:DESCRIPTION_MAX]


def set_central_description(entry: dict, name: str, text: str) -> None:
    """The head writes a central collection's description into its list (the file on the share)."""
    source = Path(entry["_source"])
    with file_lock(source.with_name(source.name + ".lock")):
        data = json.loads(source.read_text(encoding="utf-8"))
        item = ((data.get("wikis") or {}).get(name))
        if not isinstance(item, dict):
            die(f"'{name}' is no longer in {source}", reason="unknown")
        if one_line(text):
            item["description"] = one_line(text)
        else:
            item.pop("description", None)
        _write_json(source, data)


def cmd_config(args) -> int:
    registry = load_registry()
    changes = {
        key: getattr(args, key)
        for key in PERMISSIONS
        if getattr(args, key) is not None
    }
    if not changes and not args.search and args.description is None:
        die(
            "nothing to change: pass --read/--no-read, --write/--no-write, "
            "--create/--no-create or --wiki NAME --search always|on-demand|--description TEXT"
        )
    if (args.search or args.description is not None) and not args.wiki:
        die("--search and --description need --wiki NAME")

    if args.wiki:
        if args.wiki not in registry["wikis"]:
            die(f"unknown wiki '{args.wiki}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}",
                reason="unknown")
        entry = registry["wikis"][args.wiki]
        if entry.get("_managed") and args.description is not None and not changes and not args.search:
            require_own_entry(registry, args.wiki, head=True)
            set_central_description(entry, args.wiki, args.description)
            print(f"updated {entry['_source']}: wiki '{args.wiki}': description")
            return 0
        require_own_entry(registry, args.wiki)
        label = f"wiki '{args.wiki}'"
        if args.search:
            registry["wikis"][args.wiki]["search"] = args.search
        if args.description is not None:
            # One line, what the collection is for – shown under its name wherever it is chosen.
            text = one_line(args.description)
            if text:
                registry["wikis"][args.wiki]["description"] = text
            else:
                registry["wikis"][args.wiki].pop("description", None)
        target = registry["wikis"][args.wiki].setdefault("permissions", {}) if changes else {}
    else:
        target = registry.setdefault("permissions", {})
        label = "all wikis (general)"
        denied = [
            key for key, value in changes.items()
            if value and (registry.get("_main") or {}).get("permissions", {}).get(key) is False
            and registry.get("_private_file") is not None
        ]
        if denied:
            die(f"'{', '.join(denied)}' is switched off centrally in {registry_file()}", 3, "no_permission")

    if not isinstance(target, dict):
        die("registry entry has a malformed permissions block")
    target.update(changes)

    written = save_registry(registry)
    parts = [f"{key}={'on' if value else 'off'}" for key, value in changes.items()]
    if args.search:
        parts.append(f"search={args.search}")
    if args.description is not None:
        parts.append("description")
    print(f"updated {written}: {label}: {', '.join(parts)}")
    return 0


# What users type, e.g. "Projekt Kreditprozess" or "Prüfung 2026": letters (any script), digits,
# spaces, '.', '_' and '-'; never a path character, a comma (lists of names) or a trailing dot/space.
NAME_RE = re.compile(r"^[^\W_][\w .-]{0,63}$")
NAME_RULE = "letters, digits, spaces, '.', '_' and '-', starting with a letter or digit"
# A collection's description: one line, at most this many characters.
DESCRIPTION_MAX = 200


def valid_name(name: str) -> bool:
    return bool(NAME_RE.match(name or "")) and not name.endswith((" ", "."))


def folder_name(name: str) -> str:
    """A folder name for a collection name that holds on Windows too."""
    return INVALID_PATH_CHARS.sub("_", name).strip(" .") or "_"


def _replace_root(value, old: str, new: str):
    """Rewrite absolute paths below the old wiki folder (cache index, manifests)."""
    if isinstance(value, str):
        if value == old:
            return new
        for separator in ("/", "\\"):
            if value.startswith(old + separator):
                return new + value[len(old):]
        return value
    if isinstance(value, list):
        return [_replace_root(item, old, new) for item in value]
    if isinstance(value, dict):
        return {key: _replace_root(item, old, new) for key, item in value.items()}
    return value


def move_wiki_folder(old_root: Path, new_root: Path) -> list[str]:
    """Rename the folder and repair the paths the cache keeps inside it."""
    if new_root.exists():
        die(f"target folder already exists: {new_root}", reason="exists")
    if old_root.parent != new_root.parent:
        die("the folder can only be renamed in place; give a name, not another location")
    try:
        os.rename(old_root, new_root)
    except OSError as exc:
        die(f"cannot rename {old_root} -> {new_root}: {exc} "
            "(close programs that have files of the wiki open and try again)")
    notes: list[str] = []
    imports = new_root / ".wiki-cache" / "imports"
    fixed = 0
    if imports.is_dir():
        for file in imports.glob("*.json"):
            try:
                data = json.loads(file.read_text(encoding="utf-8"))
                updated = _replace_root(data, str(old_root), str(new_root))
                if updated != data:
                    file.write_text(json.dumps(updated, ensure_ascii=False, indent=2), encoding="utf-8")
                    fixed += 1
            except (OSError, ValueError):
                notes.append(f"could not update {file}; re-run the import if conversions are missing")
    if fixed:
        notes.append(f"updated paths in {fixed} cache file(s)")
    for name in ("dashboard.json", "dashboard.html"):
        (new_root / ".wiki-cache" / name).unlink(missing_ok=True)
    return notes


def rename_in_chats(old: str, new: str) -> None:
    """Chats that chose the collection keep it under its new name."""
    with contextlib.suppress(OSError):
        for file in chats_dir().glob("*.json"):
            with contextlib.suppress(OSError, ValueError):
                data = json.loads(file.read_text(encoding="utf-8"))
                if isinstance(data, dict) and old in (data.get("selected") or []):
                    data["selected"] = [new if name == old else name for name in data["selected"]]
                    _write_json(file, data)


def cmd_rename(args) -> int:
    """Rename a wiki: its list entry and, unless told otherwise, its folder."""
    old, new = args.old, args.new
    if not valid_name(new):
        die(f"the new name may contain {NAME_RULE}", reason="invalid_name")

    list_file = Path(args.list).expanduser().resolve() if args.list else None
    if list_file is not None:
        # Maintainer path: work on one list file directly (global or team list).
        try:
            listing = json.loads(list_file.read_text(encoding="utf-8"))
        except (OSError, ValueError) as exc:
            die(f"cannot read list {list_file}: {exc}")
        wikis = listing.get("wikis") if isinstance(listing, dict) else None
        if not isinstance(wikis, dict) or old not in wikis:
            die(f"'{old}' is not in {list_file}", reason="unknown")
        if new in wikis:
            die(f"'{new}' already exists in {list_file}", reason="exists")
        entry = wikis[old]
        registry = None
    else:
        registry = load_registry()
        if old not in registry["wikis"]:
            die(f"unknown wiki '{old}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}",
                reason="unknown")
        require_own_entry(registry, old)
        if new in registry["wikis"]:
            die(f"a collection named '{new}' already exists", reason="exists")
        entry = registry["wikis"][old]

    old_root = Path(os.path.expandvars(str(entry["path"]))).expanduser().resolve()
    # The folder follows the name when it carried the old name; a folder called
    # `wiki` inside a project stays, because the project is found through it.
    if args.keep_folder:
        folder = None
    elif args.folder:
        folder = args.folder
    elif old_root.name in (old, folder_name(old)):
        folder = folder_name(new)
    else:
        folder = None
    if folder is not None and (Path(folder).name != folder or folder != folder_name(folder)):
        die("--folder takes a plain folder name, not a path")
    new_root = old_root.parent / folder if folder else old_root

    notes: list[str] = []
    if new_root != old_root:
        if not is_wiki(old_root):
            die(f"the folder of '{old}' is not reachable: {old_root}", reason="unreachable")
        require_permission(old_root, "write", registry)
        notes += move_wiki_folder(old_root, new_root)

    if list_file is not None:
        updated = dict(entry)
        if new_root != old_root:
            updated["path"] = str(new_root)
        listing["wikis"] = {(new if key == old else key): (updated if key == old else value)
                            for key, value in wikis.items()}
        _write_json(list_file, listing)
        written = list_file
        notes.append("users get the new name when the list is rolled out; a project "
                     f"config naming '{old}' has to be changed by its owner")
    else:
        updated = dict(entry)
        if new_root != old_root:
            updated["path"] = str(new_root)
        registry["wikis"] = {(new if key == old else key): (updated if key == old else value)
                             for key, value in registry["wikis"].items()}
        written = save_registry(registry)
        rename_in_chats(old, new)
        if (updated.get("scope") or "private") != "private":
            notes.append("other users who registered this wiki by its old path have to register it again")

    project = find_project_wiki_config(Path.cwd())
    if project is not None and str(project[1].get("wiki") or "") == old:
        notes.append(f"project config {project[0]} still names '{old}'")

    report = {"old": old, "new": new, "folder_from": str(old_root), "folder_to": str(new_root),
              "folder_renamed": new_root != old_root, "written": str(written), "notes": notes}
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 0
    print(f"renamed '{old}' -> '{new}' in {written}")
    if new_root != old_root:
        print(f"folder:  {old_root} -> {new_root}")
    else:
        print(f"folder:  unchanged ({old_root})"
              + ("" if args.keep_folder else f"; rename it too with --folder {new}"))
    for note in notes:
        print(f"note:    {note}")
    return 0


def cmd_unregister(args) -> int:
    registry = load_registry()
    if args.name not in registry["wikis"]:
        die(f"unknown collection '{args.name}'", reason="unknown")
    require_own_entry(registry, args.name)
    released = None
    if not getattr(args, "keep_pii", False):
        # What this wiki or corpus announced to the PII vault service is let go with it;
        # only by someone who may write there, like the announcing itself.
        try:
            root = Path(registry["wikis"][args.name]["path"]).expanduser().resolve()
            if is_wiki(root) and (root / ".wiki-cache" / "pii" / "state.json").is_file() \
                    and effective_permissions(root, registry)["permissions"].get("write"):
                released = corpus_module().pii_release(root)
        except Exception as exc:  # noqa: BLE001 - never a reason to keep the entry
            released = {"status": "failed", "error": str(exc)[:200]}
    del registry["wikis"][args.name]
    save_registry(registry)
    print(f"unregistered '{args.name}'")
    if released and released.get("status") != "not configured":
        print(f"pii: {released.get('status')}"
              + (f", released {released['released']}" if "released" in released else "")
              + (f" ({released['error']})" if released.get("error") else ""))
    return 0


def cmd_sync(args) -> int:
    """Brings a collection up to date with its sources (new, changed, removed files, filters)
    and tells the PII vault service what is there to read. Done by those who may write;
    everybody else reads what they left."""
    registry = load_registry()
    root = find_wiki(args.wiki)
    require_permission(root, "read", registry)
    report: dict = {"wiki": str(root), "kind": "collection", "synced": False}

    def finish(code: int = 0) -> int:
        if args.json:
            print(json.dumps(report, ensure_ascii=False, indent=2))
        return code

    if not effective_permissions(root, registry)["permissions"].get("write"):
        report["reason"] = "no write permission"
        if not args.json:
            print(f"wiki:      {root}")
            print("sync:      not done – you read here; it is kept up to date by those who may write")
        return finish()
    module = corpus_module()

    if args.release:
        report["pii"] = module.pii_release(root)
        if not args.json:
            print(f"pii:       {report['pii'].get('status')}, released {report['pii'].get('released', 0)}")
        return finish()

    if not args.json:
        print(f"wiki:      {root}")
    dropped: list[Path] = []
    if args.drop:  # earlier form of `source remove`
        target = Path(os.path.abspath(Path(args.drop).expanduser()))
        if not module.drop_source(root, target):
            known = ", ".join(item["path"] for item in module.load_marker(root)["sources"]) or "none"
            die(f"not a source of this collection: {target}. Sources: {known}", reason="not_source")
        dropped.append(target)
    report["sources"] = []
    reachable: list[Path] = []
    offline: list[Path] = []
    kept: set[str] = set()
    for item in module.load_marker(root)["sources"]:
        source = Path(item["path"])
        try:
            # A single file counts as looked at when its folder is there: it may be gone.
            # A folder that is missing counts as offline, never as emptied.
            found = retry_io(lambda: source.parent.is_dir() if item.get("file") else source.is_dir(), attempts=2)
        except OSError:
            found = False
        row = {"path": str(source), "reachable": bool(found)}
        report["sources"].append(row)
        if not found:
            offline.append(source)
            if not args.json:
                print(f"source:    {source}  not reachable – its files stay as they are")
            continue
        reachable.append(source)
        if not source.exists():
            continue
        options = argparse.Namespace(limit=0, dry_run=False, verbose=args.verbose)
        manifest = run_import(options, root, source, sync=True, spec=item)
        kept |= manifest.pop("_kept")
        row.update(counts=manifest["counts"], skipped=manifest["skipped"], hashed=manifest["hashed"],
                   files=len(manifest["files"]))
        if not args.json:
            counts = manifest["counts"]
            print(f"source:    {source}  files={len(manifest['files'])} new={counts['new']} "
                  f"already={counts['already']} duplicate={counts['duplicate']} errors={counts['errors']}")
    removed = module.prune(root, reachable, dropped, kept=kept, protected=offline,
                           protect=lambda original: original in kept)
    mark_synced(root)
    listing = rebuild_all(root)
    report.update(removed=removed, files=len(listing), unreadable=len(module.unreadable(root)))
    added = sum(row.get("counts", {}).get(key, 0) for row in report["sources"] for key in ("new", "duplicate"))
    if added or removed:
        log_line(root, f"sync | {added} new or changed, {len(removed)} removed, {len(listing)} files")
    if not args.json:
        if removed:
            print(f"removed:   {len(removed)} (gone or no longer taken in)")
        print(f"files:     {len(listing)} to read"
              + (f", {report['unreadable']} gave no text (`wiki.py files --unreadable`)" if report["unreadable"] else ""))
        if not report["sources"]:
            print("sources:   none yet – add one with `wiki.py source add --wiki <name> <folder>`")
    report["synced"] = True
    if not args.no_pii:
        report["pii"] = pii_prepare(root, args)
        if not args.json:
            print(f"pii:       {pii_line(report['pii'])}")
    return finish()


def cmd_files(args) -> int:
    """The files of a collection with the text to read and their summary status."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    module = corpus_module()
    if args.unreadable:
        rows = module.unreadable(root)
        if args.json:
            print(json.dumps(rows, ensure_ascii=False, indent=2))
            return 0
        for row in rows:
            print(f"{row['original']}\n      {row['error'].splitlines()[0][:160] if row['error'] else ''}")
        print(f"{len(rows)} files gave no text" if rows else "every file gave a text")
        return 0
    rows = file_rows(root)
    counts = status_counts(rows)
    rows.sort(key=lambda row: row["modified"], reverse=True)
    rows.sort(key=lambda row: ORDER[row["status"]])
    if args.status:
        rows = [row for row in rows if row["status"] == args.status]
    if args.query:
        terms = corpus_module().tokens(args.query)
        rows = [row for row in rows
                if all(term in f"{row['name']} {row['title']} {row['folder']}".lower() for term in terms)]
    total = len(rows)
    offset = max(0, args.offset)
    page = rows[offset:offset + args.limit] if args.limit > 0 else rows[offset:]
    if args.json:
        print(json.dumps({"wiki": str(root), "total": total, "offset": offset, "counts": counts, "files": page},
                         ensure_ascii=False, indent=2))
        return 0
    for number, row in enumerate(page, offset + 1):
        title = "" if row["title"] == Path(row["name"]).stem or not row["title"] else f" — {row['title']}"
        print(f"{number:4}. {row['name']}{title}  [{row['status']}]")
        print(f"      Text:     {row['text']}")
        if row["text"] != row["original"]:
            print(f"      Original: {row['original']}")
        if row["page"]:
            print(f"      Page:     {row['page']}")
        print(f"      {row['folder']}, {format_size(row['bytes'])}, {row['modified'][:10]}")
    shown = offset + len(page)
    print(f"{total} files" + (f"; shown {offset + 1}–{shown}, next: --offset {shown}" if shown < total else ""))
    return 0


def cmd_sources(args) -> int:
    """The sources of a collection with their filters, counts and reachability."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    rows = corpus_module().source_folders(root)
    if args.json:
        print(json.dumps({"wiki": str(root), "sources": rows}, ensure_ascii=False, indent=2))
        return 0
    for row in rows:
        state = "" if row["reachable"] else "  (not reachable)"
        extra = f", {row['unreadable']} without text" if row["unreadable"] else ""
        filters = []
        if not row["recursive"]:
            filters.append("no subfolders")
        if row["exclude"]:
            filters.append("without " + ", ".join(Path(folder).name for folder in row["exclude"]))
        if row["types"]["mode"] != "all":
            filters.append(f"{row['types']['mode']} {','.join(row['types']['kinds'])}")
        print(f"{row['path']}: {row['files']} files{extra}{state}" + (f" [{'; '.join(filters)}]" if filters else ""))
    if not rows:
        print("no sources yet")
    return 0


def cmd_summaries(args) -> int:
    """Which file kinds and which single files get a summary page."""
    root = find_wiki(args.wiki, "write" if (args.kinds is not None or args.pick or args.unpick) else "read")
    module = corpus_module()
    marker = module.load_marker(root)
    wanted = marker["summaries"]
    if args.kinds is not None or args.pick or args.unpick:
        require_permission(root, "write")
        if args.kinds is not None:
            wanted["kinds"] = parse_kinds(args.kinds)
        files = list(wanted["files"])
        if args.pick:
            # Only files of this collection can be picked.
            known = {norm_path(row["original"]): row["original"] for row in file_rows(root, collect_pages(root))}
            for file in args.pick:
                path = known.get(norm_path(os.path.abspath(Path(file).expanduser())))
                if path is None:
                    die(f"not a file of this collection: {file}", 2, "not_source")
                if norm_path(path) not in {norm_path(item) for item in files}:
                    files.append(path)
        gone = {norm_path(os.path.abspath(Path(file).expanduser())) for file in args.unpick or []}
        wanted["files"] = [item for item in files if norm_path(item) not in gone]
        module.save_marker(root, marker)
        write_counts(root)
    else:
        require_permission(root, "read")
    if args.json:
        print(json.dumps({"wiki": str(root), "kinds": wanted["kinds"], "files": wanted["files"]},
                         ensure_ascii=False, indent=2))
    else:
        print(f"kinds:  {', '.join(wanted['kinds']) or 'none'}")
        for file in wanted["files"]:
            print(f"file:   {file}")
        print("`wiki.py pending` lists what is to be summarised")
    return 0


def cmd_summary(args) -> int:
    """The summary page of one file, with its status."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    pages = collect_pages(root)
    wanted = norm_path(args.file)
    row = next((row for row in file_rows(root, pages) if norm_path(row["original"]) == wanted), None)
    if row is None:
        die(f"not a file of this collection: {args.file}", 2, "not_source")
    page = next((page for page in pages if page.rel + ".md" == row["page"]), None) if row["page"] else None
    report = {"original": row["original"], "page": row["page"], "modified": row["modified"],
              "summarized": row["summarized"], "status": row["status"],
              "title": page.title if page else row["title"] or row["name"],
              "markdown": page.body.strip() + "\n" if page else "", "text": row["text"]}
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    elif page:
        print(f"# {report['title']}  [{row['status']}]\n\n{report['markdown']}")
    else:
        print(f"{row['name']}: no summary yet [{row['status']}]; Text: {row['text']}")
    return 0


def cmd_pending(args) -> int:
    """What is to be summarised: files whose page is older than the file (old), and files
    meant to get one that have none (miss)."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    rows = file_rows(root)
    counts = status_counts(rows)
    rows = [row for row in rows if row["status"] in ("old", "miss")]
    rows.sort(key=lambda row: row["modified"], reverse=True)
    rows.sort(key=lambda row: ORDER[row["status"]])
    if args.json:
        print(json.dumps({"wiki": str(root), "counts": counts, "files": rows}, ensure_ascii=False, indent=2))
        return 0
    for row in rows:
        print(f"[{row['status']}] {row['original']}\n      Text: {row['text']}"
              + (f"\n      Page: {row['page']}" if row["page"] else ""))
    print(f"{len(rows)} to summarise ({counts['old']} changed since their page, {counts['miss']} without page)"
          if rows else "nothing to summarise")
    return 0


# --------------------------------------------------------------------------
# migration


# What an earlier `init --corpus` left in `<folder>/.wiki`; a folder holding anything else is not moved.
GENERATED_LAYOUT = {"corpus.json", "collection.json", "index.md", "files.md", "log.md", ".wiki-cache", ".gitignore",
                    ".wiki-policy.json", "sources", "entities", "concepts", "synthesis", ".ds_store", "thumbs.db",
                    "desktop.ini"}


def movable_corpus(root: Path, sources: list[dict]) -> bool:
    """The generated `.wiki` folder strictly inside one of its sources, below the home folder, with
    nothing but the known layout in it. Anything else (a corpus in the user's own folder, on a share
    or another disk) is converted where it lies."""
    if root.name != ".wiki":
        return False
    home = real(Path.home())
    here = real(root)
    if here == home or home not in here.parents:
        return False
    if not any(real(item["path"]) != here and real(item["path"]) in here.parents
               for item in sources if not item.get("file")):
        return False
    try:
        with os.scandir(root) as entries:
            return all(entry.name.lower() in GENERATED_LAYOUT for entry in entries)
    except OSError:
        return False


def sources_from_imports(root: Path) -> list[dict]:
    """The sources of an earlier wiki, from the manifests of its imports: a folder as a source with
    subfolders, a file as a file; one inside another folder source is left out."""
    seen: dict[str, dict] = {}
    for manifest in sorted((root / ".wiki-cache" / "imports").glob("import-*.json")):
        with contextlib.suppress(OSError, ValueError):
            source = json.loads(manifest.read_text(encoding="utf-8")).get("source")
            if not source or norm_path(source) in seen:
                continue
            path = Path(source)
            try:
                is_file = path.is_file() if path.exists() else bool(path.suffix)
            except OSError:
                is_file = bool(path.suffix)
            seen[norm_path(source)] = corpus_module().normalize_source({"path": str(path), "file": is_file})
    specs = list(seen.values())
    folders = [Path(spec["path"]) for spec in specs if not spec["file"]]
    return [spec for spec in specs
            if not any(folder != Path(spec["path"]) and folder in Path(spec["path"]).parents for folder in folders)]


def migrate_one(name: str, entry: dict, registry: dict) -> dict | None:
    """Gives a collection its marker. Only the generated `.wiki` of an earlier corpus that lies
    inside one of its sources moves, to a storage location of its own under ~/Wissen; every other
    collection is converted where it lies. Original files are never moved or changed."""
    module = corpus_module()
    root = entry_root(registry, name)
    if root is None or not is_wiki(root) or (root / module.MARKER).is_file():
        return None
    if not effective_permissions(root, registry)["permissions"].get("write"):
        return {"name": name, "from": str(root), "to": str(root), "skipped": "no write permission"}
    legacy = (root / module.LEGACY_MARKER).is_file()
    marker = module.load_marker(root)
    if not legacy:
        # A wiki: its sources were not remembered; what was imported and has no page yet was
        # meant to get one.
        if not marker["sources"]:
            marker["sources"] = sources_from_imports(root)
        rows = file_rows(root)
        marker["summaries"]["files"] = [row["original"] for row in rows if not row["page"]]
    target = root
    if legacy and not entry.get("_managed") and movable_corpus(root, marker["sources"]):
        target = knowledge_home() / folder_name(name)
        number = 1
        while target.exists():
            number += 1
            target = knowledge_home() / f"{folder_name(name)}-{number}"
        target.parent.mkdir(parents=True, exist_ok=True)
        try:
            shutil.move(str(root), str(target))
        except OSError as exc:
            return {"name": name, "from": str(root), "to": str(root), "skipped": f"cannot move: {exc}"}
        imports = target / ".wiki-cache" / "imports"
        for file in imports.glob("*.json") if imports.is_dir() else []:
            with contextlib.suppress(OSError, ValueError):
                data = json.loads(file.read_text(encoding="utf-8"))
                updated = _replace_root(data, str(root), str(target))
                if updated != data:
                    file.write_text(json.dumps(updated, ensure_ascii=False, indent=2), encoding="utf-8")
        (target / ".wiki-cache" / "corpus" / "files.json").unlink(missing_ok=True)
    module.save_marker(target, marker)
    (target / module.LEGACY_MARKER).unlink(missing_ok=True)
    # A collection in a folder of the user's (or in one of its sources) gets no page folders there.
    own_folder = target != root or not legacy or not any(
        storage_clash(target, item["path"]) or real(item["path"]) in real(target).parents for item in marker["sources"])
    ensure_layout(target, [], [], folders=own_folder)
    rebuild_all(target)
    log_line(target, f"migrate | {root} -> {target}" if target != root else "migrate | collection.json")
    return {"name": name, "from": str(root), "to": str(target)}


def cmd_migrate(args) -> int:
    """Brings every collection of the lists into the one kind; running it again changes nothing."""
    lock = chats_dir().parent / "llm-wiki-migrate.lock"
    lock.parent.mkdir(parents=True, exist_ok=True)
    try:
        if lock.exists() and time.time() - lock.stat().st_mtime < 600:
            report = {"migrated": [], "busy": True}
            print(json.dumps(report) if args.json else "migrate: another run is busy")
            return 0
        lock.write_text(str(os.getpid()), encoding="utf-8")
    except OSError:
        pass
    try:
        registry = load_registry()
        migrated, skipped = [], []
        changed = False
        for name, entry in sorted(registry["wikis"].items()):
            try:
                result = migrate_one(name, entry, registry)
            except Exception as exc:  # noqa: BLE001 - one broken collection must not stop the rest
                result = {"name": name, "from": entry.get("path"), "to": entry.get("path"), "skipped": str(exc)[:200]}
            if result is None:
                continue
            if result.get("skipped"):
                skipped.append(result)
                continue
            migrated.append(result)
            if result["to"] != result["from"] and not entry.get("_managed"):
                registry["wikis"][name]["path"] = result["to"]
                changed = True
        for entry in registry["wikis"].values():
            if "kind" in entry and not entry.get("_managed"):
                entry.pop("kind")  # the earlier `corpus` / `wiki`: there is one kind now
                changed = True
        main = registry.get("_main") or {}
        user = registry.get("_user") or {}
        if changed or any(key in main or key in user for key in ("active", "default")):
            save_registry(registry)
    finally:
        with contextlib.suppress(OSError):
            lock.unlink()
    if args.json:
        print(json.dumps({"migrated": migrated, "skipped": skipped}, ensure_ascii=False, indent=2))
    else:
        for row in migrated:
            print(f"{row['name']}: " + (f"{row['from']} -> {row['to']}" if row["from"] != row["to"] else "marked"))
        for row in skipped:
            print(f"{row['name']}: not migrated ({row['skipped']})")
        if not migrated and not skipped:
            print("nothing to migrate")
    return 0


def add_source_switches(parser, defaults: bool) -> None:
    """The filters of a source; `source set` changes only what is given."""
    parser.add_argument("--recursive", action=argparse.BooleanOptionalAction, default=None,
                        help="include subfolders (default: yes)")
    parser.add_argument("--exclude", action="append", metavar="DIR", help="leave out this folder (repeatable)")
    if not defaults:
        parser.add_argument("--clear-exclude", dest="clear_exclude", action="store_true",
                            help="leave out no folder any more")
    parser.add_argument("--types", choices=["all", "only", "except"], help="which file kinds")
    parser.add_argument("--kinds", metavar="K,K", help=f"file kinds for --types: {','.join(FILE_KINDS)}")
    parser.add_argument("--max-size", dest="max_size", type=float, default=50.0 if defaults else None,
                        help="per file in MB, 0 = unlimited")


def main(argv: list[str] | None = None) -> int:
    global JSON_ERRORS
    configure_streams()
    argv = list(sys.argv[1:] if argv is None else argv)
    JSON_ERRORS = "--json" in argv  # before parsing: argument errors are answered as JSON too
    global NAMED
    NAMED = "--named" in argv  # for every command: the user named the collection (refuse_off)
    argv = [item for item in argv if item != "--named"]
    parser = Parser(description="Knowledge collections: files always, summary pages on request")
    sub = parser.add_subparsers(dest="command", required=True)

    def add(name: str, func, help_text: str, wiki: bool = True, json_out: bool = True, verbose: bool = False):
        command = sub.add_parser(name, help=help_text)
        if wiki:
            command.add_argument("--wiki", help="collection name or path")
        if json_out:
            command.add_argument("--json", action="store_true")
        if verbose:
            command.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
        command.set_defaults(func=func)
        return command

    p_init = add("init", cmd_init, "create a collection", wiki=False)
    p_init.add_argument("path", nargs="?", help="storage location (default: ~/Wissen/NAME)")
    p_init.add_argument("--name", help="name in the list")
    scope = p_init.add_mutually_exclusive_group()
    scope.add_argument("--shared", action="store_true", help="use the machine-wide root")
    scope.add_argument("--global", dest="global_scope", action="store_true", help="use ~/wiki")
    p_init.add_argument("--corpus", action="store_true", help=argparse.SUPPRESS)  # earlier kind; ignored
    p_init.add_argument("--search", type=search_mode, help="always (default) or on-demand")

    p_source = sub.add_parser("source", help="add, change or remove a source (folder or file)")
    source_sub = p_source.add_subparsers(dest="action", required=True)
    for action, help_text in (("add", "remember a source and take it in"),
                              ("set", "change the filters of a source, then take it in again"),
                              ("remove", "forget a source and its files")):
        command = source_sub.add_parser(action, help=help_text)
        command.add_argument("source", metavar="PATH")
        command.add_argument("--wiki")
        command.add_argument("--json", action="store_true")
        command.add_argument("--no-pii", dest="no_pii", action="store_true", help="do not announce texts to the PII vault")
        command.add_argument("-v", "--verbose", action="store_true", help="per-file progress on stderr")
        if action != "remove":
            add_source_switches(command, defaults=action == "add")
            command.add_argument("--dry-run", action="store_true", help=argparse.SUPPRESS)
            command.add_argument("--limit", type=int, default=0, help=argparse.SUPPRESS)
        command.set_defaults(func=cmd_source)

    for name in ("ingest", "import"):  # earlier names of `source add`
        p_ingest = add(name, cmd_import, "= source add", verbose=True)
        p_ingest.add_argument("source")
        p_ingest.add_argument("--dry-run", action="store_true", help="only report what would happen")
        p_ingest.add_argument("--in-place", action="store_true", help=argparse.SUPPRESS)
        p_ingest.add_argument("--limit", type=int, default=0, help="stop after N files")
        p_ingest.add_argument("--no-pii", dest="no_pii", action="store_true")
        add_source_switches(p_ingest, defaults=True)

    add("sources", cmd_sources, "the sources with filters, counts and reachability")

    p_sync = add("sync", cmd_sync, "take in what changed in all sources; announce texts to the PII vault", verbose=True)
    p_sync.add_argument("--no-pii", dest="no_pii", action="store_true")
    p_sync.add_argument("--release", action="store_true", help="only let go what was announced to the PII vault")
    p_sync.add_argument("--drop", metavar="SOURCE", help=argparse.SUPPRESS)  # earlier `source remove`

    p_files = add("files", cmd_files, "the files with the text to read and their summary status")
    p_files.add_argument("--status", choices=list(STATUSES))
    p_files.add_argument("--query", help="words in name, title or folder")
    p_files.add_argument("--limit", type=int, default=50)
    p_files.add_argument("--offset", type=int, default=0)
    p_files.add_argument("--unreadable", action="store_true", help="the files that gave no text, and why")

    p_summaries = add("summaries", cmd_summaries, "which file kinds and files get a summary page")
    p_summaries.add_argument("--kinds", metavar="K,K", help=f"{','.join(FILE_KINDS)}; '' or none = no kind")
    p_summaries.add_argument("--pick", action="append", metavar="FILE")
    p_summaries.add_argument("--unpick", action="append", metavar="FILE")

    p_summary = add("summary", cmd_summary, "the summary page of one file")
    p_summary.add_argument("--file", required=True, metavar="ORIGINAL")

    add("pending", cmd_pending, "files to summarise: changed since their page (old) or without one (miss)")

    p_chat = add("chat", cmd_chat, "the collections of a chat; change or reset its choice", wiki=False)
    p_chat.add_argument("--session", help="chat id (default: LLM_WIKI_SESSION)")
    p_chat.add_argument("--dir", help="the chat's folder (default: stored, LLM_WIKI_DIR or here)")
    p_chat.add_argument("--set", metavar="NAME")
    switch = p_chat.add_mutually_exclusive_group()
    switch.add_argument("--on", dest="on", action="store_true", default=None)
    switch.add_argument("--off", dest="on", action="store_false")
    p_chat.add_argument("--reset", action="store_true", help="back to the preset")
    p_chat.add_argument("--head", metavar="NAME", help=argparse.SUPPRESS)  # brain-setup only

    add("migrate", cmd_migrate, "bring earlier corpora and wikis into the one kind (idempotent)", wiki=False)

    for name, func, help_text in (("search", cmd_search, "files and pages for a query"),
                                  ("grep", cmd_grep, "a pattern inside the texts of the files")):
        command = add(name, func, help_text, wiki=False, verbose=True)
        command.add_argument("pattern" if name == "grep" else "query")
        target = command.add_mutually_exclusive_group()
        target.add_argument("--wiki", help="only this collection")
        target.add_argument("--all", action="store_true", help="every readable collection")
        command.add_argument("--on-demand", dest="on_demand", action="store_true",
                             help="also every on-demand collection")
        command.add_argument("--with", dest="with_wikis", action="append", metavar="NAME[,NAME]",
                             help="also these collections")
        if name == "search":
            command.add_argument("--limit", type=int, default=10)
            command.add_argument("--type", help="page type, or `file`")
        else:
            command.add_argument("--limit", type=int, default=20, help="max files in the result")
            command.add_argument("--max-hits", type=int, default=5, help="max lines per file")

    add("list", cmd_list, "all collections with visibility, rights and counts", wiki=False)
    add("which", cmd_which, "print the resolved collection")

    p_perms = add("permissions", cmd_permissions, "effective rights for this user")
    p_guard = add("guard", cmd_guard, "check a right; exit 3 when denied")
    p_guard.add_argument("--right", choices=list(PERMISSIONS), required=True)

    p_grant = add("grant", cmd_grant, "edit a collection's policy file", json_out=False)
    p_grant.add_argument("--user", help="user name (omit for all users)")
    p_grant.add_argument("--read", action=argparse.BooleanOptionalAction, default=None)
    p_grant.add_argument("--write", action=argparse.BooleanOptionalAction, default=None)

    p_config = add("config", cmd_config, "general or per-collection rights; visibility", json_out=False)
    p_config.add_argument("--search", type=search_mode, help="with --wiki: always or on-demand")
    p_config.add_argument("--description", help="with --wiki: one line what the collection is for (empty: none)")
    p_config.add_argument("--read", action=argparse.BooleanOptionalAction, default=None)
    p_config.add_argument("--write", action=argparse.BooleanOptionalAction, default=None)
    p_config.add_argument("--create", action=argparse.BooleanOptionalAction, default=None)

    p_reg = add("register", cmd_register, "add a collection to the own list", wiki=False, json_out=False)
    p_reg.add_argument("name")
    p_reg.add_argument("path")
    p_reg.add_argument("--scope", default="private", choices=["private", "shared"])
    p_reg.add_argument("--search", type=search_mode, help="always or on-demand (default)")

    p_rename = add("rename", cmd_rename, "rename a collection: list entry and folder", wiki=False)
    p_rename.add_argument("old")
    p_rename.add_argument("new")
    folder = p_rename.add_mutually_exclusive_group()
    folder.add_argument("--folder", metavar="NAME", help="rename the folder to NAME")
    folder.add_argument("--keep-folder", dest="keep_folder", action="store_true", help="rename the list entry only")
    p_rename.add_argument("--list", metavar="FILE", help="maintainers: rename inside this global or team list file")

    p_unreg = add("unregister", cmd_unregister, "remove a collection from the own list", wiki=False, json_out=False)
    p_unreg.add_argument("name")
    p_unreg.add_argument("--keep-pii", dest="keep_pii", action="store_true",
                         help="leave what was announced to the PII vault (others still use it)")

    p_lint = add("lint", cmd_lint, "check links, orphans, frontmatter, size", verbose=True)
    p_lint.add_argument("--max-items", type=int, default=30)
    add("stats", cmd_stats, "page and link statistics", verbose=True)
    add("reindex", cmd_reindex, "rebuild index.md (pages) and files.md (files)", json_out=False, verbose=True)
    p_status = add("status", cmd_status, "status, last import and recent activity")
    p_status.add_argument("--limit", type=int, default=6)
    p_dash = add("dashboard", cmd_dashboard, "render an HTML dashboard", json_out=False, verbose=True)
    p_dash.add_argument("--out", help="output path (default: <collection>/.wiki-cache/dashboard.html)")
    p_dash.add_argument("--refresh", type=int, default=30, help="auto-reload interval in seconds, 0 = off")
    add("relink", cmd_relink, "write the Original: and Text: lines of source pages", json_out=False, verbose=True)

    args = parser.parse_args(argv)
    JSON_ERRORS = bool(getattr(args, "json", False))
    for key in ("name", "wiki", "set", "old", "new"):
        value = getattr(args, key, None)
        if isinstance(value, str) and not (key == "wiki" and any(char in value for char in "/\\~")):
            setattr(args, key, nfc(value))
    if getattr(args, "with_wikis", None):
        args.with_wikis = [nfc(item) for item in args.with_wikis]
    if getattr(args, "global_scope", False) and not args.path:
        args.path = str(Path.home() / "wiki")
    try:
        return args.func(args)
    except (SystemExit, KeyboardInterrupt):
        raise
    except Exception as exc:  # noqa: BLE001 - with --json a surface gets an answer it can read
        if not JSON_ERRORS:
            raise
        die(f"unexpected error: {type(exc).__name__}: {exc}", 1)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
