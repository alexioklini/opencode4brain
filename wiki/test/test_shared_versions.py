"""One Markdown version per original: the wiki refers to what the office-files skill of
opencode4brain keeps in `.opencode/files`, and that skill's helper refers to what a corpus holds."""
import hashlib
import json
import os
import shutil
import stat
import subprocess
import sys
import time
import unittest
from pathlib import Path

from test_wiki_lists import SCRIPT, Sandbox

DOC2MD = Path(__file__).resolve().parents[2] / "skills" / "office-files" / "scripts" / "doc2md.py"
# Stands in for markitdown: writes what it was asked to convert.
FAKE = "#!/usr/bin/env python3\nimport sys, pathlib\npathlib.Path(sys.argv[3]).write_text('# converted ' + pathlib.Path(sys.argv[1]).name + '\\n', encoding='utf-8')\n"


@unittest.skipIf(os.name == "nt", "the stand-in for markitdown is a script with a shebang")
class SharedVersionsTest(unittest.TestCase):
    def setUp(self) -> None:
        self.box = box = Sandbox()
        self.addCleanup(shutil.rmtree, box.root, ignore_errors=True)
        config = box.root / ".config" / "opencode"
        box.env.update(XDG_CONFIG_HOME=str(box.root / ".config"), XDG_CACHE_HOME=str(box.root / ".cache"),
                       OPENCODE_PYTHON_ENV=str(box.root / "no-env"))
        # Both skills as the plugins install them.
        (config / "skills" / "office-files" / "scripts").mkdir(parents=True)
        shutil.copy(DOC2MD, config / "skills" / "office-files" / "scripts" / "doc2md.py")
        shutil.copytree(SCRIPT.parent, config / "skills" / "llm-wiki" / "scripts")
        self.doc2md = config / "skills" / "office-files" / "scripts" / "doc2md.py"
        fake = box.root / "markitdown"
        fake.write_text(FAKE, encoding="utf-8")
        fake.chmod(fake.stat().st_mode | stat.S_IXUSR)
        box.env["MARKITDOWN_BIN"] = str(fake)

        self.folder = box.root / "akten"
        self.folder.mkdir()
        self.original = self.folder / "Angebot Huber.docx"
        self.original.write_bytes(b"PK first state")
        self.corpus = box.root / "korpus"
        self.assertEqual(box.run("init", str(self.corpus), "--corpus", "--name", "akten").returncode, 0)
        self.assertEqual(box.run("use", "akten").returncode, 0)

    def digest(self) -> str:
        return hashlib.sha256(self.original.read_bytes()).hexdigest()[:8]

    def beside(self) -> Path:
        return self.folder / ".opencode" / "files" / f"Angebot Huber.{self.digest()}.md"

    def run_json(self, *args: str):
        result = self.box.run(*args, "--json")
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        return json.loads(result.stdout)

    def text(self) -> str:
        rows = self.run_json("files")["files"]
        self.assertEqual([row["name"] for row in rows], ["Angebot Huber.docx"])
        return rows[0]["text"]

    def helper(self) -> dict:
        result = subprocess.run([sys.executable, str(self.doc2md), str(self.original), "--json"],
                                env=self.box.env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def parsed(self) -> list[str]:
        folder = self.corpus / ".wiki-cache" / "parsed"
        return sorted(path.name for path in folder.iterdir()) if folder.is_dir() else []

    def test_a_version_beside_the_file_is_referred_to_and_not_converted_again(self) -> None:
        self.beside().parent.mkdir(parents=True)
        self.beside().write_text("# Angebot\n\nvom Skill umgewandelt\n", encoding="utf-8")
        report = self.run_json("import", str(self.folder))
        self.assertEqual((report["counts"]["converted"], report["counts"]["shared"], report["counts"]["errors"]), (1, 1, 0))
        self.assertEqual(self.text(), str(self.beside()))
        self.assertEqual(self.parsed(), [], "a second version was written")
        self.assertIn("Text:     " + str(self.beside()), self.box.run("search", "angebot").stdout)
        self.assertIn("Angebot Huber.docx — Angebot", (self.corpus / "index.md").read_text(encoding="utf-8"))
        self.assertEqual(self.run_json("sync")["sources"][0]["hashed"], 0)
        self.assertEqual(self.text(), str(self.beside()))

    def test_the_helper_refers_to_the_text_a_corpus_already_holds(self) -> None:
        self.run_json("import", str(self.folder))
        held = self.corpus / ".wiki-cache" / "parsed" / f"Angebot Huber.{self.digest()}.md"
        self.assertEqual(self.text(), str(held))
        info = self.helper()
        self.assertEqual((info["markdown"], info["where"]), (str(held), "wiki"))
        self.assertFalse((self.folder / ".opencode").exists(), "a second version was written")

    def test_a_changed_original_is_converted_where_its_version_lay(self) -> None:
        self.beside().parent.mkdir(parents=True)
        old = self.beside()
        old.write_text("# Angebot alt\n", encoding="utf-8")
        self.run_json("import", str(self.folder))
        time.sleep(0.01)
        self.original.write_bytes(b"PK second state, longer")
        self.run_json("sync")
        self.assertEqual(self.text(), str(self.beside()))
        self.assertEqual(self.beside().read_text(encoding="utf-8"), "# converted Angebot Huber.docx\n")
        self.assertFalse(old.exists(), "the stale version is left")
        self.assertEqual(self.parsed(), [])
        # And the other way round: the helper notices first, the corpus follows.
        time.sleep(0.01)
        self.original.write_bytes(b"PK third state, longer still")
        stale = self.text()
        (self.beside()).write_text("# vom Skill, dritter Stand\n", encoding="utf-8")
        self.run_json("sync")
        self.assertNotEqual(self.text(), stale)
        self.assertEqual(self.text(), str(self.beside()))

    def test_a_version_that_was_removed_is_made_again_and_a_gone_original_is_dropped(self) -> None:
        self.beside().parent.mkdir(parents=True)
        self.beside().write_text("# Angebot\n", encoding="utf-8")
        self.run_json("import", str(self.folder))
        shutil.rmtree(self.folder / ".opencode")
        self.run_json("sync")
        self.assertEqual(self.text(), str(self.corpus / ".wiki-cache" / "parsed" / f"Angebot Huber.{self.digest()}.md"))

        # A version beside a file is the skill's: the corpus never deletes there.
        other = self.folder / "Bericht.docx"
        other.write_bytes(b"PK report")
        version = self.folder / ".opencode" / "files" / f"Bericht.{hashlib.sha256(b'PK report').hexdigest()[:8]}.md"
        version.parent.mkdir(parents=True)
        version.write_text("# Bericht\n", encoding="utf-8")
        self.run_json("sync")
        self.assertEqual(len(self.run_json("files")["files"]), 2)
        other.unlink()
        report = self.run_json("sync")
        self.assertEqual(report["removed"], [str(other)])
        self.assertEqual([row["name"] for row in self.run_json("files")["files"]], ["Angebot Huber.docx"])
        self.assertTrue(version.exists())


if __name__ == "__main__":
    unittest.main()
