"""Folders a chat of the acceptance worked in: made fresh and deleted so that opencode comes to rest.

opencode watches the folder a chat works in. Is that folder removed on Windows while it is watched, one
core stays at 99 % until opencode starts anew (win-test, 27.12.2026; not on macOS; setup/leere_ordner.go
does the same for the app). It watches .opencode in it, too: removed, that gives »watcher callback failed«
in its log; whether it can keep the core busy as well is not known. So on Windows entferne() empties the
folder and leaves it and its .opencode, and nachholen() – at the start of every clean-up – removes them
once another run of opencode is registered. On a Mac everything goes at once.

The list (~/abnahme-ordner.json) names every folder the suite made for a chat, from frisch() on: after a
case that broke off the next clean-up still knows which of them must not go directly. Only folders below
the suite's own folder and the app's dated chat folders are ever touched.
"""
import json
import os
import re
import shutil
import time

import runner

# the names the app gives (setup/basisordner.go, chatFolderName)
CHAT_FOLDER = re.compile(r"^\d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d( \(\d+\))?$")
NO_RUN = "keiner"  # noted while opencode was not running: every later run is another one


def list_file():
    return os.environ.get("ABNAHME_ORDNER_LISTE") or os.path.join(os.path.expanduser("~"), "abnahme-ordner.json")


def service_files():
    """Where opencode's service.json may stand, as the app looks for it."""
    home = os.path.expanduser("~")
    files = [os.path.join(os.environ["XDG_STATE_HOME"], "opencode", "service.json")] if os.environ.get("XDG_STATE_HOME") else []
    files.append(os.path.join(home, ".local", "state", "opencode", "service.json"))
    if os.name == "nt" and os.environ.get("LOCALAPPDATA"):
        files.append(os.path.join(os.environ["LOCALAPPDATA"], "opencode", "service.json"))
    return files


def service():
    """opencode's service.json (url, password, id: a new one with every start), None without one."""
    for path in service_files():
        try:
            with open(path, encoding="utf-8") as f:
                s = json.load(f)
        except (OSError, ValueError):
            continue
        if isinstance(s, dict) and str(s.get("url", "")).startswith("http://127.0.0.1:"):
            return s
    return None


def run_id():
    return str((service() or {}).get("id") or "")


def _windows(platform):
    return (platform or runner.PLATFORM) == "windows"


def _key(path):
    return os.path.normcase(os.path.realpath(path))


def _below(path, root):
    return _key(path).startswith(_key(root) + os.sep)


def allowed(path, guest=None):
    """The suite's own: below its folder, or a dated chat folder of the app; never through a link."""
    if not path or os.path.islink(path):
        return False
    if _below(path, guest or runner.guest_folder()):
        return True
    parent = os.path.dirname(os.path.abspath(path))
    # the list holds the paths in lower case on Windows
    return bool(CHAT_FOLDER.match(os.path.basename(path))) and os.path.basename(parent).lower() == "chats"


# ---- the list: {folder: {"lauf": the run that may watch it, "leer": deleted by the suite}} --------

def _load():
    try:
        with open(list_file(), encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError):
        return {}
    return {k: v for k, v in data.items() if isinstance(v, dict)} if isinstance(data, dict) else {}


