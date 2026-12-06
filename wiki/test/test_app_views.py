"""What the Brain-Agent app reads: a corpus's folders, a wiki's imports without a page, and why a
file gave no text as a fixed code."""
import json
import sys
import unittest
from pathlib import Path

from test_wiki_lists import Sandbox

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "skills" / "llm-wiki" / "scripts"))
import corpus  # noqa: E402


class AppViewsTest(unittest.TestCase):
    def setUp(self) -> None:
        self.box = Sandbox()
        self.box.write(self.box.registry, {"permissions": {"create": True}})

    def json(self, *args: str) -> dict:
        done = self.box.run(*args, "--json")
        self.assertEqual(done.returncode, 0, done.stderr)
        return json.loads(done.stdout)

    def test_sources_counts_files_per_folder_and_sees_what_is_offline(self) -> None:
        folder = self.box.root / "akte"
        (folder / "sub").mkdir(parents=True)
        (folder / "a.md").write_text("# A\n", encoding="utf-8")
        (folder / "sub" / "b.txt").write_text("B\n", encoding="utf-8")
        other = self.box.root / "mails"
        other.mkdir()
        (other / "c.md").write_text("# C\n", encoding="utf-8")
        self.json("init", str(folder / ".wiki"), "--corpus", "--name", "akte")
        self.json("import", str(folder), "--wiki", "akte", "--no-pii")
        self.json("import", str(other), "--wiki", "akte", "--no-pii")
        rows = {Path(r["path"]).name: r for r in self.json("sources", "--wiki", "akte")["sources"]}
        self.assertEqual((rows["akte"]["files"], rows["akte"]["reachable"]), (2, True))
        self.assertEqual(rows["mails"]["files"], 1)
        (other / "c.md").unlink()
        other.rmdir()
        rows = {Path(r["path"]).name: r for r in self.json("sources", "--wiki", "akte")["sources"]}
        self.assertFalse(rows["mails"]["reachable"])

    def test_pending_names_files_meant_for_a_summary_and_changed_ones(self) -> None:
        root = self.box.root / "wiki"
        self.json("init", str(root), "--name", "notizen")
        src = self.box.root / "quellen"
        src.mkdir()
        for name in ("a", "b", "c"):
            (src / f"{name}.md").write_text(f"# {name}\n", encoding="utf-8")
        (src / "d.py").write_text("x = 1\n", encoding="utf-8")
        self.json("source", "add", str(src), "--wiki", "notizen", "--no-pii")
        (root / "sources" / "a.md").write_text(
            f"---\ntitle: A\ntype: source\nraw: {src / 'a.md'}\nupdated: 2999-01-01\n---\n# A\n", encoding="utf-8")
        (root / "sources" / "c.md").write_text(
            f"---\ntitle: C\ntype: source\nraw: {src / 'c.md'}\nupdated: 2000-01-01\n---\n# C\n", encoding="utf-8")
        status = lambda data: {row["name"]: row["status"] for row in data["files"]}  # noqa: E731
        self.assertEqual(status(self.json("files", "--wiki", "notizen")),
                         {"a.md": "ok", "b.md": "none", "c.md": "old", "d.py": "none"})
        self.assertEqual(self.json("summaries", "--wiki", "notizen", "--kinds", "text"), {
            "wiki": str(root), "kinds": ["text"], "files": []})
        self.assertEqual(self.json("summaries", "--wiki", "notizen", "--pick", str(src / "d.py"))["files"],
                         [str(src / "d.py")])
        data = self.json("files", "--wiki", "notizen")
        self.assertEqual(status(data), {"a.md": "ok", "b.md": "miss", "c.md": "old", "d.py": "miss"})
        self.assertEqual(data["counts"], {"ok": 1, "old": 1, "miss": 2, "none": 0})
        self.assertEqual([r["status"] for r in data["files"]], ["old", "miss", "miss", "ok"])
        row = next(r for r in data["files"] if r["name"] == "a.md")
        self.assertEqual((row["kind"], row["page"], row["summarized"]), ("text", "sources/a.md", "2999-01-01"))
        self.assertRegex(row["modified"], r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d$")
        pending = [r["name"] for r in self.json("pending", "--wiki", "notizen")["files"]]
        self.assertEqual((pending[0], sorted(pending[1:])), ("c.md", ["b.md", "d.py"]))
        self.assertEqual(self.json("summaries", "--wiki", "notizen", "--kinds", "")["kinds"], [])
        self.json("summaries", "--wiki", "notizen", "--kinds", "text")
        self.assertTrue(self.json("status", "--wiki", "notizen")["last_sync"].startswith("20"))
        only = self.json("files", "--wiki", "notizen", "--status", "miss", "--query", "py")
        self.assertEqual((only["total"], [r["name"] for r in only["files"]]), (1, ["d.py"]))
        self.json("summaries", "--wiki", "notizen", "--kinds", "none", "--unpick", str(src / "d.py"))
        self.assertEqual(status(self.json("files", "--wiki", "notizen"))["d.py"], "none")
        one = self.json("summary", "--wiki", "notizen", "--file", str(src / "a.md"))
        self.assertEqual((one["status"], one["page"], one["title"], one["markdown"]), ("ok", "sources/a.md", "A", "# A\n"))
        self.assertEqual(self.json("summary", "--wiki", "notizen", "--file", str(src / "b.md"))["markdown"], "")
        self.assertEqual(self.box.run("summaries", "--wiki", "notizen", "--kinds", "bilder").returncode, 2)
        self.assertNotEqual(self.box.run("pending", "--wiki", "notizen-x").returncode, 0)

    def test_reason_codes(self) -> None:
        self.assertEqual(corpus.reason("OCR is switched off (ocr.mode = reject). To read scans …"), "scan")
        self.assertEqual(corpus.reason("markitdown produced no text (scanned PDF?)."), "scan")
        self.assertEqual(corpus.reason("OCR produced no text."), "ocr")
        self.assertEqual(corpus.reason("no text"), "empty")
        self.assertEqual(corpus.reason("Traceback: zipfile.BadZipFile"), "error")


if __name__ == "__main__":
    unittest.main()
