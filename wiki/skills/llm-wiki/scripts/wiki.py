#!/usr/bin/env python3
"""Lightweight maintenance CLI for Markdown wikis (stdlib only).

Commands:
    init [path] [--name NAME] [--global|--shared] [--register]
    list                                  known wikis + current one
    which [--wiki NAME|PATH]              print the resolved wiki root
    register NAME PATH [--scope SCOPE]    add a wiki to the registry
    unregister NAME
    search <query> [--wiki NAME|PATH]
    lint [--wiki NAME|PATH]
    stats [--wiki NAME|PATH]

Resolution order: --wiki (name or path) > LLM_WIKI > nearest `wiki/` or
`.wiki/` from the current directory upwards > registry default > ~/wiki.

Registry: %USERPROFILE%\\.config\\opencode\\llm-wiki.json (override with
LLM_WIKI_REGISTRY). Shared default root: %PUBLIC%\\llm-wiki (override with
LLM_WIKI_SHARED).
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
from pathlib import Path
from urllib.parse import quote

EXCLUDED_NAMES = {"index.md", "log.md", "schema.md", "agents.md", "readme.md"}
EXCLUDED_DIRS = {".wiki-cache", ".git", "raw", "assets", "node_modules", ".obsidian"}
LINK_RE = re.compile(r"\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]")
FM_RE = re.compile(r"\A---\s*\n(.*?)\n---\s*(?:\n|$)", re.S)
TOKEN_RE = re.compile(r"[^\W_]+", re.UNICODE)
STALE_DAYS = 365
SOFT_LINES, HARD_LINES = 400, 800


def die(message: str, code: int = 2) -> None:
    print(f"wiki: {message}", file=sys.stderr)
    raise SystemExit(code)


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


SEARCH_MODES = ("always", "on-demand", "active")
MANAGED_SCOPES = ("global", "team")
PRIVATE_LIST = "llm-wiki.private.json"


def normalize_search(value, scope: str) -> str:
    """Search mode of a wiki; lists rolled out centrally default to `always`."""
    text = str(value or "").strip().lower().replace("_", "-")
    if text == "ondemand":
        text = "on-demand"
    if text in SEARCH_MODES:
        return text
    return "always" if scope in MANAGED_SCOPES else "active"


def _list_path(value: str, base: Path) -> Path:
    target = Path(os.path.expandvars(str(value))).expanduser()
    return target if target.is_absolute() else base / target


def load_registry() -> dict:
    """The user's view of all wikis.

    Without `sources` the registry file holds everything (one user, one file).
    With `sources` it only points at list files: lists with scope `global` or
    `team` are maintained centrally and read-only here, the `private` list is
    the user's own and also keeps `active`, `default` and personal rights.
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
        "default": main.get("default"),
        "active": main.get("active"),
        "permissions": dict(main.get("permissions") or {}),
        "wikis": {},
        "_main": main,
        "_user": {},
        "_private_file": None,
        "_warnings": [],
    }

    def add(name: str, entry, scope: str, source: Path, managed: bool) -> None:
        if not isinstance(entry, dict) or not entry.get("path"):
            return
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
            add(name, entry, scope, file, scope != "private")
        if file == private_file:
            registry["_user"] = data
    # Entries a single-file registry already had stay usable as private ones.
    for name, entry in (main.get("wikis") or {}).items():
        add(name, entry, "", path, False)

    user = registry["_user"]
    registry["_private_file"] = private_file
    registry["active"] = user["active"] if "active" in user else main.get("active")
    registry["default"] = user.get("default") or main.get("default")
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
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_suffix(".tmp")
    temp.write_text(text, encoding="utf-8")
    os.replace(temp, path)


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
    out["active"] = data.get("active")
    if data.get("default") and data.get("default") != main.get("default"):
        out["default"] = data["default"]
    else:
        out.pop("default", None)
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


def require_own_entry(registry: dict, name: str) -> None:
    entry = registry["wikis"].get(name) or {}
    if entry.get("_managed"):
        die(
            f"wiki '{name}' comes from the central list {entry.get('_source')} "
            f"(scope {entry.get('scope')}) and cannot be changed here.",
            3,
        )


def is_wiki(path: Path) -> bool:
    return path.is_dir() and (path / "index.md").is_file() and (path / "log.md").is_file()


def is_corpus(path: Path) -> bool:
    """A corpus is a wiki without written pages: the files of a folder, converted and listed."""
    return (path / "corpus.json").is_file()


def corpus_module():
    """corpus.py (file list, PII preparation); loaded only where it is needed."""
    here = str(Path(__file__).resolve().parent)
    if here not in sys.path:
        sys.path.insert(0, here)
    import corpus
    return corpus


def pii_prepare(root: Path, args) -> dict:
    """Announces the texts an agent reads from this wiki or corpus to the PII vault service.
    Never fails: without the service everything else works the same."""
    try:
        pages = [(page.rel + ".md", page.path) for page in collect_pages(root)]
        pages.append(("index.md", root / "index.md"))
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
                override = entry.get("permissions") or {}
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
            3,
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


