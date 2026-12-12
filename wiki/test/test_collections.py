"""One kind of collection: source filters, summary status, knowledge per chat, write target, migration."""
import json
import sys
import unittest
from pathlib import Path

from test_wiki_lists import Sandbox

SCRIPTS = Path(__file__).resolve().parents[1] / "skills" / "llm-wiki" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import markitdown_convert  # noqa: E402
import wiki  # noqa: E402


class Base(unittest.TestCase):
    def setUp(self) -> None:
        self.box = Sandbox()
        self.box.write(self.box.registry, {"permissions": {"create": True}})
        self.folder = self.box.root / "akten"
        for rel, text in (("vertrag.md", "# Vertrag\n"), ("liste.csv", "a;b\n"), ("tool.py", "x = 1\n"),
                          ("unter/protokoll.txt", "Protokoll\n"), ("Archiv/alt.txt", "alt\n")):
            path = self.folder / rel
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")

    def ok(self, *args: str, env: dict | None = None, cwd: Path | None = None):
        if env:
            saved = dict(self.box.env)
            self.box.env.update(env)
        try:
            done = self.box.run(*args, "--json", cwd=cwd)
        finally:
            if env:
                self.box.env = saved
        self.assertEqual(done.returncode, 0, done.stderr + done.stdout)
        return json.loads(done.stdout)

    def names(self, wiki_name: str) -> list[str]:
        return sorted(row["name"] for row in self.ok("files", "--wiki", wiki_name)["files"])


class KindsTest(unittest.TestCase):
    def test_every_readable_extension_has_exactly_one_kind(self) -> None:
        readable = (markitdown_convert.CONVERTIBLE | markitdown_convert.TEXT_SOURCES
                    | markitdown_convert.IMAGE_SOURCES | {".msg"})
        listed = [ext for exts in wiki.FILE_KINDS.values() for ext in exts]
        self.assertEqual(len(listed), len(set(listed)))
        self.assertEqual(sorted(readable - set(listed)), [])
        self.assertEqual(set(wiki.FILE_KINDS), {"pdf", "word", "excel", "ppt", "mail", "text", "image", "code"})
        self.assertEqual([wiki.file_kind(name) for name in ("a.PDF", r"C:\x\b.docx", "c.csv", "d.msg", "e.py", "f.xyz")],
                         ["pdf", "word", "excel", "mail", "code", "text"])


class SourceFilterTest(Base):
    def test_recursive_exclude_and_kinds_and_a_later_change(self) -> None:
        self.ok("init", "--name", "akten")
        root = self.box.root / "Wissen" / "akten"
        self.assertTrue((root / "collection.json").is_file())
        report = self.ok("source", "add", str(self.folder), "--wiki", "akten", "--exclude", "Archiv",
                         "--types", "except", "--kinds", "code", "--no-pii")
        self.assertEqual((report["skipped"]["filtered"], report["collection"]["files"]), (1, 3))
        self.assertEqual(self.names("akten"), ["liste.csv", "protokoll.txt", "vertrag.md"])
        row = self.ok("sources", "--wiki", "akten")["sources"][0]
        self.assertEqual({key: row[key] for key in ("path", "file", "recursive", "exclude", "types", "max_size", "files",
                                                     "unreadable", "reachable")},
                         {"path": str(self.folder), "file": False, "recursive": True,
                          "exclude": [str(self.folder / "Archiv")], "types": {"mode": "except", "kinds": ["code"]},
                          "max_size": 50, "files": 3, "unreadable": 0, "reachable": True})

        # Narrowed: no subfolders, only text; what no longer fits goes.
        self.ok("source", "set", str(self.folder), "--wiki", "akten", "--no-recursive", "--types", "only",
                "--kinds", "text", "--no-pii")
        self.assertEqual(self.names("akten"), ["vertrag.md"])
        # Widened again, the excluded folder too; the other filters stay as they were.
        self.ok("source", "set", str(self.folder), "--wiki", "akten", "--recursive", "--types", "all",
                "--clear-exclude", "--no-pii")
        self.assertEqual(self.names("akten"), ["alt.txt", "liste.csv", "protokoll.txt", "tool.py", "vertrag.md"])
        self.assertEqual(self.ok("sync", "--wiki", "akten", "--no-pii")["removed"], [])
        self.assertEqual(self.box.run("source", "set", str(self.box.root), "--wiki", "akten").returncode, 2)
        # Nothing was copied.
        self.assertFalse((root / "raw").exists())
        self.assertEqual(self.box.run("import", str(self.folder), "--copy", "--wiki", "akten").returncode, 2)

    def test_a_single_file_is_a_source_and_two_sources_keep_their_own_files(self) -> None:
        self.ok("init", "--name", "akten")
        self.ok("source", "add", str(self.folder / "unter"), "--wiki", "akten", "--no-pii")
        self.ok("source", "add", str(self.folder / "tool.py"), "--wiki", "akten", "--no-pii")
        self.assertEqual(self.names("akten"), ["protokoll.txt", "tool.py"])
        removed = self.ok("source", "remove", str(self.folder / "tool.py"), "--wiki", "akten", "--no-pii")["removed"]
        self.assertEqual(removed, [str(self.folder / "tool.py")])
        self.assertEqual(self.names("akten"), ["protokoll.txt"])


