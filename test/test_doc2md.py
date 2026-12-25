"""doc2md.py as built (dist/skills/office-files/scripts), with small sample files per format.

Run with the Python of the office environment, after `node build.mjs`:
    <python-env>/venv/bin/python -m unittest test/test_doc2md.py
`node test/office.e2e.mjs` sets up an environment from the packages and runs this.
"""

from __future__ import annotations

import contextlib
import io
import json
import os
import stat
import subprocess
import sys
import tempfile
import types
import unittest
import zipfile
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent.parent / "dist" / "skills" / "office-files" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import doc2md  # noqa: E402

ODF = ('<?xml version="1.0"?><office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" '
       'xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" '
       'xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0"><office:body>%s</office:body></office:document-content>')


def opendocument(path: Path, body: str) -> None:
    with zipfile.ZipFile(path, "w") as archive:
        archive.writestr("content.xml", ODF % body)


SCANS = Path(__file__).resolve().parent.parent / "skills" / "office-files" / "scripts" / "doc2md.py"


class Doc2mdTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        base = Path(self.temp.name).resolve()
        self.work = base / "work"
        self.work.mkdir()
        self.env = {"XDG_CONFIG_HOME": str(base / "config"), "XDG_CACHE_HOME": str(base / "cache")}
        self.before = {key: os.environ.get(key) for key in self.env}
        os.environ.update(self.env)
        self.addCleanup(self.restore)

    def restore(self) -> None:
        for key, value in self.before.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value
        sys.modules.pop("wiki", None)

    def run_script(self, *args: str) -> tuple[int, list[str], str]:
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = doc2md.main([str(arg) for arg in args])
        return code, out.getvalue().splitlines(), err.getvalue()

    def store(self, folder: Path | None = None) -> Path:
        return (folder or self.work) / ".opencode" / "files"

    def docx(self, name: str = "Angebot Huber.docx", text: str = "Kundin: Frau Dr. Sabine Gruber") -> Path:
        import docx
        document = docx.Document()
        document.add_heading("Angebot", 1)
        document.add_paragraph(text)
        path = self.work / name
        document.save(path)
        return path

    def test_every_format_gives_a_version_named_after_the_checksum(self) -> None:
        import openpyxl
        from pptx import Presentation
        from reportlab.pdfgen import canvas

        word = self.docx()
        book = openpyxl.Workbook()
        book.active.title = "Kunden"
        book.active.append(["Nr", "Name"])
        book.active.append([1, "Brandstetter"])
        book.save(self.work / "kunden.xlsx")
        slides = Presentation()
        slides.slides.add_slide(slides.slide_layouts[0]).shapes.title.text = "Quartal drei"
        slides.save(self.work / "folien.pptx")
        page = canvas.Canvas(str(self.work / "bericht.pdf"))
        page.drawString(72, 720, "Bericht an Lukas Maier")
        page.save()
        (self.work / "brief.rtf").write_text(r"{\rtf1\ansi Sehr geehrte Frau Gruber,\par anbei.}", encoding="utf-8")
        opendocument(self.work / "text.odt", '<office:text><text:h text:outline-level="2">Titel</text:h>'
                     '<text:p>Erster<text:s text:c="2"/>Absatz</text:p></office:text>')
        opendocument(self.work / "tabelle.ods", '<office:spreadsheet><table:table table:name="Umsatz"><table:table-row>'
                     '<table:table-cell><text:p>Jahr</text:p></table:table-cell><table:table-cell><text:p>Summe</text:p></table:table-cell>'
                     '</table:table-row><table:table-row><table:table-cell><text:p>2026</text:p></table:table-cell>'
                     '<table:table-cell table:number-columns-repeated="3"/></table:table-row></table:table></office:spreadsheet>')
        opendocument(self.work / "vortrag.odp", '<office:presentation><draw:page draw:name="Start"><draw:frame><draw:text-box>'
                     '<text:p>Willkommen</text:p></draw:text-box></draw:frame></draw:page></office:presentation>')

        expected = {
            "Angebot Huber.docx": "Kundin: Frau Dr. Sabine Gruber", "kunden.xlsx": "| 1 | Brandstetter |", "folien.pptx": "Quartal drei",
            "bericht.pdf": "Bericht an Lukas Maier", "brief.rtf": "Sehr geehrte Frau Gruber,", "text.odt": "## Titel\n\nErster  Absatz",
            "tabelle.ods": "## Umsatz\n\n| Jahr | Summe |\n| --- | --- |\n| 2026 |  |", "vortrag.odp": "## Start\n\nWillkommen",
        }
        code, lines, err = self.run_script(*[self.work / name for name in expected])
        self.assertEqual((code, err), (0, ""))
        self.assertEqual(len(lines), len(expected), "one line per file and nothing else on stdout")
        for (name, content), line in zip(expected.items(), lines):
            version = Path(line)
            digest = doc2md.file_sha256(self.work / name)[:8]
            self.assertEqual(version, self.store() / f"{Path(name).stem}.{digest}.md")
            self.assertIn(content, version.read_text(encoding="utf-8"), name)
        self.assertEqual(lines[0], str(self.store() / f"Angebot Huber.{doc2md.file_sha256(word)[:8]}.md"))

    def test_a_version_that_is_there_is_used_and_not_written_again(self) -> None:
        word = self.docx()
        _, (first,), _ = self.run_script(word)
        Path(first).write_text("kept\n", encoding="utf-8")
        code, lines, _ = self.run_script(word, "--json")
        info = json.loads(lines[0])
        self.assertEqual((code, info["markdown"], info["cached"], info["where"]), (0, first, True, "files"))
        self.assertEqual(Path(first).read_text(encoding="utf-8"), "kept\n")
        self.assertEqual(doc2md.lookup(word), Path(first))
        self.assertTrue(doc2md.in_store(Path(first)))
        self.assertFalse(doc2md.in_store(self.work / ".wiki-cache" / "parsed" / "x.12345678.md"))
        # --force converts again.
        self.run_script(word, "--force")
        self.assertIn("Sabine Gruber", Path(first).read_text(encoding="utf-8"))

    def test_the_index_spares_reading_an_unchanged_original(self) -> None:
        word = self.docx()
        self.run_script(word)
        index = json.loads((self.store() / "index.json").read_text(encoding="utf-8"))
        self.assertEqual(index["folder"], str(self.work))
        self.assertEqual(index["files"][word.name][2], doc2md.file_sha256(word))
        real = doc2md.file_sha256
        doc2md.file_sha256 = lambda *args, **kwargs: self.fail("the original was read again")
        try:
            self.assertEqual(self.run_script(word)[0], 0)
        finally:
            doc2md.file_sha256 = real

    def test_stale_versions_and_versions_without_original_are_removed(self) -> None:
        word = self.docx()
        other = self.docx("Angebot Huber.rtf.docx", "anderes")   # another original, never converted
        _, (old,), _ = self.run_script(word)
        (self.store() / "notiz.txt").write_text("not ours", encoding="utf-8")
        self.docx(text="Kundin: Frau Mag. Petra Novak")          # the original changes
        _, (new,), _ = self.run_script(word)
        self.assertNotEqual(old, new)
        self.assertFalse(Path(old).exists(), "the stale version is left")
        self.assertIn("Petra Novak", Path(new).read_text(encoding="utf-8"))
        self.assertTrue((self.store() / "notiz.txt").exists(), "a foreign file was removed")

        # The original goes: the next call in this folder, whatever it is about, removes its version.
        word.unlink()
        (self.store() / "notiz.txt").unlink()
        code, lines, _ = self.run_script(other)
        self.assertEqual(code, 0)
        self.assertEqual(sorted(item.name for item in self.store().iterdir()), sorted(["index.json", Path(lines[0]).name]))
        self.assertNotIn(word.name, json.loads((self.store() / "index.json").read_text(encoding="utf-8"))["files"])

        # Nothing left to keep: the store and an empty .opencode go too.
        other.unlink()
        note = self.work / "notiz.txt"
        note.write_text("text", encoding="utf-8")
        self.assertEqual(self.run_script(note)[1], [str(note)], "a text file is its own text")
        self.assertFalse((self.work / ".opencode").exists())

    def test_what_cannot_be_read_says_why(self) -> None:
        from reportlab.pdfgen import canvas
        scan = canvas.Canvas(str(self.work / "scan.pdf"))
        scan.rect(10, 10, 100, 100)
        scan.save()
        (self.work / "alt.ppt").write_bytes(b"\xd0\xcf\x11\xe0")
        (self.work / "kaputt.docx").write_bytes(b"not a zip")
        code, lines, err = self.run_script(self.work / "scan.pdf")
        self.assertEqual((code, lines), (7, []))
        self.assertIn("no text in the file", err)
        code, _, err = self.run_script(self.work / "alt.ppt")
        self.assertEqual(code, 4)
        self.assertIn("save it as .pptx", err)
        self.assertEqual(self.run_script(self.work / "kaputt.docx")[0], 2)
        self.assertEqual(self.run_script(self.work / "fehlt.pdf")[0], 2)
        self.assertFalse((self.work / ".opencode").exists(), "a failed conversion left something behind")
        # One bad file does not stop the others.
        code, lines, _ = self.run_script(self.work / "scan.pdf", self.docx())
        self.assertEqual((code, len(lines)), (7, 1))

    @unittest.skipIf(os.name == "nt", "folder permissions work differently on Windows")
    def test_a_folder_that_cannot_be_written_uses_the_users_cache(self) -> None:
        word = self.docx()
        self.work.chmod(stat.S_IRUSR | stat.S_IXUSR)
        self.addCleanup(lambda: self.work.chmod(stat.S_IRWXU))
        code, lines, err = self.run_script(word, "--json")
        info = json.loads(lines[0])
        self.assertEqual((code, info["where"], err), (0, "fallback", ""))
        version = Path(info["markdown"])
        self.assertEqual(version.parent.parent, Path(self.env["XDG_CACHE_HOME"]) / "opencode4brain" / "files")
        self.assertTrue(doc2md.in_store(version))
        self.assertEqual(json.loads(self.run_script(word, "--json")[1][0])["cached"], True)
        self.assertEqual(doc2md.lookup(word), version)
        # The fallback is tidied the same way: it knows its folder from the index.
        self.work.chmod(stat.S_IRWXU)
        word.unlink()
        self.assertEqual(doc2md.cleanup(version.parent), [version.name])
        self.assertFalse(version.parent.exists())

    def test_a_git_project_that_does_not_ignore_the_store_is_pointed_out(self) -> None:
        if subprocess.run(["git", "init", "-q", str(self.work)], capture_output=True).returncode != 0:
            self.skipTest("git is missing")
        word = self.docx()
        code, _, err = self.run_script(word)
        self.assertEqual(code, 0)
        self.assertIn("lies in a Git project that does not ignore it", err)
        self.assertIn("**/.opencode/files/", err)
        self.assertFalse((self.work / ".gitignore").exists(), "the script must not write .gitignore")
        self.assertEqual(self.run_script(word)[2], "", "said once, when the version is made")
        (self.work / ".gitignore").write_text("**/.opencode/files/\n", encoding="utf-8")
        self.assertEqual(self.run_script(word, "--force")[2], "")

    def test_a_file_a_wiki_or_corpus_already_holds_gets_no_second_version(self) -> None:
        word = self.docx()
        digest = doc2md.file_sha256(word)[:8]
        parsed = Path(self.temp.name).resolve() / "corpus" / ".wiki-cache" / "parsed"
        parsed.mkdir(parents=True)
        held = parsed / f"{word.stem}.{digest}.md"
        held.write_text("from the corpus\n", encoding="utf-8")
        scripts = Path(self.env["XDG_CONFIG_HOME"]) / "opencode" / "skills" / "llm-wiki" / "scripts"
        scripts.mkdir(parents=True)
        # What doc2md asks of the wiki's script, and nothing more.
        (scripts / "wiki.py").write_text(
            "import json, os\n"
            "def load_registry(): return {'wikis': {'k': {'path': os.environ['TEST_CORPUS']}}}\n"
            "def text_versions(root): return json.loads(os.environ['TEST_VERSIONS'])\n"
            "def text_version(versions, raw): return versions.get(raw.replace('\\\\', '/').lower(), '')\n", encoding="utf-8")
        os.environ["TEST_CORPUS"] = str(parsed.parent.parent)
        os.environ["TEST_VERSIONS"] = json.dumps({str(word).replace("\\", "/").lower(): str(held)})
        self.addCleanup(lambda: [os.environ.pop(key, None) for key in ("TEST_CORPUS", "TEST_VERSIONS")])
        code, lines, _ = self.run_script(word, "--json")
        info = json.loads(lines[0])
        self.assertEqual((code, info["markdown"], info["where"]), (0, str(held), "wiki"))
        self.assertFalse((self.work / ".opencode").exists(), "a second version was written")
        # The corpus holds the text of an earlier state: that is not this file's version.
        self.docx(text="geändert")
        info = json.loads(self.run_script(word, "--json")[1][0])
        self.assertEqual(info["where"], "files")

    def test_an_outlook_message_keeps_its_attachments_beside_the_version(self) -> None:
        import docx
        attachment = io.BytesIO()
        document = docx.Document()
        document.add_paragraph("Vertrag mit Georg Steiner")
        document.save(attachment)

        class Attachment:
            def __init__(self, name: str, data: bytes) -> None:
                self.longFilename, self.data = name, data

            def getFilename(self) -> str:
                return self.longFilename

        class Message:
            subject, sender, to, cc, date, htmlBody = "Vertrag", "anna@example.at", "bert@example.at", "", "2026-11-29", None
            body = "Anbei der Vertrag."
            attachments = [Attachment("Vertrag.docx", attachment.getvalue()), Attachment("bild.png", b"png")]

            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

        real = sys.modules.get("extract_msg")
        sys.modules["extract_msg"] = types.SimpleNamespace(openMsg=lambda path: Message())
        self.addCleanup(lambda: sys.modules.__setitem__("extract_msg", real) if real else sys.modules.pop("extract_msg", None))
        mail = self.work / "Vertrag Steiner.msg"
        mail.write_bytes(b"msg")
        code, lines, err = self.run_script(mail)
        self.assertEqual((code, err), (0, ""))
        version = Path(lines[0])
        digest = doc2md.file_sha256(mail)[:8]
        self.assertEqual(version, self.store() / f"Vertrag Steiner.{digest}.md")
        text = version.read_text(encoding="utf-8")
        self.assertIn("# Vertrag", text)
        self.assertIn("- **Von:** anna@example.at", text)
        self.assertIn(f"- `Vertrag.docx` - siehe [Vertrag.docx.md](Vertrag Steiner.{digest}/attachments/Vertrag.docx.md)", text)
        self.assertIn("- `bild.png`", text)
        folder = self.store() / f"Vertrag Steiner.{digest}" / "attachments"
        self.assertIn("Georg Steiner", (folder / "Vertrag.docx.md").read_text(encoding="utf-8"))
        # Made by a reader that left out attached mails: made anew. By the one of today: kept.
        meta = self.store() / f"Vertrag Steiner.{digest}" / "meta.json"
        version.write_text("alt", encoding="utf-8")
        self.run_script(mail)
        self.assertEqual(version.read_text(encoding="utf-8"), "alt")
        meta.write_text("{}", encoding="utf-8")
        self.run_script(mail)
        self.assertIn("# Vertrag", version.read_text(encoding="utf-8"))
        # The mail goes: version and attachment folder go with it.
        mail.unlink()
        self.run_script(self.docx())
        self.assertFalse(version.exists() or folder.exists())


    def test_outlook_mail_in_a_mail(self) -> None:
        """A mail attached to the mail fell away without a word (operator, 25.12.2026)."""
        Mail = type("Mail", (types.SimpleNamespace,), {"__enter__": lambda s: s, "__exit__": lambda s, *a: False})

        def message(subject, body, *attachments):
            return Mail(subject=subject, sender="anna@example.at", to="", cc="", date="2026-11-29", htmlBody=None,
                                         body=body, attachments=list(attachments))

        def attached(name, data):
            return types.SimpleNamespace(longFilename=name, data=data, getFilename=lambda: name)

        inner = message("Frist", "Bis 15. Jänner.", attached("a.txt", b"innen"), attached("tief", message("Dritte", "Ganz innen.")))
        outer = message("Angebot", "Anbei.", attached("a.txt", b"aussen"), attached("weiter", inner), attached("web", None))
        real = sys.modules.get("extract_msg")
        sys.modules["extract_msg"] = types.SimpleNamespace(openMsg=lambda path: outer)
        self.addCleanup(lambda: sys.modules.__setitem__("extract_msg", real) if real else sys.modules.pop("extract_msg", None))
        mail = self.work / "angebot.msg"
        mail.write_bytes(b"msg2")
        code, lines, err = self.run_script(mail)
        self.assertEqual((code, err), (0, ""))
        text = Path(lines[0]).read_text(encoding="utf-8")
        for want in ("## Angehängte Mail: Frist", "Bis 15. Jänner.", "- **Anhänge:** a-2.txt", "### Angehängte Mail: Dritte", "Ganz innen.",
                     "- **Nicht lesbare Anhänge:** web", "- `a.txt` - unverändert: ["):
            self.assertIn(want, text)
        folder = Path(lines[0]).with_suffix("") / "attachments"
        self.assertEqual([(folder / n).read_bytes() for n in ("a.txt", "a-2.txt")], [b"aussen", b"innen"])

    def test_eml(self) -> None:
        from email.message import EmailMessage
        inner = EmailMessage()
        inner["From"], inner["Subject"] = "Fritz", "Innen"
        inner.set_content("Kern der Sache")
        mail = EmailMessage()
        mail["From"], mail["To"], mail["Subject"] = "Jörg <j@example.at>", "anna@example.at", "Zählerstand"
        mail["Date"] = "Fri, 25 Dec 2026 10:00:00 +0100"
        mail.set_content("Stand: 5521 kWh")
        mail.add_alternative("<p>Stand: <b>5521</b> kWh</p>", subtype="html")
        mail.add_attachment("Ort;Wert\n", subtype="csv", filename="werte.csv")
        mail.add_attachment(inner)
        file = self.work / "brief.eml"
        file.write_bytes(mail.as_bytes())
        code, lines, err = self.run_script(file)
        self.assertEqual((code, err), (0, ""))
        text = Path(lines[0]).read_text(encoding="utf-8")
        for want in ("# Zählerstand", "- **Von:** Jörg <j@example.at>", "- **Datum:** 2026-12-25 10:00", "## Angehängte Mail: Innen",
                     "Kern der Sache", "- `werte.csv` - unverändert: ["):
            self.assertIn(want, text)
        self.assertEqual(text.count("5521"), 1, "the same text as plain and as HTML: once")
        # an old mail without a charset, a text after the attachment, and a file that is no mail
        file.write_bytes(b"From: a@example.at\nSubject: Alt\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=x\n\n--x\n\nGr\xfc\xdfe oben\n"
                         b"--x\nContent-Type: application/zip; name=p.zip\nContent-Transfer-Encoding: base64\n\nUEsF\n--x\nContent-Type: text/plain\n\nunten\n--x--\n")
        text = Path(self.run_script(file)[1][0]).read_text(encoding="utf-8")
        self.assertIn("Grüße oben", text)
        self.assertIn("unten", text)
        self.assertIn("`p.zip`", text)
        file.write_bytes(b"nur Text")
        code, lines, err = self.run_script(file)
        self.assertEqual((code, lines), (2, []))
        self.assertIn("could not read the mail brief.eml", err)