def find_wiki(explicit: str | None) -> Path:
    registry = load_registry()

    if explicit:
        if looks_like_path(explicit):
            root = Path(explicit).expanduser().resolve()
            if not is_wiki(root):
                die(f"not a wiki (index.md + log.md missing): {root}")
            return root
        entry = registry["wikis"].get(explicit)
        if not entry:
            die(f"unknown wiki '{explicit}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}")
        return Path(entry["path"]).expanduser().resolve()

    env = os.environ.get("LLM_WIKI")
    if env:
        if looks_like_path(env):
            root = Path(env).expanduser().resolve()
            if not is_wiki(root):
                die(f"LLM_WIKI points at a non-wiki: {root}")
            return root
        entry = registry["wikis"].get(env)
        if not entry:
            die(f"LLM_WIKI names unknown wiki '{env}'")
        return Path(entry["path"]).expanduser().resolve()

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
                die(f"project config {source}: not a wiki: {root}")
            return root
        entry = registry["wikis"].get(str(value))
        if not entry:
            die(f"project config {source}: unknown wiki '{value}'")
        return Path(entry["path"]).expanduser().resolve()

    active = registry.get("active")
    if active:
        if looks_like_path(active):
            root = Path(active).expanduser().resolve()
        else:
            entry = registry["wikis"].get(active)
            root = Path(entry["path"]).expanduser().resolve() if entry else None
        if root and is_wiki(root):
            return root
        die(f"active wiki '{active}' is missing or unregistered; run `wiki.py use auto`")

    cwd = Path.cwd()
    home = Path.home().resolve()
    for base in [cwd, *cwd.parents]:
        if base == home and cwd != home:
            continue  # ~/wiki is the fallback below, not a catch-all for the whole home tree
        for name in ("wiki", ".wiki"):
            candidate = base / name
            if is_wiki(candidate):
                return candidate.resolve()
        if is_wiki(base):
            return base.resolve()

    default = registry.get("default")
    if default and default in registry["wikis"]:
        return Path(registry["wikis"][default]["path"]).expanduser().resolve()

    home_wiki = Path.home() / "wiki"
    if is_wiki(home_wiki):
        return home_wiki.resolve()

    known = ", ".join(sorted(registry["wikis"])) or "none"
    die(
        "no wiki found. Create one with `wiki.py init --global` or "
        f"`wiki.py init`, or pass --wiki NAME|PATH. Registered: {known}"
    )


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
    pages = []
    for path in sorted(root.rglob("*.md")):
        rel = path.relative_to(root)
        if rel.parts[0] in EXCLUDED_DIRS or any(p.startswith(".") for p in rel.parts[:-1]):
            continue
        if path.name.lower() in EXCLUDED_NAMES:
            continue
        pages.append(Page(root, path))
    return pages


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
    """Which wikis a search covers.

    --wiki X      only X
    --only-active only the active wiki (the behaviour before lists existed)
    default       the active wiki plus every wiki with search mode `always`
    --on-demand   additionally every wiki with search mode `on-demand`
    --with A,B    additionally the named wikis, whatever their mode
    --all         every readable wiki
    Unreadable or unreachable wikis are skipped, the active one is searched first.
    """
    registry = registry if registry is not None else load_registry()
    if getattr(args, "wiki", None):
        root = find_wiki(args.wiki)
        require_permission(root, "read", registry)
        return [("", root)]

    extra: set[str] = set()
    for chunk in getattr(args, "with_wikis", None) or []:
        extra.update(part.strip() for part in str(chunk).split(",") if part.strip())
    unknown = sorted(extra - set(registry["wikis"]))
    if unknown:
        die(f"unknown wiki in --with: {', '.join(unknown)}. Known: {', '.join(sorted(registry['wikis'])) or 'none'}")

    only_active = bool(getattr(args, "only_active", False))
    roots: list[tuple[str, Path]] = []
    seen: set[Path] = set()
    try:
        # Without lists a missing active wiki is the error; with them it is normal.
        with contextlib.redirect_stderr(io.StringIO()):
            active = find_wiki(None)
    except SystemExit:
        active = None
    if active is not None:
        if only_active:
            require_permission(active, "read", registry)
        if effective_permissions(active, registry)["permissions"].get("read"):
            roots.append((wiki_label(registry, active) or "(active)", active))
            seen.add(active)
        else:
            status(args, f"skip active wiki {active}: no read permission")

    if not only_active:
        for name, entry in sorted(registry["wikis"].items()):
            mode = entry.get("search") or "active"
            wanted = (
                getattr(args, "all", False)
                or name in extra
                or mode == "always"
                or (mode == "on-demand" and getattr(args, "on_demand", False))
            )
            if not wanted:
                continue
            try:
                target = Path(entry["path"]).expanduser().resolve()
            except OSError:
                status(args, f"skip {name}: path not reachable")
                continue
            if target in seen:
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
        die("no readable wiki to search. See `wiki.py list`.", 2)
    return roots


def scope_note(registry: dict, roots: list[tuple[str, Path]]) -> str:
    """One line that tells the reader what was searched and what else exists."""
    searched = {name for name, _ in roots}
    on_demand = sorted(
        name for name, entry in registry["wikis"].items()
        if entry.get("search") == "on-demand" and name not in searched
    )
    line = "searched: " + ", ".join(name or "(selected)" for name, _ in roots)
    if on_demand:
        line += " | on demand, not searched: " + ", ".join(on_demand) + " (add --on-demand or --with NAME)"
    return line


def cmd_search(args) -> int:
    registry = load_registry()
    roots = search_targets(args, registry)
    several = len(roots) > 1
    results: list[dict] = []
    files: list[dict] = []
    for name, root in roots:
        if is_corpus(root):
            # A corpus answers with files, found by name, folder, title and headings.
            if not args.type or args.type == "file":
                files.extend(corpus_module().search(root, args.query, args.limit, name if several else ""))
            continue
        results.extend(search_pages(root, args.query, args.limit, args.type, name if several else ""))
    if several:
        results.sort(key=lambda r: r["score"], reverse=True)
        results = results[: args.limit]
        files.sort(key=lambda r: (-r["score"], r["title"].lower()))
        files = files[: args.limit]
    for row in files:
        row["source"] = row["original"]
        row["original"] = file_url(row["source"])
    status(args, f"searched {len(roots)} wikis, {len(results)} pages, {len(files)} files")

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
            print(f"      {row['folder']}, {format_size(row['bytes'])}, {row['updated']}")
        if not results and not files:
            print("no matches")
        if several or any(entry.get("search") == "on-demand" for entry in registry["wikis"].values()):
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


def iter_source_files(base: Path):
    """Yield (path, rel, size, mtime_ns) via scandir attributes.

    Directory listings carry the file attributes on Windows, so this avoids
    extra stat calls that flake out on some SMB shares (WinError 59).
    """
    stack = [base]
    while stack:
        current = stack.pop()
        try:
            with os.scandir(current) as entries:
                for entry in entries:
                    try:
                        if entry.is_dir(follow_symlinks=False):
                            if entry.name.lower() in SKIP_DIRS or (
                                entry.name.startswith(".") and entry.name not in (".", "..")
                            ):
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


