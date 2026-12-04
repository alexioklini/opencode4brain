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

    def test_pending_names_imports_without_a_source_page(self) -> None:
        root = self.box.root / "wiki"
        self.json("init", str(root), "--name", "notizen")
        src = self.box.root / "quellen"
        src.mkdir()
        for name in ("a", "b"):
            (src / f"{name}.md").write_text(f"# {name}\n", encoding="utf-8")
        self.json("import", str(src), "--wiki", "notizen", "--no-pii")
        (root / "sources" / "a.md").write_text(
            f"---\ntitle: A\ntype: source\nraw: {src / 'a.md'}\n---\n# A\n", encoding="utf-8")
        data = self.json("pending", "--wiki", "notizen")
        self.assertEqual((data["imported"], data["with_page"]), (2, 1))
        self.assertEqual([r["name"] for r in data["pending"]], ["b.md"])
        self.assertNotEqual(self.box.run("pending", "--wiki", "notizen-x").returncode, 0)

    def test_reason_codes(self) -> None:
        self.assertEqual(corpus.reason("OCR is switched off (ocr.mode = reject). To read scans …"), "scan")
        self.assertEqual(corpus.reason("markitdown produced no text (scanned PDF?)."), "scan")
        self.assertEqual(corpus.reason("OCR produced no text."), "ocr")
        self.assertEqual(corpus.reason("no text"), "empty")
        self.assertEqual(corpus.reason("Traceback: zipfile.BadZipFile"), "error")


if __name__ == "__main__":
    unittest.main()