class Scans(unittest.TestCase):
    """Scans go through the text recognition; here a stand-in that says how large each page picture is."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name).resolve()
        stub = self.dir / "erkennen.py"
        stub.write_text("import json,sys\nfrom PIL import Image\nprint(json.dumps({'ok':True,'pages':[{'text':'' if Image.open(f).size[0]==10 else 'Erkannt %d x %d'%Image.open(f).size,'engine':'t'} for f in sys.argv[2:]]}))", encoding="utf-8")
        self.env = {**os.environ, "DOC2MD_OCR": str(stub)}

    def tearDown(self):
        self.tmp.cleanup()

    def text(self, name, code=0, env=None):
        r = subprocess.run([sys.executable, str(SCANS), str(self.dir / name)], capture_output=True, text=True, encoding="utf-8", env=env or self.env)
        self.assertEqual(r.returncode, code, r.stderr)
        return Path(r.stdout.strip()).read_text(encoding="utf-8") if code == 0 else r.stderr

    def test_tiff_with_pages_pdf_of_pictures_and_mixed(self):
        from PIL import Image
        from pypdf import PdfReader, PdfWriter
        from reportlab.pdfgen.canvas import Canvas

        pages = [Image.new("1", (300, 200), 1), Image.new("1", (10, 10), 1), Image.new("1", (320, 210), 1)]
        pages[0].save(self.dir / "a.tif", save_all=True, append_images=pages[1:], compression="group4")
        got = self.text("a.tif")
        self.assertIn("gelesen: 2 von 3 Seiten", got)
        self.assertIn("Ohne erkannten Text: Seite 2.", got)
        self.assertIn("## Seite 3\n\nErkannt 320 x 210", got)
        pages[0].convert("L").save(self.dir / "b.pdf", "PDF", resolution=72)
        self.assertIn("## Seite 1\n\nErkannt", self.text("b.pdf"))
        c = Canvas(str(self.dir / "t.pdf"))
        c.drawString(72, 720, "Vertrag mit einer eingescannten Anlage, ausreichend Text")
        c.save()
        w = PdfWriter()
        for f in ("t.pdf", "b.pdf"):
            w.add_page(PdfReader(str(self.dir / f)).pages[0])
        w.write(str(self.dir / "c.pdf"))
        got = self.text("c.pdf")
        self.assertIn("Vertrag mit einer", got)
        self.assertIn("# Eingescannte Seiten", got)
        self.assertIn("gelesen: 1 von 2 Seiten", got)
        self.assertIn("## Seite 2", got)
        self.assertNotIn("Eingescannte Seiten", self.text("t.pdf"))

    def test_windows_code_page_does_not_break_the_text(self):
        """win-test, Beta 295: the helper wrote its pipe in cp1252, no scan was read there."""
        from PIL import Image

        (self.dir / "erkennen.py").write_text("import json\nprint(json.dumps({'ok':True,'pages':[{'text':'• Kündigung für Šárka: 5 €','engine':'t'}]}, ensure_ascii=False))", encoding="utf-8")
        Image.new("L", (50, 50), 255).save(self.dir / "w.png")
        self.assertIn("• Kündigung für Šárka: 5 €", self.text("w.png", env={**self.env, "PYTHONIOENCODING": "cp1252", "PYTHONUTF8": "0"}))
        # an answer that is none ends in »no text«, not in a crash
        (self.dir / "erkennen.py").write_text("print('null')", encoding="utf-8")
        Image.new("L", (51, 50), 255).save(self.dir / "v.png")
        self.assertIn("text recognition", self.text("v.png", 7))

    def test_without_recognition_a_scan_says_so(self):
        from PIL import Image

        Image.new("L", (50, 50), 255).save(self.dir / "x.png")
        self.assertIn("text recognition", self.text("x.png", 7, {**os.environ, "DOC2MD_OCR": str(self.dir / "weg.py")}))

    def test_pages_of_a_scan_become_one_pdf(self):
        from PIL import Image
        from pypdf import PdfReader

        for n in (1, 2):
            Image.new("1", (300, 200), 1).save(self.dir / f"s{n}.tif", dpi=(200, 200))
        subprocess.run([sys.executable, str(SCANS.with_name("seiten2pdf.py")), str(self.dir / "s.pdf"), str(self.dir / "s1.tif"), str(self.dir / "s2.tif")], check=True, capture_output=True)
        self.assertEqual(len(PdfReader(str(self.dir / "s.pdf")).pages), 2)


if __name__ == "__main__":
    unittest.main()