def _save(data):
    if not data:
        try:
            os.remove(list_file())
        except OSError:
            pass
        return
    temp = list_file() + ".neu"
    with open(temp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
    os.replace(temp, list_file())


def _delete(path, tries=5):
    """A file or folder; on Windows one that is still held fails for a moment."""
    for attempt in range(tries):
        try:
            shutil.rmtree(path) if os.path.isdir(path) and not os.path.islink(path) else os.remove(path)
            return
        except FileNotFoundError:
            return
        except OSError:
            if attempt == tries - 1:
                raise
            time.sleep(0.5)


def _empty(path, keep, errors):
    """Everything in `path` goes, except the folders in `keep`, their .opencode and the folders they lie
    in; all of these are emptied."""
    try:
        entries = os.listdir(path)
    except OSError as error:
        errors.append("%s: %s" % (path, error))
        return
    for name in entries:
        child = os.path.join(path, name)
        if os.path.isdir(child) and not os.path.islink(child) and (
                _key(child) in keep or any(k.startswith(_key(child) + os.sep) for k in keep)):
            _empty(child, keep, errors)
            continue
        if name == ".opencode" and _key(path) in keep and os.path.isdir(child) and not os.path.islink(child):
            _empty(child, keep, errors)
            continue
        try:
            _delete(child)
        except OSError as error:
            errors.append("%s: %s" % (child, error))


def holds_file(path):
    return any(files for _, _, files in os.walk(path))


# ---- what the cases and the clean-up call ----------------------------------------------------------

def frisch(path, platform=None, guest=None):
    """The folder of a case, there and empty; on Windows it is on the list from here on."""
    if not _windows(platform):
        if os.path.isdir(path):
            shutil.rmtree(path, ignore_errors=True)
        os.makedirs(path, exist_ok=True)
        return path
    if not allowed(path, guest):
        raise ValueError("Kein Ordner der Abnahme: %s" % path)
    if os.path.isdir(path):
        entferne(path, platform, guest)
    os.makedirs(path, exist_ok=True)
    data = _load()
    data[_key(path)] = {"lauf": run_id() or NO_RUN, "leer": False}
    _save(data)
    return path


def entferne(path, platform=None, guest=None, errors=None, chat=True):
    """Deletes a folder. On Windows folders chats worked in are emptied and stay until nachholen():
    `path` itself (chat=False: only when it is on the list) and those of the list below it.
    True when it is gone. What could not be deleted goes into `errors`."""
    errors = errors if errors is not None else []
    if not _windows(platform):
        shutil.rmtree(path, ignore_errors=True)
        return not os.path.isdir(path)
    if not os.path.isdir(path):
        return True
    if not allowed(path, guest):
        raise ValueError("Kein Ordner der Abnahme: %s" % path)
    data, own = _load(), _key(path)
    keep = {k for k in data if k == own or k.startswith(own + os.sep)}
    if chat:
        keep.add(own)
    if os.path.isdir(os.path.join(path, "arbeit")):  # an area's work folder a suite without the list left
        keep.add(_key(os.path.join(path, "arbeit")))
    if not keep:
        try:
            _delete(path)
        except OSError as error:
            errors.append("%s: %s" % (path, error))
        return not os.path.isdir(path)
    _empty(path, keep, errors)
    now = run_id() or NO_RUN
    for k in keep:
        if not data.get(k, {}).get("leer"):  # noted before: the run of then may watch it, not a later one
            data[k] = {"lauf": now, "leer": True}
    _save(data)
    return False


def entferne_baum(path, platform=None, guest=None):
    """As entferne(), for a folder with chats in subfolders the list does not know: every folder stays
    until nachholen(), only the files go."""
    if _windows(platform) and os.path.isdir(path):
        if not allowed(path, guest):
            raise ValueError("Kein Ordner der Abnahme: %s" % path)
        data = _load()
        for parent, folders, _ in os.walk(path):
            for name in folders:
                data.setdefault(_key(os.path.join(parent, name)), {"lauf": run_id() or NO_RUN, "leer": False})
        _save(data)
    return entferne(path, platform, guest)


def reste(path, platform=None, guest=None):
    """--aufraeumen of an area: the folder of a case that broke off. The line for the report, or None
    when there was nothing (also: emptied before and only waiting for the next start of opencode)."""
    if not os.path.isdir(path):
        return None
    if _windows(platform) and _load().get(_key(path), {}).get("leer") and not holds_file(path):
        return None
    if entferne(path, platform, guest):
        return "Ordner %s entfernt" % path
    return "Ordner %s geleert, er geht nach dem nächsten Start von opencode" % path


def nachholen(platform=None, guest=None):
    """Removes the emptied folders another run of opencode watched; (removed, still waiting)."""
    if not _windows(platform):
        return 0, 0
    data, now, gone = _load(), run_id(), 0
    root = _key(guest or runner.guest_folder())
    for k in sorted(data, key=len, reverse=True):  # the inner ones first
        entry = data[k]
        if not os.path.isdir(k):
            del data[k]
            continue
        if not entry.get("leer") or not now or entry.get("lauf") == now or not allowed(k, guest) or holds_file(k):
            continue
        if any(o != k and o.startswith(k + os.sep) for o in data):
            continue  # one in it is still in use
        try:
            _delete(k)
        except OSError:
            continue
        del data[k]
        gone += 1
        parent = os.path.dirname(k)
        while parent.startswith(root + os.sep) and parent not in data and not os.listdir(parent):
            os.rmdir(parent)
            parent = os.path.dirname(parent)
    _save(data)
    return gone, sum(1 for e in data.values() if e.get("leer"))
