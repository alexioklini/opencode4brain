"""Regressions from the review of "Wissen vereint": migration never moves user folders, init and
sources guard the storage location, JSON errors with reasons, parallel chat switches, stored counts,
nested source filters, names in one Unicode form."""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unicodedata
import unittest
from pathlib import Path
from unittest import mock

from test_collections import Base, SCRIPTS
from test_wiki_lists import SCRIPT

sys.path.insert(0, str(SCRIPTS))
import wiki  # noqa: E402


class Fixes(Base):
    def fail(self, *args: str, code: int = 2) -> dict:
        done = self.box.run(*args, "--json")
        self.assertEqual(done.returncode, code, done.stderr + done.stdout)
        return json.loads(done.stdout)

    def legacy_corpus(self, root: Path, name: str, source: Path) -> None:
        """An earlier corpus: corpus.json in `root`, registered with `kind: corpus`."""
        root.mkdir(parents=True, exist_ok=True)
        (root / "corpus.json").write_text(json.dumps({"kind": "corpus", "sources": [
            {"path": str(source), "mode": "in-place", "max_size": 50, "file": False}]}), encoding="utf-8")
        (root / "index.md").write_text("# Corpus Index\n", encoding="utf-8")
        (root / "log.md").write_text("# Corpus Log\n", encoding="utf-8")
        data = json.loads(self.box.registry.read_text(encoding="utf-8"))
        data.setdefault("wikis", {})[name] = {"path": str(root), "scope": "private", "kind": "corpus"}
        self.box.write(self.box.registry, data)

    def tree(self, folder: Path) -> dict:
        return {str(path.relative_to(folder)): path.read_bytes() for path in sorted(folder.rglob("*"))
                if path.is_file() and ".wiki-cache" not in path.parts
                and path.name not in ("collection.json", "files.md", "index.md", "log.md", "corpus.json")}

    # B1 -------------------------------------------------------------------------------------------

    def test_a_corpus_in_the_project_folder_itself_is_converted_in_place(self) -> None:
        before = self.tree(self.folder)
        self.legacy_corpus(self.folder, "projekt", self.folder)
        report = self.ok("migrate")
        self.assertEqual(report["migrated"], [{"name": "projekt", "from": str(self.folder), "to": str(self.folder)}])
        self.assertTrue(self.folder.is_dir())
        self.assertFalse((self.box.root / "Wissen" / "projekt").exists())
        self.assertEqual(self.tree(self.folder), before)  # no original moved, changed or added
        for name in wiki.PAGE_DIRS:
            self.assertFalse((self.folder / name).exists(), name)
        self.assertEqual(self.ok("sync", "--wiki", "projekt", "--no-pii")["files"], 5)
        self.assertEqual(self.ok("list")["wikis"][0]["pages"], 0)  # the project's own .md files are no pages
        self.assertNotIn("vertrag", (self.folder / "index.md").read_text(encoding="utf-8"))
        self.assertNotIn("kind", json.loads(self.box.registry.read_text(encoding="utf-8"))["wikis"]["projekt"])

    def test_a_wiki_folder_with_more_than_the_generated_layout_or_outside_home_stays(self) -> None:
        extra = self.folder / ".wiki"
        self.legacy_corpus(extra, "mehr", self.folder)
        (extra / "eigene-notiz.txt").write_text("meins\n", encoding="utf-8")
        outside = Path(tempfile.mkdtemp(prefix="wiki-share-")).resolve()
        self.addCleanup(shutil.rmtree, outside, True)
        (outside / "akten").mkdir()
        (outside / "akten" / "a.md").write_text("# A\n", encoding="utf-8")
        self.legacy_corpus(outside / "akten" / ".wiki", "share", outside / "akten")
        moved = {row["name"]: row for row in self.ok("migrate")["migrated"]}
        self.assertEqual(moved["mehr"]["to"], str(extra))
        self.assertEqual(moved["share"]["to"], str(outside / "akten" / ".wiki"))
        self.assertTrue((extra / "eigene-notiz.txt").is_file())
        self.assertTrue((outside / "akten" / ".wiki" / "collection.json").is_file())

    # B2 / N4 --------------------------------------------------------------------------------------

    def test_init_refuses_a_folder_that_is_not_empty_and_keeps_the_users_files(self) -> None:
        full = self.box.root / "voll"
        full.mkdir()
        (full / "brief.docx").write_bytes(b"x")
        report = self.fail("init", str(full), "--name", "voll")
        self.assertEqual(report["reason"], "not_empty")
        self.assertEqual(sorted(path.name for path in full.iterdir()), ["brief.docx"])
        self.assertNotIn("voll", json.loads(self.box.registry.read_text(encoding="utf-8")).get("wikis", {}))
        empty = self.box.root / "leer"
        empty.mkdir()
        (empty / ".DS_Store").write_bytes(b"")
        self.assertEqual(self.ok("init", str(empty), "--name", "leer")["path"], str(empty))
        # A collection never overwrites an index.md it did not write.
        (empty / "index.md").write_text("# Von Hand\n", encoding="utf-8")
        self.assertEqual(self.box.run("reindex", "--wiki", "leer").returncode, 0)
        self.ok("source", "add", str(self.folder / "vertrag.md"), "--wiki", "leer", "--no-pii")
        self.assertEqual((empty / "index.md").read_text(encoding="utf-8"), "# Von Hand\n")

    def test_the_storage_location_is_never_a_source_and_is_left_out_of_one_around_it(self) -> None:
        storage = self.folder / "wissen"
        self.ok("init", str(storage), "--name", "akten")
        for source in (storage, storage / "sources"):
            self.assertEqual(self.fail("source", "add", str(source), "--wiki", "akten")["reason"], "inside_source")
        # The folder around it is fine; the storage location is left out, also through a symlink.
        link = self.box.root / "verknuepft"
        link.symlink_to(self.folder, target_is_directory=True)
        (storage / "sources" / "seite.md").write_text("---\ntype: source\n---\nSeite\n", encoding="utf-8")
        report = self.ok("source", "add", str(link), "--wiki", "akten", "--no-pii")
        self.assertEqual(report["collection"]["files"], 5)
        self.assertNotIn("seite.md", self.names("akten"))
        self.assertNotIn("index.md", self.names("akten"))

    # I2 -------------------------------------------------------------------------------------------

    def test_the_home_folder_does_not_preselect_every_on_demand_collection(self) -> None:
        self.ok("init", "--name", "anfrage", "--search", "on-demand")
        report = self.ok("chat", "--session", "h", "--dir", str(self.box.root))
        self.assertEqual([row["name"] for row in report["collections"] if row["on"]], [])
        report = self.ok("chat", "--session", "w", "--dir", str(self.box.root / "Wissen"))
        self.assertEqual([row["name"] for row in report["collections"] if row["on"]], ["anfrage"])

    # I3 / N8 --------------------------------------------------------------------------------------

    def test_every_failure_answers_with_a_reason_in_json(self) -> None:
        self.ok("init", "--name", "akten")
        cases = [
            (("files", "--wiki", "akten", "--status", "kaputt"), "other"),        # argparse
            (("frobnicate",), "other"),                                          # unknown command
            (("files", "--wiki", "gibts-nicht"), "unknown"),
            (("chat", "--session", "s", "--set", "gibts-nicht", "--on"), "unknown"),
            (("init", "--name", "a/b"), "invalid_name"),
            (("init", str(self.box.root / "anders"), "--name", "akten"), "exists"),
            (("rename", "akten", "akten"), "exists"),
            (("source", "set", str(self.folder), "--wiki", "akten"), "not_source"),
            (("source", "remove", str(self.folder), "--wiki", "akten"), "not_source"),
            (("source", "add", str(self.box.root / "fehlt"), "--wiki", "akten"), "unreachable"),
        ]
        for args, reason in cases:
            done = self.box.run(*args, "--json")
            self.assertNotEqual(done.returncode, 0, args)
            report = json.loads(done.stdout)
            self.assertEqual((report["reason"], report["code"]), (reason, done.returncode), args)
            self.assertTrue(report["error"], args)
        (self.box.root / "Wissen" / "akten" / ".wiki-policy.json").write_text(
            json.dumps({"default": {"write": False}}), encoding="utf-8")
        self.assertEqual(self.fail("summaries", "--wiki", "akten", "--kinds", "pdf", code=3)["reason"], "no_permission")
        shutil.rmtree(self.box.root / "Wissen" / "akten")
        self.assertEqual(self.fail("files", "--wiki", "akten")["reason"], "unreachable")

    def test_an_unexpected_exception_is_json_too(self) -> None:
        self.ok("init", "--name", "akten")
        (self.box.root / "Wissen" / "akten" / "log.md").unlink()
        (self.box.root / "Wissen" / "akten" / "log.md").mkdir()  # status reads it and fails
        report = self.fail("status", "--wiki", "akten", code=1)
        self.assertEqual(report["reason"], "other")
        self.assertIn("unexpected error", report["error"])

    # I4 -------------------------------------------------------------------------------------------

    def test_a_migrated_wiki_gets_its_sources_from_the_import_manifests(self) -> None:
        root = self.box.wiki("notizen", "alt")
        self.ok("source", "add", str(self.folder / "unter"), "--wiki", str(root), "--no-pii")
        self.ok("source", "add", str(self.folder / "tool.py"), "--wiki", str(root), "--no-pii")
        self.ok("source", "add", str(self.folder / "unter" / "protokoll.txt"), "--wiki", str(root), "--no-pii")
        (root / "collection.json").unlink()
        data = json.loads(self.box.registry.read_text(encoding="utf-8"))
        data.setdefault("wikis", {})["notizen"] = {"path": str(root), "scope": "private", "kind": "wiki"}
        self.box.write(self.box.registry, data)
        self.ok("migrate")
        rows = self.ok("sources", "--wiki", "notizen")["sources"]
        self.assertEqual([(row["path"], row["file"], row["recursive"]) for row in rows],
                         [(str(self.folder / "unter"), False, True), (str(self.folder / "tool.py"), True, True)])
        self.assertNotIn("kind", json.loads(self.box.registry.read_text(encoding="utf-8"))["wikis"]["notizen"])
        self.assertEqual(self.ok("sync", "--wiki", "notizen", "--no-pii")["removed"], [])

    # I5 -------------------------------------------------------------------------------------------

    def test_parallel_switches_in_one_chat_lose_nothing(self) -> None:
        names = [f"s{number}" for number in range(8)]
        for name in names:
            self.ok("init", "--name", name, "--search", "on-demand")
        procs = [subprocess.Popen([sys.executable, str(SCRIPT), "chat", "--session", "p", "--dir", str(self.box.work),
                                   "--set", name, "--on", "--json"], cwd=self.box.work, env=self.box.env,
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE) for name in names]
        for proc in procs:
            out, err = proc.communicate()
            self.assertEqual(proc.returncode, 0, err)
        report = self.ok("chat", "--session", "p")
        self.assertEqual(sorted(row["name"] for row in report["collections"] if row["on"]), names)
        chats = self.box.root / ".config" / "opencode" / "llm-wiki-chats"
        self.assertEqual(sorted(path.name for path in chats.iterdir()), ["p.json"])

    def test_a_stale_lock_is_taken_over(self) -> None:
        self.ok("init", "--name", "akten")
        lock = self.box.root / ".config" / "opencode" / "llm-wiki-chats" / "q.lock"
        lock.parent.mkdir(parents=True, exist_ok=True)
        lock.write_text("1", encoding="utf-8")
        old = os.stat(lock).st_mtime - 3600
        os.utime(lock, (old, old))
        self.ok("chat", "--session", "q", "--set", "akten", "--off")
        self.assertFalse(lock.exists())

    # I7 -------------------------------------------------------------------------------------------

    def test_list_reads_stored_counts_and_pages_skip_the_cache(self) -> None:
        self.ok("init", "--name", "akten")
        root = self.box.root / "Wissen" / "akten"
        self.ok("source", "add", str(self.folder), "--wiki", "akten", "--no-pii")
        self.ok("summaries", "--wiki", "akten", "--kinds", "text")
        (root / ".wiki-cache" / "parsed" / "x.md").parent.mkdir(parents=True, exist_ok=True)
        (root / ".wiki-cache" / "parsed" / "x.md").write_text("# nicht zählen\n", encoding="utf-8")
        self.assertEqual(wiki.count_pages(root), 0)
        with mock.patch.dict(os.environ, {"LLM_WIKI_REGISTRY": str(self.box.registry), "HOME": str(self.box.root)}), \
                mock.patch.object(wiki, "Page", side_effect=AssertionError("pages read")):
            counts = wiki.stored_counts(root)
        self.assertEqual(counts, {"files": 5, "pages": 0, "counts": {"ok": 0, "old": 0, "miss": 3, "none": 2}})
        row = self.ok("list")["wikis"][0]
        self.assertEqual((row["files"], row["pages"], row["counts"]["miss"]), (5, 0, 3))
        # A page written since: counted, and the status read anew.
        (root / "sources" / "vertrag.md").write_text(
            f"---\ntype: source\nraw: {self.folder / 'vertrag.md'}\nupdated: 2999-01-01\n---\nText\n", encoding="utf-8")
        row = self.ok("list")["wikis"][0]
        self.assertEqual((row["pages"], row["counts"]["ok"], row["counts"]["miss"]), (1, 1, 2))

    # N1 -------------------------------------------------------------------------------------------

    def test_narrowing_an_inner_source_removes_what_the_outer_one_does_not_take(self) -> None:
        self.ok("init", "--name", "akten")
        (self.folder / "unter" / "tabelle.csv").write_text("a;b\n", encoding="utf-8")
        self.ok("source", "add", str(self.folder), "--wiki", "akten", "--types", "only", "--kinds", "text", "--no-pii")
        self.ok("source", "add", str(self.folder / "unter"), "--wiki", "akten", "--no-pii")
        self.assertIn("tabelle.csv", self.names("akten"))
        self.ok("source", "set", str(self.folder / "unter"), "--wiki", "akten", "--types", "only", "--kinds", "pdf",
                "--no-pii")
        names = self.names("akten")
        self.assertNotIn("tabelle.csv", names)   # the outer source takes text only
        self.assertIn("protokoll.txt", names)    # the outer source still takes this one
        self.ok("source", "remove", str(self.folder / "unter"), "--wiki", "akten", "--no-pii")
        self.assertIn("protokoll.txt", self.names("akten"))

    # N2 -------------------------------------------------------------------------------------------

    def test_names_in_either_unicode_form_are_the_same(self) -> None:
        composed = unicodedata.normalize("NFC", "Prüfung")
        decomposed = unicodedata.normalize("NFD", "Prüfung")
        self.assertNotEqual(composed, decomposed)
        self.ok("init", "--name", decomposed)
        self.assertEqual([row["name"] for row in self.ok("list")["wikis"]], [composed])
        self.ok("source", "add", str(self.folder / "vertrag.md"), "--wiki", decomposed, "--no-pii")
        report = self.ok("chat", "--session", "u", "--dir", str(self.box.work), "--set", decomposed, "--off")
        self.assertEqual([row["on"] for row in report["collections"]], [False])
        self.assertEqual(self.fail("init", "--name", decomposed, str(self.box.root / "anders"))["reason"], "exists")

    # Panel ------------------------------------------------------------------------------------------

    def test_the_panel_snapshot_is_written_outside_the_collection(self) -> None:
        self.ok("init", "--name", "akten")
        root = self.box.root / "Wissen" / "akten"
        self.ok("source", "add", str(self.folder), "--wiki", "akten", "--no-pii")
        out = self.box.root / "tmp" / "panel.html"
        done = self.box.run("dashboard", "--wiki", "akten", "--refresh", "0", "--out", str(out))
        self.assertEqual(done.returncode, 0, done.stderr)
        data = json.loads(out.with_suffix(".json").read_text(encoding="utf-8"))
        self.assertEqual((data["name"], data["kpis"]["files"]), ("akten", 5))
        self.assertFalse((root / ".wiki-cache" / "dashboard.json").exists())
        self.assertNotIn(str(root), out.read_text(encoding="utf-8").split("<main>")[0])


if __name__ == "__main__":
    unittest.main()