class ChatTest(Base):
    def setUp(self) -> None:
        super().setUp()
        self.project = self.box.root / "projekt"
        self.project.mkdir()
        self.ok("init", "--name", "immer")                                   # always (default)
        self.ok("init", str(self.project / ".wissen"), "--name", "hier", "--search", "on-demand")
        self.ok("init", "--name", "fern", "--search", "on-demand")
        for name in ("immer", "hier", "fern"):
            path = self.box.root / f"{name}.md"
            path.write_text(f"# Reisekosten {name}\n", encoding="utf-8")
            self.ok("source", "add", str(path), "--wiki", name, "--no-pii")

    def on(self, report: dict) -> list[str]:
        return [row["name"] for row in report["collections"] if row["on"]]

    def found(self, **env) -> list[str]:
        return sorted(row["wiki_name"] or "?" for row in self.ok("search", "reisekosten", env=env or None, cwd=self.box.work))

    def test_preset_choice_and_reset(self) -> None:
        report = self.ok("chat", "--session", "s1", "--dir", str(self.project))
        self.assertEqual((report["session"], report["directory"], report["changed"]), ("s1", str(self.project), False))
        self.assertEqual(self.on(report), ["hier", "immer"])
        row = {row["name"]: row for row in report["collections"]}["hier"]
        self.assertEqual({key: row[key] for key in ("files", "pages", "on", "preset", "writable", "reachable")},
                         {"files": 1, "pages": 0, "on": True, "preset": True, "writable": True, "reachable": True})
        self.assertEqual(self.on(self.ok("chat", "--session", "s2", "--dir", str(self.box.work))), ["immer"])

        report = self.ok("chat", "--session", "s1", "--dir", str(self.project), "--set", "fern", "--on")
        self.assertEqual((self.on(report), report["changed"]), (["fern", "hier", "immer"], True))
        report = self.ok("chat", "--session", "s1", "--set", "immer", "--off")
        self.assertEqual(self.on(report), ["fern", "hier"])
        stored = json.loads((self.box.root / ".config" / "opencode" / "llm-wiki-chats" / "s1.json").read_text(encoding="utf-8"))
        self.assertEqual(stored, {"directory": str(self.project), "selected": ["hier", "fern"], "off": ["immer"]})
        # The stored choice holds without --dir, also from elsewhere.
        self.assertEqual(self.on(self.ok("chat", "--session", "s1")), ["fern", "hier"])
        self.assertEqual(self.found(LLM_WIKI_SESSION="s1"), ["fern", "hier"])
        self.assertEqual(self.found(OPENCODE_SESSION_ID="s1"), ["fern", "hier"])
        self.assertEqual(self.found(LLM_WIKI_SESSION="neu", LLM_WIKI_DIR=str(self.project)), ["hier", "immer"])
        self.assertEqual(self.found(), ["immer"])
        report = self.ok("chat", "--session", "s1", "--reset")
        self.assertEqual((self.on(report), report["changed"]), (["hier", "immer"], False))
        self.assertEqual(self.box.run("chat", "--session", "s1", "--set", "gibts-nicht", "--on").returncode, 2)
        # From the agent's own shell nobody switches: the user does, in the app (beta 105).
        before = self.on(self.ok("chat", "--session", "s1"))
        self.box.env["OPENCODE_SESSION_ID"] = "s1"
        result = self.box.run("chat", "--session", "s1", "--set", "fern", "--on")
        self.assertEqual(result.returncode, 2)
        self.assertIn("user's choice", result.stderr)
        self.assertEqual(self.box.run("chat", "--session", "s1", "--reset").returncode, 2)
        del self.box.env["OPENCODE_SESSION_ID"]
        self.assertEqual(self.on(self.ok("chat", "--session", "s1")), before)

    def test_write_target_is_the_one_writable_collection_of_the_chat(self) -> None:
        env = {"LLM_WIKI_SESSION": "s1"}
        self.ok("chat", "--session", "s1", "--dir", str(self.box.work))  # preset: immer
        report = self.ok("summaries", "--kinds", "text", env=env)
        self.assertEqual(report["wiki"], str(self.box.root / "Wissen" / "immer"))
        self.ok("chat", "--session", "s1", "--set", "fern", "--on")
        self.box.env.update(env)
        done = self.box.run("summaries", "--kinds", "pdf", "--json")
        self.assertEqual(done.returncode, 2)
        self.assertIn("fern, immer", done.stderr)
        self.assertIn("fern, immer", json.loads(done.stdout)["error"])
        # Read-only collections are no write target.
        (self.box.root / "Wissen" / "fern" / ".wiki-policy.json").write_text(
            json.dumps({"default": {"write": False}}), encoding="utf-8")
        self.assertEqual(self.ok("summaries", "--kinds", "pdf")["wiki"], str(self.box.root / "Wissen" / "immer"))
        self.ok("chat", "--session", "s1", "--set", "immer", "--off")
        done = self.box.run("summaries", "--kinds", "pdf")
        self.assertEqual(done.returncode, 2)
        self.assertIn("no writable collection is on in this chat", done.stderr)

    def test_a_collection_switched_off_in_the_chat_is_used_only_when_the_user_named_it(self) -> None:
        env = {"LLM_WIKI_SESSION": "s1"}
        self.ok("chat", "--session", "s1", "--dir", str(self.project))  # preset: hier, immer
        self.ok("chat", "--session", "s1", "--set", "hier", "--off")
        self.ok("chat", "--session", "s1", "--set", "fern", "--on")
        self.ok("chat", "--session", "s1", "--set", "fern", "--off")
        self.box.env.update(env)
        for args in (["search", "reisekosten", "--wiki", "hier"], ["search", "reisekosten", "--with", "fern"],
                     ["files", "--wiki", "hier"], ["files", "--wiki", str(self.project / ".wissen")]):
            done = self.box.run(*args, "--json")
            self.assertEqual(done.returncode, 2, args)
            self.assertEqual(json.loads(done.stdout)["reason"], "off_in_chat", args)
        # --all and --on-demand pass over them; the chat's own ones stay
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--all")), ["immer"])
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--on-demand")), ["immer"])
        # named by the user: allowed
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--wiki", "hier", "--named")), ["hier"])
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--with", "fern", "--named")), ["fern", "immer"])
        # in a chat of the plugin --named holds only for what the user's message named (2.0.8)
        self.box.env["LLM_WIKI_NAMED"] = json.dumps(["fern"])
        done = self.box.run("search", "reisekosten", "--wiki", "hier", "--named", "--json")
        self.assertEqual((done.returncode, json.loads(done.stdout)["reason"]), (2, "off_in_chat"))
        self.assertIn("does not name it", json.loads(done.stdout)["error"])
        # named by the user: open even without --named
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--with", "fern")), ["fern", "immer"])
        self.box.env["LLM_WIKI_NAMED"] = "[]"
        done = self.box.run("search", "reisekosten", "--with", "fern", "--named", "--json")
        self.assertEqual(done.returncode, 2)
        self.box.env.pop("LLM_WIKI_NAMED")
        # outside a chat nothing is refused
        self.box.env.pop("LLM_WIKI_SESSION")
        self.assertEqual(sorted(r["wiki_name"] for r in self.ok("search", "reisekosten", "--wiki", "hier")), ["hier"])
        # a chat that never chose: an on-demand collection it did not pick is off too (since 2.0.7;
        # until then --wiki, --with and --on-demand reached it – skills-wissen, 10.12.2026)
        self.box.env["LLM_WIKI_SESSION"] = "neu"
        for args in (["search", "reisekosten", "--wiki", "fern"], ["search", "reisekosten", "--with", "fern"]):
            done = self.box.run(*args, "--json")
            self.assertEqual(json.loads(done.stdout)["reason"], "off_in_chat", args)
        self.assertNotIn("fern", [r["wiki_name"] for r in self.ok("search", "reisekosten", "--on-demand")])
        self.box.env.pop("LLM_WIKI_SESSION")
        report = self.ok("chat", "--session", "neu")
        self.assertTrue(all(row["root"] for row in report["collections"]))
        # and the user's files each is made from: the plugin closes them too while it is off
        self.assertEqual({row["name"]: row["sources"] for row in report["collections"]},
                         {name: [str(self.box.root / f"{name}.md")] for name in ("immer", "hier", "fern")})

    def test_the_agent_of_a_chat_is_not_told_where_an_off_collection_lies(self) -> None:
        # wiki 2.0.12: Rhapsody 4.1 read the places in `list` and `chat --json` and searched there
        # with grep and find (skills-wissen, beta 109 and 112); the plugin still gets them all.
        self.ok("chat", "--session", "s1", "--dir", str(self.project))  # preset: hier, immer
        self.ok("chat", "--session", "s1", "--set", "hier", "--off")
        self.box.env["OPENCODE_SESSION_ID"] = "s1"
        rows = {row["name"]: row for row in self.ok("chat")["collections"]}
        self.assertEqual({name: (bool(row["root"]), bool(row["sources"])) for name, row in rows.items()},
                         {"immer": (True, True), "hier": (False, False), "fern": (False, False)})
        listed = self.ok("list")
        self.assertEqual({row["name"]: bool(row["path"]) for row in listed["wikis"]}, {"immer": True, "hier": False, "fern": False})
        self.assertEqual(listed["registry"], "")
        text = self.box.run("list").stdout
        self.assertNotIn(str(self.project), text)
        self.assertNotIn(str(self.box.registry), text)
        self.assertIn("(not on in this chat)", text)
        # nothing on: a refusal that says so and offers no way round
        self.box.env.pop("OPENCODE_SESSION_ID")
        self.ok("chat", "--session", "leer", "--dir", str(self.box.work), "--set", "immer", "--off")
        self.box.env["OPENCODE_SESSION_ID"] = "leer"
        done = self.box.run("search", "reisekosten", "--json")
        error = json.loads(done.stdout)
        self.assertEqual((done.returncode, error["reason"]), (2, "off_in_chat"))
        self.assertIn("is not on in this chat", error["error"])
        self.assertIn("bar above the chat (Wissen)", error["error"])
        self.assertNotIn("wiki.py list", error["error"])
        # the plugin's own call (no chat variables): every place, for its lock
        self.box.env.pop("OPENCODE_SESSION_ID")
        self.assertTrue(all(row["root"] for row in self.ok("chat", "--session", "s1")["collections"]))
        self.assertTrue(all(row["path"] for row in self.ok("list")["wikis"]))

    def test_a_chat_without_collections_lists_them_all_off(self) -> None:
        for name in ("immer", "hier", "fern"):
            self.ok("chat", "--session", "leer", "--set", name, "--off")
        report = self.ok("chat", "--session", "leer")
        self.assertEqual(self.on(report), [])
        self.assertEqual(len(report["collections"]), 3)