def run_import(args, root: Path, source: Path, sync: bool = False) -> dict:
    """Scans, converts and records the files of `source`; returns the manifest.

    `sync` is the repeated run over a source a corpus remembers: a file that gave no text
    before and has not changed is not tried again (unless the OCR setting changed), and a
    run that found nothing new leaves no manifest behind.
    """
    corpus = is_corpus(root)
    try:
        is_dir = source.is_dir()
    except OSError:
        is_dir = False
    if is_dir:
        base = source
        candidates = list(iter_source_files(source))
    elif source.suffix:
        base = source.parent
        candidates = [(source, Path(source.name), None, None)]
    else:
        die(f"source not found: {source}")

    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import markitdown_convert as converter
    ocr_mode = converter.ocr_settings()["mode"]
    # Versions the office-files skill keeps beside the originals (`.opencode/files`): one
    # version per original, so what is there is referred to and not converted again.
    shared = converter.shared_store()

    # Images are only taken in when OCR goes to a model (ocr.mode = router).
    convertible = converter.CONVERTIBLE | converter.ocr_image_sources()
    allowed = convertible | converter.TEXT_SOURCES | {".msg"}
    max_bytes = int(args.max_size * 1024 * 1024) if args.max_size > 0 else None
    raw_root = root / "raw"
    cache_dir = root / ".wiki-cache" / "parsed"
    converter_script = Path(__file__).resolve().parent / "markitdown_convert.py"
    mode = "in-place" if args.in_place else "copy"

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
    skipped = {"unsupported": 0, "too_large": 0, "lock_or_system": 0, "excluded_dir": 0}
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
        ) or (corpus and root in path.parents):  # a corpus never takes in itself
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

        if args.in_place:
            target = path
            if known and known.get("source") == str(path):
                state = "already"
            elif known:
                state = "duplicate"
            else:
                state = "new"
        else:
            target = raw_root / safe_relative(rel)
            state = "new"
            if target.exists():
                if target.is_file() and converter.file_sha256(target) == digest:
                    state = "already" if known else "duplicate"
                else:
                    hashed = target.with_name(f"{target.stem}.{digest[:8]}{target.suffix}")
                    if hashed.exists() and converter.file_sha256(hashed) == digest:
                        target = hashed
                        state = "duplicate"
                    else:
                        target = hashed
                        state = "renamed"

        entry = {
            "source": str(path),
            "raw": target.relative_to(root).as_posix() if not args.in_place else str(target),
            "mode": mode,
            "bytes": size,
            "sha256": digest,
            "status": state,
            "kind": "office-pdf" if ext in convertible else ("msg" if ext == ".msg" else "text"),
            "markdown": str(target) if ext in converter.TEXT_SOURCES else None,
        }

        if not args.dry_run:
            if not args.in_place and state == "new" and not target.exists():
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(path, target)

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
    }
    news = counts["new"] + counts["duplicate"] + counts["renamed"] + counts["errors"]
    if not args.dry_run:
        imports_dir.mkdir(parents=True, exist_ok=True)
        if news or not sync:
            manifest_path = imports_dir / f"import-{dt.datetime.now():%Y%m%d-%H%M%S}.json"
            number = 1
            while sync and manifest_path.exists():
                number += 1
                manifest_path = manifest_path.with_name(f"{manifest_path.stem.split('.')[0]}.{number}.json")
            manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            manifest["manifest"] = str(manifest_path)
        index_after = json.dumps(index, ensure_ascii=False, indent=2) + "\n"
        if index_after != index_before:
            _write_text(index_path, index_after)
    return manifest


def cmd_import(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "write")
    source = Path(args.source).expanduser()
    corpus = is_corpus(root)
    if corpus:
        # A corpus looks at its sources again later: it needs the whole path.
        source = Path(os.path.abspath(source))
    manifest = run_import(args, root, source)
    counts, skipped, entries = manifest["counts"], manifest["skipped"], manifest["files"]
    mode = manifest["mode"]
    manifest_path = manifest.get("manifest")

    if not args.dry_run:
        if corpus:
            module = corpus_module()
            module.add_source(root, source, mode, args.max_size)
            removed = module.prune(root, [source])
            listing = module.rebuild(root)
            manifest["corpus"] = {"files": len(listing), "unreadable": len(module.unreadable(root)),
                                  "removed": len(removed)}
            if counts["new"] + counts["duplicate"] + counts["renamed"] + len(removed):
                log_line(root, f"import | {source} ({len(entries)} files, {len(listing)} in the corpus)")
        if not getattr(args, "no_pii", False):
            manifest["pii"] = pii_prepare(root, args)

    if args.json:
        print(json.dumps(manifest, ensure_ascii=False, indent=2))
        return 1 if counts["errors"] and not corpus else 0

    print(f"source:    {source}")
    print(f"wiki:      {root}")
    print(f"mode:      {mode}" + (" (nothing copied)" if args.in_place else " (copied into raw/)"))
    print(f"files:     {len(entries)}  new={counts['new']} already={counts['already']} "
          f"duplicate={counts['duplicate']} renamed={counts['renamed']}")
    print(f"converted: {counts['converted']}  text={counts['text']}  errors={counts['errors']}"
          + (f"  ({counts['shared']} already had a Markdown version in .opencode/files)" if counts.get("shared") else ""))
    print("skipped:   " + ", ".join(f"{key}={value}" for key, value in skipped.items()))
    print(f"manifest:  {manifest_path}" if manifest_path else "dry run:   nothing converted or recorded")
    if manifest.get("corpus"):
        info = manifest["corpus"]
        print(f"corpus:    {info['files']} files to read"
              + (f", {info['unreadable']} gave no text (`wiki.py files --unreadable`)" if info["unreadable"] else "")
              + (f", {info['removed']} removed" if info["removed"] else ""))
        print("next:      nothing to write; `wiki.py search \"<words>\"` or `wiki.py files` lists what to read")
    if manifest.get("pii") and manifest["pii"].get("status") != "not configured":
        print(f"pii:       {pii_line(manifest['pii'])}")
    # In a corpus a file without text (a scan while OCR is off) is listed as such, not a failure.
    return 1 if counts["errors"] and not corpus else 0


