"""The Wissen lists of the test user during the area »wissen« (abnahme/wissen/), and putting them back.

The area needs central collections – one of a team, one for everyone – the way the IT hands them
out: list files named under `sources` in ~/.config/opencode/llm-wiki.json (docs/wiki.md »Listen«).
Before the first change the user's own files are kept as they are (llm-wiki.json and
llm-wiki.private.json, byte for byte, or the note that a file was not there) in
`llm-wiki.abnahme-vorher.json` next to them; a second set-up keeps the first copy. The clean-up
(lib/aufraeumen.py, »Wissen«) writes both back exactly and removes the copy.

Only files are touched here; the collections themselves are made and removed through the app.
"""
import base64
import json
import os

MAIN = "llm-wiki.json"
PRIVATE = "llm-wiki.private.json"
BACKUP = "llm-wiki.abnahme-vorher.json"


def _path(config, name):
    return os.path.join(config, name)


def _read_bytes(path):
    try:
        with open(path, "rb") as f:
            return f.read()
    except FileNotFoundError:
        return None


def _write_bytes(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".abnahme-tmp"
    with open(tmp, "wb") as f:
        f.write(data)
    os.replace(tmp, path)


def kept(config):
    """Whether the user's lists are kept (the area changed them and has not put them back)."""
    return os.path.exists(_path(config, BACKUP))


def backup(config):
    """Keeps the user's two files once; True when this call kept them, False when a copy was there."""
    if kept(config):
        return False
    state = {}
    for name in (MAIN, PRIVATE):
        data = _read_bytes(_path(config, name))
        state[name] = None if data is None else base64.b64encode(data).decode("ascii")
    _write_bytes(_path(config, BACKUP), json.dumps({"hinweis": "Abnahme »wissen«: die Listen des Nutzers vor dem Lauf", "dateien": state}).encode("utf-8"))
    return True


def restore(config):
    """Writes the user's files back exactly as they were (a file that was not there is removed);
    True when there was something to put back."""
    path = _path(config, BACKUP)
    raw = _read_bytes(path)
    if raw is None:
        return False
    state = json.loads(raw.decode("utf-8")).get("dateien") or {}
    for name in (MAIN, PRIVATE):
        if name not in state:
            continue
        target = _path(config, name)
        if state[name] is None:
            try:
                os.remove(target)
            except FileNotFoundError:
                pass
        else:
            _write_bytes(target, base64.b64decode(state[name]))
    os.remove(path)
    return True


def _load(path):
    data = _read_bytes(path)
    if not data:
        return {}
    try:
        value = json.loads(data.decode("utf-8"))
    except ValueError:
        raise RuntimeError("%s ist kein gültiges JSON – die Abnahme ändert es nicht" % path)
    return value if isinstance(value, dict) else {}


def same_file(a, b):
    return os.path.normcase(os.path.normpath(a)) == os.path.normcase(os.path.normpath(b))


def add_sources(config, lists):
    """Names the central lists (pairs of file and scope) in llm-wiki.json. A file without `sources`
    holds the collections itself; it gets `sources` with the lists and the private list, and its own
    entries stay readable as private ones (wiki.py load_registry). Nothing is written when every
    list is named already. Returns True when the file changed."""
    path = _path(config, MAIN)
    main = _load(path)
    sources = main.get("sources")
    changed = False
    if not isinstance(sources, list):
        sources = [{"file": PRIVATE, "scope": "private"}]
        changed = True
    for file, scope in lists:
        if not any(isinstance(s, dict) and s.get("file") and same_file(str(s["file"]), file) or
                   isinstance(s, str) and same_file(s, file) for s in sources):
            sources.append({"file": file, "scope": scope})
            changed = True
    if changed:
        main["sources"] = sources
        _write_bytes(path, (json.dumps(main, ensure_ascii=False, indent=2) + "\n").encode("utf-8"))
    return changed


def write_list(path, scope, entries, team=""):
    """A central list file: {"scope", "team"?, "wikis": {name: entry}} (rewritten each time)."""
    data = {"scope": scope, "wikis": entries}
    if team:
        data["team"] = team
    _write_bytes(path, (json.dumps(data, ensure_ascii=False, indent=2) + "\n").encode("utf-8"))