class NameTest(Base):
    def test_names_as_users_type_them(self) -> None:
        name = "Projekt Kreditprozess Ä-ö_ü.ß 2026"
        report = self.ok("init", "--name", name)
        root = self.box.root / "Wissen" / name
        self.assertEqual(report["path"], str(root))
        self.ok("source", "add", str(self.folder / "vertrag.md"), "--wiki", name, "--no-pii")
        self.assertEqual(self.names(name), ["vertrag.md"])
        self.ok("chat", "--session", "s/ä 1", "--dir", str(self.box.work), "--set", name, "--on")
        rows = self.ok("search", "vertrag", env={"LLM_WIKI_SESSION": "s/ä 1"})
        self.assertEqual([row["wiki_name"] for row in rows], [name])
        # with --wiki the name is set as well
        self.assertEqual([row["wiki_name"] for row in self.ok("search", "vertrag", "--wiki", name)], [name])
        self.assertEqual(self.ok("rename", name, "Prüfung neu")["folder_to"], str(self.box.root / "Wissen" / "Prüfung neu"))
        for bad in ("a/b", "a,b", "x:y", " vorne", "hinten."):
            self.assertEqual(self.box.run("init", "--name", bad).returncode, 2, bad)


class MigrateTest(Base):
    def test_a_corpus_moves_to_its_own_storage_and_a_wiki_gets_the_marker(self) -> None:
        old = self.folder / ".wiki"
        self.ok("init", str(old), "--name", "akten")
        self.ok("source", "add", str(self.folder), "--wiki", "akten", "--no-pii")
        # Back to the earlier form: corpus.json, the file list in index.md, `active` as search mode.
        marker = json.loads((old / "collection.json").read_text(encoding="utf-8"))
        (old / "collection.json").unlink()
        (old / "corpus.json").write_text(json.dumps({"kind": "corpus", "sources": [
            {"path": item["path"], "mode": "in-place", "max_size": 50, "file": False} for item in marker["sources"]]}),
            encoding="utf-8")
        (old / "index.md").write_text("# Corpus Index\n\n- vertrag.md\n", encoding="utf-8")
        (old / "files.md").unlink()
        wiki_root = self.box.wiki("notizen", "alt")
        (wiki_root / "sources").mkdir()
        self.ok("source", "add", str(self.folder / "tool.py"), "--wiki", str(wiki_root), "--no-pii")
        (wiki_root / "collection.json").unlink()
        private = self.box.config / "llm-wiki.json"
        data = json.loads(private.read_text(encoding="utf-8"))
        data["wikis"]["akten"]["search"] = "active"
        data["wikis"]["notizen"] = {"path": str(wiki_root), "scope": "private"}
        data["active"] = "akten"
        self.box.write(private, data)

        report = self.ok("migrate")
        target = self.box.root / "Wissen" / "akten"
        self.assertEqual(report["migrated"], [{"name": "akten", "from": str(old), "to": str(target)},
                                              {"name": "notizen", "from": str(wiki_root), "to": str(wiki_root)}])
        self.assertFalse(old.exists())
        self.assertFalse((target / "corpus.json").exists())
        marker = json.loads((target / "collection.json").read_text(encoding="utf-8"))
        self.assertEqual(marker["sources"][0]["path"], str(self.folder))
        self.assertTrue(marker["sources"][0]["recursive"])
        self.assertIn("vertrag.md", (target / "files.md").read_text(encoding="utf-8"))
        self.assertNotIn("vertrag.md", (target / "index.md").read_text(encoding="utf-8"))
        data = json.loads(private.read_text(encoding="utf-8"))
        self.assertEqual(data["wikis"]["akten"]["path"], str(target))
        self.assertNotIn("active", data)
        rows = {row["name"]: row for row in self.ok("list")["wikis"]}
        self.assertEqual((rows["akten"]["search"], rows["akten"]["files"]), ("on-demand", 5))
        # The wiki's imported file without a page stays to be summarised.
        self.assertEqual([row["name"] for row in self.ok("pending", "--wiki", "notizen")["files"]], ["tool.py"])
        self.assertEqual(self.ok("migrate"), {"migrated": [], "skipped": []})
        self.assertEqual(self.ok("sync", "--wiki", "akten", "--no-pii")["files"], 5)


if __name__ == "__main__":
    unittest.main()