def log_line(root: Path, text: str) -> None:
    """One line for log.md; a corpus keeps its log itself, because no agent writes there."""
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
        mode = entry.get("search") or "active"
        row = {
            "name": name,
            "scope": entry.get("scope", "private"),
            "search": mode,
            "managed": bool(entry.get("_managed")),
            "current": is_current,
            "reachable": reachable,
            "readable": readable,
            "in_search": reachable and readable and (is_current or mode == "always"),
            "path": str(path),
            "kind": "corpus" if reachable and is_corpus(path) else "wiki",
        }
        rows.append(row)
        if is_current:
            current = row
    if root is not None and current is None:
        # A wiki found by folder or project config that is in no list.
        current = {"name": "(unregistered)", "scope": "private", "search": "active", "managed": False,
                   "current": True, "reachable": True, "readable": True, "in_search": True, "path": str(root),
                   "kind": "corpus" if is_corpus(root) else "wiki"}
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
SEARCH_LABEL = {"always": "immer", "on-demand": "bei Bedarf", "active": "nur wenn aktiv"}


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
                   "wikis": overview["wikis"], "ocr": overview["ocr"],
                   "warnings": overview["warnings"]})
    report["kind"] = "corpus" if is_corpus(root) else "wiki"
    if report["kind"] == "corpus":
        module = corpus_module()
        report["files"] = len(module.listing(root))
        report["unreadable"] = len(module.unreadable(root))
        report["sources"] = module.load_marker(root)["sources"]

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 0

    print(f"wiki:    {root}")
    print(f"name:    {report['name']} (origin {report['scope']}, search {report['search']})")
    if report["kind"] == "corpus":
        print(f"kind:    corpus – {report['files']} files to read, {report['unreadable']} gave no text; "
              "no pages are written here")
        for item in report["sources"]:
            print(f"source:  {item.get('path')} ({item.get('mode')})")
    types = ", ".join(f"{k}={v}" for k, v in sorted(by_type.items()))
    print(f"pages:   {len(pages)}" + (f" ({types})" if types else ""))
    print(f"words:   {report['words']}")
    print(f"links:   {links} (orphans={orphans}, broken={broken})")
    print(f"cache:   {len(cache_files)} converted files, {cache_bytes / 1048576:.1f} MB")
    print(f"active:  {load_registry().get('active') or 'auto'}")
    print("wikis:   name / origin / search mode / covered by a plain search")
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
    ) or '<tr><td colspan="4">keine Wikis registriert</td></tr>'
    ocr_line = (f"über Modell {overview['ocr']['model'] or '(fehlt)'}" if overview["ocr"]["mode"] == "router"
                else "aus (Scans werden abgelehnt)")

    document = f"""<!doctype html>
<html lang="de">
<head>
<meta charset="utf-8">
{meta_refresh}
<title>Wiki-Dashboard · {esc(root.name)}</title>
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
  <h1>Wiki-Dashboard</h1>
  <p>{esc(str(root))} · aktiv: {esc(load_registry().get("active") or "auto")} · Stand {esc(dt.datetime.now().strftime("%d.%m.%Y %H:%M"))}</p>
</header>
<section class="kpis">
  <div class="kpi"><b>{len(pages)}</b><span>Seiten</span></div>
  <div class="kpi"><b>{len(sources)}</b><span>Quellen</span></div>
  <div class="kpi"><b>{len(concepts)}</b><span>Concepts</span></div>
  <div class="kpi"><b>{links}</b><span>Links</span></div>
  <div class="kpi"><b>{orphans}</b><span>Waisen</span></div>
  <div class="kpi"><b>{len(cache_files)}</b><span>Cache-Dateien</span></div>
</section>
<main>
  <h2>Letzter Import</h2>
  <p class="muted" style="margin:0 0 4px">{import_line}</p>

  <h2>Themen</h2>
  <div class="cards">{"".join(concept_rows)}</div>

  <h2>Wikis</h2>
  <table>
    <thead><tr><th>Name</th><th>Herkunft</th><th>Suche</th><th>In der Suche</th></tr></thead>
    <tbody>{wiki_rows}</tbody>
  </table>
  <p class="muted" style="margin:6px 0 0">Texterkennung: {esc(ocr_line)}</p>

  <h2>Aktuelle Aktivitäten</h2>
  <ul class="log">{log_items or "<li>keine Einträge</li>"}</ul>

  <h2>Quellen ({len(sources)})</h2>
  <table>
    <thead><tr><th>Titel</th><th>Dokument</th><th>Tags</th><th></th></tr></thead>
    <tbody>{"".join(source_rows)}</tbody>
  </table>
</main>
<footer>Generiert von wiki.py · Auto-Reload alle {args.refresh}s · Originale liegen auf dem Share.</footer>
</body>
</html>
"""
    out = Path(args.out).expanduser() if args.out else root / ".wiki-cache" / "dashboard.html"
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(document, encoding="utf-8")

    payload = {
        "generated": dt.datetime.now().isoformat(timespec="seconds"),
        "wiki": str(root),
        "active": load_registry().get("active") or "auto",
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


def cmd_reindex(args) -> int:
    root = find_wiki(args.wiki)
    require_permission(root, "write")
    if is_corpus(root):
        listing = corpus_module().rebuild(root)
        status(args, f"reindex: {len(listing)} files")
        print(f"index rebuilt: {len(listing)} files")
        return 0
    pages = collect_pages(root)
    groups = [("source", "Sources"), ("entity", "Entities"),
              ("concept", "Concepts"), ("synthesis", "Synthesis")]
    lines = [
        "# Wiki Index",
        "",
        "Entry point: one line per page, `- [[path]] — summary`. Read this before grepping.",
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
    (root / "index.md").write_text("\n".join(lines).rstrip() + "\n", encoding="utf-8")
    status(args, f"reindex: {len(pages)} pages")
    print(f"index rebuilt: {len(pages)} pages")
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


INDEX_TEMPLATE = """# Wiki Index

Entry point: one line per page, `- [[path]] — summary`. Read this before grepping.

## Sources

## Entities

## Concepts

## Synthesis
"""

LOG_TEMPLATE = """# Wiki Log

Append-only. One entry per operation:

## [YYYY-MM-DD] ingest | <source title>
"""


def cmd_init(args) -> int:
    corpus = bool(getattr(args, "corpus", False))
    if args.path:
        root = Path(args.path).expanduser()
    elif args.shared:
        root = shared_root()
    else:
        # A corpus hides in `.wiki`: an import of the folder around it then leaves it out.
        root = Path.cwd() / (".wiki" if corpus else "wiki")
    root = root.resolve()

    require_permission(None, "create")
    if is_wiki(root):
        require_permission(root, "write")
        if corpus and not is_corpus(root):
            die(f"{root} is a wiki with pages; a corpus needs a folder of its own")
    corpus = corpus or is_corpus(root)

    root.mkdir(parents=True, exist_ok=True)
    created, skipped = [], []
    if corpus and not is_corpus(root):
        module = corpus_module()
        module.save_marker(root, {"kind": "corpus", "sources": []})
        created.append(module.MARKER)
        if not (root / "index.md").exists():
            module.rebuild(root)
            created.append("index.md")
    for name in () if corpus else ("sources", "entities", "concepts", "synthesis", "raw"):
        target = root / name
        if target.is_dir():
            skipped.append(name + "/")
        else:
            target.mkdir()
            created.append(name + "/")

    log_template = "# Corpus Log\n\nAppend-only. One entry per import or sync that changed something.\n" if corpus else LOG_TEMPLATE
    for name, template in (("index.md", INDEX_TEMPLATE), ("log.md", log_template)):
        target = root / name
        if name in created:
            continue
        if target.exists():
            skipped.append(name)
        else:
            target.write_text(template, encoding="utf-8")
            created.append(name)

    gitignore = root / ".gitignore"
    if not gitignore.exists():
        gitignore.write_text(".wiki-cache/\n", encoding="utf-8")
        created.append(".gitignore")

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
    name = args.name
    if not name and args.shared:
        name = "shared"
    if not name and args.global_scope:
        name = "global"
    if name:
        registry = load_registry()
        require_own_entry(registry, name)
        scope_value = "shared" if (args.shared or name == "shared") else "private"
        registry["wikis"][name] = {"path": str(root), "scope": scope_value}
        if corpus:
            registry["wikis"][name]["kind"] = "corpus"  # for display; the marker in the folder decides
        if getattr(args, "search", None):
            registry["wikis"][name]["search"] = args.search
        if not registry.get("default"):
            registry["default"] = name
        save_registry(registry)
        registered = {"name": name, "scope": scope_value}

    report = {"wiki": str(root), "created": created, "skipped": skipped, "registered": registered}
    if corpus:
        report["kind"] = "corpus"
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(f"{'corpus' if corpus else 'wiki'} ready: {root}")
        if created:
            print("created: " + ", ".join(created))
        if skipped:
            print("kept:    " + ", ".join(skipped))
        if registered:
            print(f"registered as '{registered['name']}' ({registered['scope']})")
        if corpus:
            print(f"next:    wiki.py import <folder> --wiki {registered['name'] if registered else root}")
        else:
            print(f"raw sources go to: {root / 'raw'}")
    return 0


def cmd_list(args) -> int:
    registry = load_registry()
    entries = []
    for name, entry in sorted(registry["wikis"].items()):
        path = Path(entry["path"]).expanduser()
        exists = is_wiki(path)
        rights = effective_permissions(path, registry)["permissions"]
        entries.append(
            {
                "name": name,
                "path": str(path),
                "scope": entry.get("scope", "private"),
                "search": entry.get("search", "active"),
                "managed": bool(entry.get("_managed")),
                "source": entry.get("_source", ""),
                "exists": exists,
                "kind": "corpus" if exists and is_corpus(path) else "wiki",
                "files": len(corpus_module().listing(path)) if exists and is_corpus(path) else 0,
                "pages": len(collect_pages(path)) if exists else 0,
                "default": name == registry.get("default"),
                "permissions": rights,
            }
        )

    current = None
    try:
        with contextlib.redirect_stderr(io.StringIO()):
            current = str(find_wiki(None))
    except SystemExit:
        current = None

    private = registry.get("_private_file")
    if args.json:
        print(json.dumps({"registry": str(registry_file()),
                          "private_list": str(private) if private else None,
                          "wikis": entries, "current": current,
                          "warnings": registry.get("_warnings", [])},
                         ensure_ascii=False, indent=2))
        return 0

    active = registry.get("active")
    print(f"registry: {registry_file()}")
    if private:
        print(f"private:  {private}")
    print(f"   {'name':<16} {'scope':<8} {'search':<10} {'read':<5} {'write':<5} {'create':<6} {'pages':>6}  "
          f"{'kind':<6}  path")
    if not entries:
        print("no wikis registered yet")
    for row in entries:
        perms = row["permissions"]
        flags = ("*" if row["default"] else " ") + (">" if row["name"] == active else " ")
        pages = str(row["files"] if row["kind"] == "corpus" else row["pages"]) if row["exists"] else "-"
        print(
            f" {flags} {row['name']:<16} {row['scope']:<8} {row['search']:<10} "
            f"{'yes' if perms['read'] else 'no':<5} {'yes' if perms['write'] else 'no':<5} "
            f"{'yes' if perms['create'] else 'no':<6} {pages:>6}  {row['kind']:<6}  {row['path']}"
        )
    print(f"active:   {active or 'auto'}")
    print(f"current:  {current or 'none'}")
    print("search:   always = in every search, on-demand = only with --on-demand/--with, "
          "active = only while it is the active wiki")
    if any(row["kind"] == "corpus" for row in entries):
        print("kind:     corpus = the files of a folder, listed (the count under `pages` is its files); "
              "a search answers with files to read")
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


def cmd_use(args) -> int:
    registry = load_registry()
    target = args.target
    if target is None:
        active = registry.get("active") or "auto"
        print(f"active wiki: {active}")
        try:
            print(f"resolved:    {find_wiki(None)}")
        except SystemExit:
            pass
        return 0

    if target.lower() in ("auto", "clear", "-"):
        registry["active"] = None
        save_registry(registry)
        print("active wiki: auto (explicit > LLM_WIKI > cwd > default > ~/wiki)")
        return 0

    if looks_like_path(target):
        path = Path(target).expanduser().resolve()
        if not is_wiki(path):
            die(f"not a wiki (index.md + log.md missing): {path}")
        name = next(
            (key for key, entry in registry["wikis"].items()
             if Path(entry["path"]).expanduser().resolve() == path),
            None,
        )
        registry["active"] = name or str(path)
    else:
        if target not in registry["wikis"]:
            die(f"unknown wiki '{target}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}")
        registry["active"] = target

    save_registry(registry)
    path = find_wiki(None)
    print(f"active wiki: {registry['active']} -> {path}")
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
        die(f"not a wiki (index.md + log.md missing): {path}")
    registry = load_registry()
    require_own_entry(registry, args.name)
    registry["wikis"][args.name] = {"path": str(path), "scope": args.scope}
    if args.search:
        registry["wikis"][args.name]["search"] = args.search
    if args.default or not registry.get("default"):
        registry["default"] = args.name
    target = save_registry(registry)
    mode = registry["wikis"][args.name].get("search") or "active"
    print(f"registered '{args.name}' -> {path} ({args.scope}, search {mode}) in {target}")
    return 0


def cmd_config(args) -> int:
    registry = load_registry()
    changes = {
        key: getattr(args, key)
        for key in PERMISSIONS
        if getattr(args, key) is not None
    }
    if not changes and not args.default and not args.search:
        die(
            "nothing to change: pass --read/--no-read, --write/--no-write, "
            "--create/--no-create, --default NAME or --wiki NAME --search MODE"
        )
    if args.search and not args.wiki:
        die("--search needs --wiki NAME")

    if args.wiki:
        if args.wiki not in registry["wikis"]:
            die(f"unknown wiki '{args.wiki}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}")
        require_own_entry(registry, args.wiki)
        label = f"wiki '{args.wiki}'"
        if args.search:
            registry["wikis"][args.wiki]["search"] = args.search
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
            die(f"'{', '.join(denied)}' is switched off centrally in {registry_file()}", 3)

    if not isinstance(target, dict):
        die("registry entry has a malformed permissions block")
    target.update(changes)

    if args.default:
        if args.default not in registry["wikis"]:
            die(f"unknown default wiki '{args.default}'")
        registry["default"] = args.default

    written = save_registry(registry)
    parts = [f"{key}={'on' if value else 'off'}" for key, value in changes.items()]
    if args.search:
        parts.append(f"search={args.search}")
    if args.default:
        parts.append(f"default={args.default}")
    print(f"updated {written}: {label}: {', '.join(parts)}")
    return 0


NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")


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
        die(f"target folder already exists: {new_root}")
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


def cmd_rename(args) -> int:
    """Rename a wiki: its list entry and, unless told otherwise, its folder."""
    old, new = args.old, args.new
    if not NAME_RE.match(new):
        die("the new name may contain letters, digits, '.', '_' and '-' and must start with a letter or digit")

    list_file = Path(args.list).expanduser().resolve() if args.list else None
    if list_file is not None:
        # Maintainer path: work on one list file directly (global or team list).
        try:
            listing = json.loads(list_file.read_text(encoding="utf-8"))
        except (OSError, ValueError) as exc:
            die(f"cannot read list {list_file}: {exc}")
        wikis = listing.get("wikis") if isinstance(listing, dict) else None
        if not isinstance(wikis, dict) or old not in wikis:
            die(f"'{old}' is not in {list_file}")
        if new in wikis:
            die(f"'{new}' already exists in {list_file}")
        entry = wikis[old]
        registry = None
    else:
        registry = load_registry()
        if old not in registry["wikis"]:
            die(f"unknown wiki '{old}'. Known: {', '.join(sorted(registry['wikis'])) or 'none'}")
        require_own_entry(registry, old)
        if new in registry["wikis"]:
            die(f"a wiki named '{new}' already exists")
        entry = registry["wikis"][old]

    old_root = Path(os.path.expandvars(str(entry["path"]))).expanduser().resolve()
    # The folder follows the name when it carried the old name; a folder called
    # `wiki` inside a project stays, because the project is found through it.
    if args.keep_folder:
        folder = None
    elif args.folder:
        folder = args.folder
    elif old_root.name == old:
        folder = new
    else:
        folder = None
    if folder is not None and (Path(folder).name != folder or not NAME_RE.match(folder)):
        die("--folder takes a plain folder name, not a path")
    new_root = old_root.parent / folder if folder else old_root

    notes: list[str] = []
    if new_root != old_root:
        if not is_wiki(old_root):
            die(f"the folder of '{old}' is not reachable: {old_root}")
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
        notes.append("users get the new name when the list is rolled out; an own `use` or project "
                     f"config naming '{old}' has to be changed by its owner")
    else:
        updated = dict(entry)
        if new_root != old_root:
            updated["path"] = str(new_root)
        registry["wikis"] = {(new if key == old else key): (updated if key == old else value)
                             for key, value in registry["wikis"].items()}
        if registry.get("default") == old:
            registry["default"] = new
        if registry.get("active") == old:
            registry["active"] = new
        elif registry.get("active") and new_root != old_root and str(registry["active"]) == str(old_root):
            registry["active"] = str(new_root)
        written = save_registry(registry)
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
        die(f"unknown wiki '{args.name}'")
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
    if registry.get("default") == args.name:
        registry["default"] = next(iter(registry["wikis"]), None)
    save_registry(registry)
    print(f"unregistered '{args.name}'")
    if released and released.get("status") != "not configured":
        print(f"pii: {released.get('status')}"
              + (f", released {released['released']}" if "released" in released else "")
              + (f" ({released['error']})" if released.get("error") else ""))
    return 0


def cmd_sync(args) -> int:
    """Brings a corpus up to date with its folders and tells the PII vault service what is
    there to read. For a wiki only the second part. Done by those who may write; everybody
    else reads what they left."""
    registry = load_registry()
    root = find_wiki(args.wiki)
    require_permission(root, "read", registry)
    corpus = is_corpus(root)
    report: dict = {"wiki": str(root), "kind": "corpus" if corpus else "wiki", "synced": False}

    def finish(code: int = 0) -> int:
        if args.json:
            print(json.dumps(report, ensure_ascii=False, indent=2))
        return code

    if not effective_permissions(root, registry)["permissions"].get("write"):
        report["reason"] = "no write permission"
        if not args.json:
            print(f"{report['kind']}:    {root}")
            print("sync:      not done – you read here; it is kept up to date by those who may write")
        return finish()
    module = corpus_module()

    if args.release:
        report["pii"] = module.pii_release(root)
        if not args.json:
            print(f"pii:       {report['pii'].get('status')}, released {report['pii'].get('released', 0)}")
        return finish()

    if not args.json:
        print(f"{report['kind']}:    {root}")
    if corpus:
        dropped: list[Path] = []
        if args.drop:
            target = Path(os.path.abspath(Path(args.drop).expanduser()))
            if not module.drop_source(root, target):
                known = ", ".join(str(item.get("path")) for item in module.load_marker(root)["sources"]) or "none"
                die(f"not a source of this corpus: {target}. Sources: {known}")
            dropped.append(target)
        report["sources"] = []
        reachable: list[Path] = []
        for item in module.load_marker(root)["sources"]:
            source = Path(str(item.get("path") or ""))
            try:
                # A single file counts as looked at when its folder is there: it may be gone.
                # A folder that is missing counts as offline, never as emptied.
                found = retry_io(lambda: source.parent.is_dir() if item.get("file") else source.is_dir(), attempts=2)
            except OSError:
                found = False
            row = {"path": str(source), "reachable": bool(found)}
            report["sources"].append(row)
            if not found:
                if not args.json:
                    print(f"source:    {source}  not reachable – its files stay as they are")
                continue
            reachable.append(source)
            if not source.exists():
                continue
            options = argparse.Namespace(
                limit=0, dry_run=False, in_place=item.get("mode") != "copy", verbose=args.verbose,
                max_size=float(item.get("max_size") or 50.0))
            manifest = run_import(options, root, source, sync=True)
            row.update(counts=manifest["counts"], skipped=manifest["skipped"], hashed=manifest["hashed"],
                       files=len(manifest["files"]))
            if not args.json:
                counts = manifest["counts"]
                print(f"source:    {source}  files={len(manifest['files'])} new={counts['new']} "
                      f"already={counts['already']} duplicate={counts['duplicate']} errors={counts['errors']}")
        removed = module.prune(root, reachable, dropped)
        listing = module.rebuild(root)
        report.update(removed=removed, files=len(listing), unreadable=len(module.unreadable(root)))
        added = sum(row.get("counts", {}).get(key, 0) for row in report["sources"] for key in ("new", "duplicate", "renamed"))
        if added or removed:
            log_line(root, f"sync | {added} new or changed, {len(removed)} removed, {len(listing)} files")
        if not args.json:
            if removed:
                print(f"removed:   {len(removed)} (no longer in their folder)")
            print(f"files:     {len(listing)} to read"
                  + (f", {report['unreadable']} gave no text (`wiki.py files --unreadable`)" if report["unreadable"] else ""))
            if not report["sources"]:
                print("sources:   none yet – take a folder in with `wiki.py import <folder> --wiki <corpus>`")
    elif args.drop:
        die("--drop is for a corpus")
    report["synced"] = True
    if not args.no_pii:
        report["pii"] = pii_prepare(root, args)
        if not args.json:
            print(f"pii:       {pii_line(report['pii'])}")
    return finish()


def cmd_files(args) -> int:
    """The files of a corpus (or the files a wiki took in), with the text to read for each."""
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
    rows = module.listing(root)
    total = len(rows)
    offset = max(0, args.offset)
    page = rows[offset:offset + args.limit] if args.limit > 0 else rows[offset:]
    if args.json:
        print(json.dumps({"wiki": str(root), "total": total, "offset": offset, "files": page},
                         ensure_ascii=False, indent=2))
        return 0
    for number, row in enumerate(page, offset + 1):
        title = "" if row["title"] == Path(row["name"]).stem else f" — {row['title']}"
        print(f"{number:4}. {row['name']}{title}")
        print(f"      Text:     {row['text']}")
        if row["text"] != row["original"]:
            print(f"      Original: {row['original']}")
        print(f"      {row['folder']}, {format_size(row['bytes'])}, {row['modified']}")
    shown = offset + len(page)
    print(f"{total} files" + (f"; shown {offset + 1}–{shown}, next: --offset {shown}" if shown < total else ""))
    return 0


def cmd_sources(args) -> int:
    """The folders a corpus took in: how many files each gave, how many without text, and
    whether it can be reached just now."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    module = corpus_module()
    if not module.is_corpus(root):
        raise SystemExit(f"wiki: {root} is not a corpus")
    rows = module.source_folders(root)
    if args.json:
        print(json.dumps({"wiki": str(root), "sources": rows}, ensure_ascii=False, indent=2))
        return 0
    for row in rows:
        state = "" if row["reachable"] else "  (not reachable)"
        extra = f", {row['unreadable']} without text" if row["unreadable"] else ""
        print(f"{row['path']}: {row['files']} files{extra}{state}")
    if not rows:
        print("no folders taken in yet")
    return 0


def cmd_pending(args) -> int:
    """A wiki's imported files that no source page names yet (frontmatter `raw`): the work the
    agent still has to do after an import."""
    root = find_wiki(args.wiki)
    require_permission(root, "read")
    module = corpus_module()
    if module.is_corpus(root):
        raise SystemExit(f"wiki: {root} is a corpus; it has no pages")
    covered = set()
    for page in collect_pages(root):
        if page.type == "source":
            raw = str(page.meta.get("raw") or "").strip()
            if raw:
                covered.add(os.path.normcase(os.path.normpath(raw.replace("\\", "/"))))
    total, rows = 0, []
    for digest, entry in module.imports_index(root).items():
        if not isinstance(entry, dict):
            continue
        paths = [str(entry.get("raw") or "")] + list(module.entry_paths(entry))
        paths = [p for p in paths if p]
        if not paths:
            continue
        total += 1
        if any(os.path.normcase(os.path.normpath(p.replace("\\", "/"))) in covered for p in paths):
            continue
        source = str(entry.get("source") or paths[0])
        rows.append({
            "original": source,
            "name": Path(source.replace("\\", "/")).name,
            "folder": Path(source.replace("\\", "/")).parent.name,
            "text": str(entry.get("markdown") or ""),
            "imported": str(entry.get("imported") or ""),
            "error": str(entry.get("error") or ""),
            "reason": module.reason(str(entry.get("error") or "")) if not entry.get("markdown") else "",
        })
    rows.sort(key=lambda row: row["imported"], reverse=True)
    if args.json:
        print(json.dumps({"wiki": str(root), "imported": total, "with_page": total - len(rows),
                          "pending": rows}, ensure_ascii=False, indent=2))
        return 0
    for row in rows:
        print(f"{row['original']}" + (f"\n      Text: {row['text']}" if row["text"] else "\n      (no text)"))
    print(f"{len(rows)} of {total} imported files have no source page yet")
    return 0


def main(argv: list[str] | None = None) -> int:
    configure_streams()
    parser = argparse.ArgumentParser(description="Lightweight Markdown wiki CLI")
    sub = parser.add_subparsers(dest="command", required=True)

    p_init = sub.add_parser("init", help="create a wiki layout")
    p_init.add_argument("path", nargs="?", help="target directory (default: ./wiki)")
    p_init.add_argument("--name", help="registry name for this wiki")
    scope = p_init.add_mutually_exclusive_group()
    scope.add_argument("--shared", action="store_true", help="use the machine-wide root")
    scope.add_argument("--global", dest="global_scope", action="store_true", help="use ~/wiki")
    p_init.add_argument("--corpus", action="store_true",
                        help="a corpus: the files of a folder, converted and listed; no pages are written")
    p_init.add_argument("--search", choices=list(SEARCH_MODES),
                        help="when the wiki takes part in searches (default: active)")
    p_init.add_argument("--json", action="store_true")
    p_init.set_defaults(func=cmd_init)

    for name in ("ingest", "import"):
        p_ingest = sub.add_parser(
            name, help="ingest a file, folder or share in place (default: no copying)"
        )
        p_ingest.add_argument("source", help="file, folder or share to ingest")
        p_ingest.add_argument("--wiki")
        p_ingest.add_argument("--dry-run", action="store_true", help="only report what would happen")
        mode = p_ingest.add_mutually_exclusive_group()
        mode.add_argument("--in-place", dest="in_place", action="store_true", default=True,
                          help="reference files where they are, copy nothing (default)")
        mode.add_argument("--copy", dest="in_place", action="store_false",
                          help="copy files into raw/ before converting")
        p_ingest.add_argument("--max-size", type=float, default=50.0,
                              help="per file in MB, 0 = unlimited")
        p_ingest.add_argument("--limit", type=int, default=0, help="stop after N files")
        p_ingest.add_argument("--json", action="store_true")
        p_ingest.add_argument("--no-pii", dest="no_pii", action="store_true",
                              help="do not announce the texts to the PII vault service")
        p_ingest.add_argument("-v", "--verbose", action="store_true",
                              help="per-file progress on stderr")
        p_ingest.set_defaults(func=cmd_import)

    p_list = sub.add_parser("list", help="list registered wikis and the current one")
    p_list.add_argument("--json", action="store_true")
    p_list.set_defaults(func=cmd_list)

    p_which = sub.add_parser("which", help="print the resolved wiki root")
    p_which.add_argument("--wiki")
    p_which.add_argument("--json", action="store_true")
    p_which.set_defaults(func=cmd_which)

    p_use = sub.add_parser("use", help="set the wiki for future queries")
    p_use.add_argument("target", nargs="?", help="wiki name or path; omit to show, 'auto' to reset")
    p_use.set_defaults(func=cmd_use)

    p_perms = sub.add_parser("permissions", help="show effective rights for this user")
    p_perms.add_argument("--wiki")
    p_perms.add_argument("--json", action="store_true")
    p_perms.set_defaults(func=cmd_permissions)

    p_guard = sub.add_parser("guard", help="check a right; exit 3 when denied")
    p_guard.add_argument("--right", choices=list(PERMISSIONS), required=True)
    p_guard.add_argument("--wiki")
    p_guard.add_argument("--json", action="store_true")
    p_guard.set_defaults(func=cmd_guard)

    p_grant = sub.add_parser("grant", help="edit a wiki policy file")
    p_grant.add_argument("--wiki", required=True)
    p_grant.add_argument("--user", help="user name (omit for all users)")
    p_grant.add_argument("--read", action=argparse.BooleanOptionalAction, default=None)
    p_grant.add_argument("--write", action=argparse.BooleanOptionalAction, default=None)
    p_grant.set_defaults(func=cmd_grant)

    p_config = sub.add_parser("config", help="set general or per-wiki user rights")
    p_config.add_argument("--wiki", help="per-wiki override (omit for all wikis)")
    p_config.add_argument("--default", help="set the default wiki")
    p_config.add_argument("--search", choices=list(SEARCH_MODES),
                          help="with --wiki: when this private wiki takes part in searches")
    p_config.add_argument("--read", action=argparse.BooleanOptionalAction, default=None)
    p_config.add_argument("--write", action=argparse.BooleanOptionalAction, default=None)
    p_config.add_argument("--create", action=argparse.BooleanOptionalAction, default=None)
    p_config.set_defaults(func=cmd_config)

    p_reg = sub.add_parser("register", help="add a wiki to the registry")
    p_reg.add_argument("name")
    p_reg.add_argument("path")
    p_reg.add_argument("--scope", default="private", choices=["private", "shared"])
    p_reg.add_argument("--default", action="store_true")
    p_reg.add_argument("--search", choices=list(SEARCH_MODES),
                       help="when the wiki takes part in searches (default: active)")
    p_reg.set_defaults(func=cmd_register)

    p_rename = sub.add_parser("rename", help="rename a wiki: list entry and folder")
    p_rename.add_argument("old")
    p_rename.add_argument("new")
    folder = p_rename.add_mutually_exclusive_group()
    folder.add_argument("--folder", metavar="NAME",
                        help="rename the folder to NAME even if it did not carry the old wiki name")
    folder.add_argument("--keep-folder", dest="keep_folder", action="store_true",
                        help="rename the list entry only")
    p_rename.add_argument("--list", metavar="FILE",
                          help="maintainers: rename inside this global or team list file")
    p_rename.add_argument("--json", action="store_true")
    p_rename.set_defaults(func=cmd_rename)

    p_unreg = sub.add_parser("unregister", help="remove a wiki from the registry")
    p_unreg.add_argument("name")
    p_unreg.add_argument("--keep-pii", dest="keep_pii", action="store_true",
                         help="leave what was announced to the PII vault service (others still use this wiki)")
    p_unreg.set_defaults(func=cmd_unregister)

    p_search = sub.add_parser("search", help="rank pages for a query")
    p_search.add_argument("query")
    search_target = p_search.add_mutually_exclusive_group()
    search_target.add_argument("--wiki", help="only this wiki")
    search_target.add_argument("--all", action="store_true", help="every readable wiki")
    search_target.add_argument("--only-active", dest="only_active", action="store_true",
                              help="only the active wiki, without the `always` wikis")
    p_search.add_argument("--on-demand", dest="on_demand", action="store_true",
                          help="also search wikis with search mode on-demand")
    p_search.add_argument("--with", dest="with_wikis", action="append", metavar="NAME[,NAME]",
                          help="also search these wikis")
    p_search.add_argument("--limit", type=int, default=10)
    p_search.add_argument("--type")
    p_search.add_argument("--json", action="store_true")
    p_search.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_search.set_defaults(func=cmd_search)

    p_grep = sub.add_parser("grep", help="search inside converted originals and text sources")
    p_grep.add_argument("pattern")
    grep_target = p_grep.add_mutually_exclusive_group()
    grep_target.add_argument("--wiki", help="only this wiki")
    grep_target.add_argument("--all", action="store_true", help="every readable wiki")
    grep_target.add_argument("--only-active", dest="only_active", action="store_true",
                              help="only the active wiki, without the `always` wikis")
    p_grep.add_argument("--on-demand", dest="on_demand", action="store_true",
                        help="also search wikis with search mode on-demand")
    p_grep.add_argument("--with", dest="with_wikis", action="append", metavar="NAME[,NAME]",
                        help="also search these wikis")
    p_grep.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_grep.add_argument("--limit", type=int, default=20, help="max files in the result")
    p_grep.add_argument("--max-hits", type=int, default=5, help="max lines per file")
    p_grep.add_argument("--json", action="store_true")
    p_grep.set_defaults(func=cmd_grep)

    p_lint = sub.add_parser("lint", help="check links, orphans, frontmatter, size")
    p_lint.add_argument("--wiki")
    p_lint.add_argument("--json", action="store_true")
    p_lint.add_argument("--max-items", type=int, default=30)
    p_lint.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_lint.set_defaults(func=cmd_lint)

    p_stats = sub.add_parser("stats", help="wiki size and link statistics")
    p_stats.add_argument("--wiki")
    p_stats.add_argument("--json", action="store_true")
    p_stats.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_stats.set_defaults(func=cmd_stats)

    p_reindex = sub.add_parser("reindex", help="rebuild index.md from the pages")
    p_reindex.add_argument("--wiki")
    p_reindex.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_reindex.set_defaults(func=cmd_reindex)

    p_status = sub.add_parser("status", help="wiki status, last import and recent activity")
    p_status.add_argument("--wiki")
    p_status.add_argument("--limit", type=int, default=6)
    p_status.add_argument("--json", action="store_true")
    p_status.set_defaults(func=cmd_status)

    p_dash = sub.add_parser("dashboard", help="render an HTML dashboard of the wiki")
    p_dash.add_argument("--wiki")
    p_dash.add_argument("--out", help="output path (default: <wiki>/.wiki-cache/dashboard.html)")
    p_dash.add_argument("--refresh", type=int, default=30,
                        help="auto-reload interval in seconds, 0 = off")
    p_dash.add_argument("-v", "--verbose", action="store_true")
    p_dash.set_defaults(func=cmd_dashboard)

    p_relink = sub.add_parser("relink", help="point source references at the original files")
    p_relink.add_argument("--wiki")
    p_relink.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_relink.set_defaults(func=cmd_relink)

    p_sync = sub.add_parser("sync", help="bring a corpus up to date with its folders; announce texts to the PII vault")
    p_sync.add_argument("--wiki")
    p_sync.add_argument("--no-pii", dest="no_pii", action="store_true",
                        help="do not announce the texts to the PII vault service")
    p_sync.add_argument("--release", action="store_true",
                        help="only let go everything this wiki or corpus announced to the PII vault service")
    p_sync.add_argument("--drop", metavar="SOURCE", help="forget a folder of the corpus and its files")
    p_sync.add_argument("--json", action="store_true")
    p_sync.add_argument("-v", "--verbose", action="store_true", help="progress on stderr")
    p_sync.set_defaults(func=cmd_sync)

    p_files = sub.add_parser("files", help="list the files of a corpus with the text to read")
    p_files.add_argument("--wiki")
    p_files.add_argument("--limit", type=int, default=50)
    p_files.add_argument("--offset", type=int, default=0)
    p_files.add_argument("--unreadable", action="store_true", help="the files that gave no text, and why")
    p_files.add_argument("--json", action="store_true")
    p_files.set_defaults(func=cmd_files)

    p_sources = sub.add_parser("sources", help="the folders a corpus took in, with counts and reachability")
    p_sources.add_argument("--wiki")
    p_sources.add_argument("--json", action="store_true")
    p_sources.set_defaults(func=cmd_sources)

    p_pending = sub.add_parser("pending", help="imported files of a wiki without a source page yet")
    p_pending.add_argument("--wiki")
    p_pending.add_argument("--json", action="store_true")
    p_pending.set_defaults(func=cmd_pending)

    args = parser.parse_args(argv)
    if getattr(args, "global_scope", False) and not args.path:
        args.path = str(Path.home() / "wiki")
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
