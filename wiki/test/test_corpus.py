"""The file layer of a collection: files of a folder listed and found by name; texts announced to the PII vault."""
import json
import os
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlparse

from test_wiki_lists import Sandbox


class Vault(BaseHTTPRequestHandler):
    """Stands in for the PII vault service: keeps what was announced and released."""
    held: dict[str, str] = {}
    calls: list[tuple[str, object]] = []
    refuse = False

    def answer(self, data: dict, code: int = 200) -> None:
        body = json.dumps(data).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:  # noqa: N802
        if self.headers.get("Authorization") != "Bearer geheim":
            return self.answer({}, 401)
        prefix = parse_qs(urlparse(self.path).query).get("prefix", [""])[0]
        Vault.calls.append(("refs", prefix))
        self.answer({"refs": sorted(ref for ref in Vault.held if ref.startswith(prefix))})

    def do_POST(self) -> None:  # noqa: N802
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.headers.get("Authorization") != "Bearer geheim":
            return self.answer({}, 401)
        if self.path == "/v1/prepare":
            Vault.calls.append(("prepare", [item["ref"] for item in body["items"]]))
            if Vault.refuse:
                return self.answer({"queued": 0, "refused": len(body["items"]), "waiting": 0})
            for item in body["items"]:
                Vault.held[item["ref"]] = item["text"]
            return self.answer({"queued": len(body["items"]), "refused": 0, "waiting": 0})
        Vault.calls.append(("release", body))
        gone = [ref for ref in Vault.held if ref in body.get("refs", [])
                or (body.get("prefix") and ref.startswith(body["prefix"]))]
        for ref in gone:
            del Vault.held[ref]
        self.answer({"released": len(gone)})

    def log_message(self, *args) -> None:
        pass


def serve(test: unittest.TestCase, box: Sandbox) -> None:
    """Starts the stand-in and points the sandbox user at it."""
    Vault.held, Vault.calls, Vault.refuse = {}, [], False
    server = HTTPServer(("127.0.0.1", 0), Vault)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    test.addCleanup(server.server_close)
    test.addCleanup(server.shutdown)
    config = box.root / ".config" / "opencode"
    config.mkdir(parents=True)
    (config / "piivault.url").write_text(f"http://127.0.0.1:{server.server_port}\n", encoding="utf-8")
    (config / "piivault.key").write_text("geheim\n", encoding="utf-8")


class CorpusTest(unittest.TestCase):
    def setUp(self) -> None:
        self.box = box = Sandbox()
        box.env.pop("PII_VAULT_URL", None)
        box.env.pop("PII_VAULT_KEY", None)
        box.env.pop("XDG_CONFIG_HOME", None)
        self.folder = box.root / "akten"
        (self.folder / "vertrag").mkdir(parents=True)
        (self.folder / ".git").mkdir()
        (self.folder / ".git" / "config.txt").write_text("nicht aufnehmen", encoding="utf-8")
        self.write("vertrag/mietvertrag-2025.md", "# Mietvertrag Lindenstraße\n\n## Kündigung\n\nHerr Anton Beispiel kündigt.\n")
        self.write("notiz.txt", "Reisekosten gelten ab Januar.\n")
        self.write("bild.xyz", "unbekannte Art")
        self.corpus = box.root / "korpus"
        result = box.run("init", str(self.corpus), "--corpus", "--name", "akten")  # --corpus: earlier switch, ignored
        self.assertEqual(result.returncode, 0, result.stderr)
        box.env["LLM_WIKI"] = "akten"

    def write(self, rel: str, text: str) -> Path:
        path = self.folder / rel
        path.write_text(text, encoding="utf-8")
        return path

    def run_json(self, *args: str):
        result = self.box.run(*args, "--json")
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        return json.loads(result.stdout)

    def take_in(self) -> dict:
        return self.run_json("import", str(self.folder))

    def names(self) -> list[str]:
        return [row["name"] for row in self.run_json("files")["files"]]

    def serve(self) -> None:
        serve(self, self.box)

    def test_init_makes_one_kind_of_collection_and_lists_it(self) -> None:
        self.assertEqual(sorted(path.name for path in self.corpus.iterdir()),
                         [".gitignore", ".wiki-cache", "collection.json", "concepts", "entities", "files.md",
                          "index.md", "log.md", "sources", "synthesis"])
        rows = {row["name"]: row for row in self.run_json("list")["wikis"]}
        self.assertEqual((rows["akten"]["kind"], rows["akten"]["scope"], rows["akten"]["search"]),
                         ("collection", "private", "always"))
        self.assertEqual(rows["akten"]["counts"], {"ok": 0, "old": 0, "miss": 0, "none": 0})

    def test_import_lists_files_and_search_answers_with_files_only(self) -> None:
        report = self.take_in()
        self.assertEqual((report["counts"]["new"], report["skipped"]["unsupported"]), (2, 1))
        self.assertEqual(report["corpus"], {"files": 2, "unreadable": 0, "removed": 0})
        self.assertEqual(report["pii"], {"status": "not configured"})
        self.assertEqual(self.names(), ["mietvertrag-2025.md", "notiz.txt"])
        index = (self.corpus / "files.md").read_text(encoding="utf-8")
        self.assertIn("- mietvertrag-2025.md — Mietvertrag Lindenstraße", index)
        self.assertIn("No pages yet.", (self.corpus / "index.md").read_text(encoding="utf-8"))
        self.assertIn("import | ", (self.corpus / "log.md").read_text(encoding="utf-8"))
        marker = json.loads((self.corpus / "collection.json").read_text(encoding="utf-8"))
        self.assertEqual([(item["path"], item["recursive"], item["file"]) for item in marker["sources"]],
                         [(str(self.folder), True, False)])

        for query, expected in (("mietvertrag", ["mietvertrag-2025.md"]), ("Kündigung", ["mietvertrag-2025.md"]),
                                ("vertrag", ["mietvertrag-2025.md"]), ("notiz", ["notiz.txt"]),
                                ("Reisekosten", []), ("Beispiel", [])):  # the content is not searched
            rows = self.run_json("search", query)
            self.assertEqual([row["title"] for row in rows], expected, query)
        row = self.run_json("search", "mietvertrag")[0]
        self.assertEqual((row["kind"], row["snippet"], row["path"], row["source"]),
                         ("file", "", str(self.folder / "vertrag" / "mietvertrag-2025.md"),
                          str(self.folder / "vertrag" / "mietvertrag-2025.md")))
        text = self.box.run("search", "mietvertrag").stdout
        self.assertIn("Text:     " + str(self.folder / "vertrag" / "mietvertrag-2025.md"), text)
        self.assertNotIn("kündigt", text)
        # the lines in the texts too, in the output for the model (measured 23.12.2026: several calls less)
        # – but never a line itself: a program's output is searched for personal data only quickly
        out = self.box.run("search", "Reisekosten").stdout
        self.assertIn("with the words in the text", out)
        self.assertRegex(out, r"notiz\.txt\n +Text: .*\n.*\n +Lines: +1\n")
        self.assertNotIn("gelten", out)
        self.assertNotIn("Herr", self.box.run("search", "Beispiel kündigt").stdout)
        hits = self.run_json("grep", "Reisekosten")  # the explicit second step still reads the texts
        self.assertEqual([Path(hit["source"]).name for hit in hits], ["notiz.txt"])

    def test_second_run_computes_no_checksums_and_sync_follows_the_folder(self) -> None:
        self.assertEqual(self.take_in()["hashed"], 2)
        again = self.take_in()
        self.assertEqual((again["hashed"], again["counts"]["already"], again["counts"]["new"]), (0, 2, 0))
        manifests = len(list((self.corpus / ".wiki-cache" / "imports").glob("import-*.json")))
        report = self.run_json("sync")
        self.assertEqual((report["synced"], report["files"], report["removed"], report["sources"][0]["hashed"]),
                         (True, 2, [], 0))
        self.assertEqual(len(list((self.corpus / ".wiki-cache" / "imports").glob("import-*.json"))), manifests)

        time.sleep(0.01)
        self.write("notiz.txt", "Reisekosten gelten ab Februar, neu gefasst.\n")
        self.write("neu.md", "# Protokoll der Sitzung\n")
        self.write("kopie.txt", "Reisekosten gelten ab Februar, neu gefasst.\n")
        (self.folder / "vertrag" / "mietvertrag-2025.md").unlink()
        report = self.run_json("sync")
        self.assertEqual(report["removed"], [str(self.folder / "vertrag" / "mietvertrag-2025.md")])
        self.assertEqual(self.names(), ["kopie.txt", "neu.md", "notiz.txt"])  # same content, two files
        index = json.loads((self.corpus / ".wiki-cache" / "imports" / "index.json").read_text(encoding="utf-8"))
        self.assertEqual(sorted(len(entry["seen"]) for entry in index.values()), [1, 2])  # the old state is gone
        self.assertEqual([row["title"] for row in self.run_json("search", "protokoll")], ["neu.md"])
        self.assertEqual(self.run_json("sync")["sources"][0]["hashed"], 0)

    def test_a_source_that_is_offline_loses_nothing_and_drop_forgets_it(self) -> None:
        self.take_in()
        away = self.folder.with_name("akten-offline")
        self.folder.rename(away)
        report = self.run_json("sync")
        self.assertEqual((report["sources"][0]["reachable"], report["removed"]), (False, []))
        index = json.loads((self.corpus / ".wiki-cache" / "imports" / "index.json").read_text(encoding="utf-8"))
        self.assertEqual(len(index), 2)
        away.rename(self.folder)
        self.assertEqual(self.names(), ["mietvertrag-2025.md", "notiz.txt"])
        self.assertEqual(self.box.run("source", "remove", str(self.box.root / "anders")).returncode, 2)
        report = self.run_json("source", "remove", str(self.folder))
        self.assertEqual((len(report["removed"]), report["files"]), (2, 0))
        self.assertEqual(self.run_json("sources")["sources"], [])

    def test_only_who_may_write_syncs(self) -> None:
        self.take_in()
        self.write("neu.md", "# Neu\n")
        (self.corpus / ".wiki-policy.json").write_text(
            json.dumps({"default": {"read": True, "write": False}}), encoding="utf-8")
        report = self.run_json("sync")
        self.assertEqual((report["synced"], report["reason"]), (False, "no write permission"))
        self.assertEqual(self.names(), ["mietvertrag-2025.md", "notiz.txt"])
        self.assertEqual(self.box.run("import", str(self.folder)).returncode, 3)
        self.assertEqual([row["title"] for row in self.run_json("search", "notiz")], ["notiz.txt"])

    def test_search_mixes_wiki_pages_and_corpus_files(self) -> None:
        self.write("reisekosten-tabelle.txt", "Zeile\n")
        self.take_in()
        wiki = self.box.wiki("handbuch", "konzernweit")
        self.assertEqual(self.box.run("register", "handbuch", str(wiki), "--search", "always").returncode, 0)
        rows = self.run_json("search", "Reisekosten")
        self.assertEqual([(row["kind"], row["wiki_name"], row["title"]) for row in rows],
                         [("page", "handbuch", "handbuch konzernweit"), ("file", "akten", "reisekosten-tabelle.txt")])
        text = self.box.run("search", "Reisekosten").stdout
        self.assertIn("[handbuch] handbuch konzernweit", text)
        self.assertIn("[akten] reisekosten-tabelle.txt", text)
        self.assertIn("searched: akten, handbuch", text)
        self.assertEqual(self.run_json("search", "Reisekosten", "--type", "concept")[0]["title"], "handbuch konzernweit")
        report = self.run_json("status")
        self.assertEqual((report["kind"], report["files"], report["pages"]), ("collection", 3, 0))
        self.assertEqual({row["name"]: row["kind"] for row in report["wikis"]},
                         {"akten": "collection", "handbuch": "collection"})
        self.assertIn("files:   3 to read", self.box.run("status").stdout)
        self.assertEqual(self.box.run("reindex").stdout.strip(), "index rebuilt: 0 pages, 3 files")

    def test_texts_are_announced_changed_ones_again_and_gone_ones_released(self) -> None:
        self.serve()
        report = self.take_in()["pii"]
        self.assertEqual((report["status"], report["sent"], report["released"]), ("ok", 4, 0))
        state = json.loads((self.corpus / ".wiki-cache" / "pii" / "state.json").read_text(encoding="utf-8"))
        prefix = f"wiki:{state['id']}/"
        notiz = prefix + "file/" + str(self.folder / "notiz.txt").replace("\\", "/")
        vertrag = prefix + "file/" + str(self.folder / "vertrag" / "mietvertrag-2025.md").replace("\\", "/")
        self.assertEqual(sorted(Vault.held), sorted([notiz, vertrag, prefix + "page/index.md", prefix + "page/files.md"]))
        self.assertIn("Anton Beispiel", Vault.held[vertrag])

        Vault.calls.clear()
        report = self.run_json("sync")["pii"]
        self.assertEqual((report["sent"], report["released"], report["held"]), (0, 0, 4))
        self.assertEqual([call[0] for call in Vault.calls], ["refs"])

        time.sleep(0.01)
        self.write("notiz.txt", "Jetzt steht hier Frau Berta Muster.\n")
        (self.folder / "vertrag" / "mietvertrag-2025.md").unlink()
        Vault.calls.clear()
        report = self.run_json("sync")["pii"]
        self.assertEqual((report["sent"], report["released"]), (2, 1))  # the note and the new files.md
        self.assertEqual(sorted(Vault.held), sorted([notiz, prefix + "page/index.md", prefix + "page/files.md"]))
        self.assertIn("Berta Muster", Vault.held[notiz])

        self.assertEqual(self.run_json("sync", "--no-pii").get("pii"), None)
        result = self.box.run("unregister", "akten")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("released 3", result.stdout)
        self.assertEqual(Vault.held, {})

    def test_a_text_the_service_did_not_take_or_does_not_hold_yet_goes_again(self) -> None:
        self.serve()
        Vault.refuse = True
        report = self.take_in()["pii"]
        self.assertEqual((report["sent"], report["refused"]), (0, 4))
        Vault.refuse = False
        self.assertEqual(self.run_json("sync")["pii"]["sent"], 4)
        # Sent, but the service has not searched it yet: not sent again within the hour …
        Vault.held.clear()
        self.assertEqual(self.run_json("sync")["pii"]["sent"], 0)
        # … but after it.
        path = self.corpus / ".wiki-cache" / "pii" / "state.json"
        state = json.loads(path.read_text(encoding="utf-8"))
        for entry in state["sent"].values():
            entry["at"] -= 7200
        path.write_text(json.dumps(state), encoding="utf-8")
        self.assertEqual(self.run_json("sync")["pii"]["sent"], 4)

    def test_without_a_reachable_service_everything_else_works(self) -> None:
        config = self.box.root / ".config" / "opencode"
        config.mkdir(parents=True)
        (config / "piivault.url").write_text("http://127.0.0.1:9\n", encoding="utf-8")
        (config / "piivault.key").write_text("geheim\n", encoding="utf-8")
        report = self.take_in()
        self.assertEqual(report["pii"]["status"], "not reachable")
        self.assertEqual(self.names(), ["mietvertrag-2025.md", "notiz.txt"])
        self.assertEqual(self.box.run("unregister", "akten").returncode, 0)


class WikiTextVersionTest(unittest.TestCase):
    """A wiki names the converted text next to the original, and announces its pages."""

    def setUp(self) -> None:
        self.box = box = Sandbox()
        for key in ("PII_VAULT_URL", "PII_VAULT_KEY", "XDG_CONFIG_HOME"):
            box.env.pop(key, None)
        self.wiki = box.wiki("meins", "persoenlich")
        (self.wiki / "sources").mkdir()
        parsed = self.wiki / ".wiki-cache" / "parsed" / "bericht.ab12cd34.md"
        parsed.parent.mkdir(parents=True)
        parsed.write_text("# Bericht\n\nReisekosten im Detail.\n", encoding="utf-8")
        self.parsed = parsed
        imports = self.wiki / ".wiki-cache" / "imports"
        imports.mkdir()
        # As the one who imported saw it: under another mount.
        (imports / "index.json").write_text(json.dumps({"abc": {
            "source": "/share/akten/bericht.pdf", "raw": "/share/akten/bericht.pdf", "kind": "office-pdf",
            "markdown": "/anderswo/meins/.wiki-cache/parsed/bericht.ab12cd34.md", "imported": "2026-11-29T10:00:00"}}),
            encoding="utf-8")
        self.page = self.wiki / "sources" / "bericht.md"
        self.page.write_text(
            "---\ntype: source\ntitle: Bericht\nraw: /share/akten/bericht.pdf\ntags: [x]\nupdated: 2026-11-29\n---\n"
            "Reisekosten laut Bericht.\n\n- **Original:** [alt](file:///alt)\n\n## Where this fits\n", encoding="utf-8")
        self.assertEqual(box.run("register", "meins", str(self.wiki), "--search", "always").returncode, 0)
        box.env["LLM_WIKI"] = "meins"

    def test_search_grep_and_relink_name_the_text(self) -> None:
        box = self.box
        rows = {row["title"]: row for row in json.loads(box.run("search", "Reisekosten", "--json").stdout)}
        self.assertEqual(rows["Bericht"]["text"], str(self.parsed))
        self.assertNotIn("text", rows["meins persoenlich"])
        self.assertIn("      Text:     " + str(self.parsed), box.run("search", "Reisekosten").stdout)
        self.assertIn("  Text:     " + str(self.parsed), box.run("grep", "Detail").stdout)
        for _ in range(2):  # the second run changes nothing
            self.assertEqual(box.run("relink").returncode, 0)
            text = self.page.read_text(encoding="utf-8")
            self.assertIn("- **Original:** [bericht.pdf](file:///share/akten/bericht.pdf)\n"
                          "- **Text:** `.wiki-cache/parsed/bericht.ab12cd34.md`\n\n## Where this fits", text)
            self.assertEqual(text.count("**Text:**"), 1)
        files = json.loads(box.run("files", "--json").stdout)["files"]
        self.assertEqual([(row["name"], row["text"]) for row in files], [("bericht.pdf", str(self.parsed))])

    def test_sync_of_a_wiki_announces_pages_and_converted_texts(self) -> None:
        serve(self, self.box)
        report = json.loads(self.box.run("sync", "--json").stdout)
        self.assertEqual((report["kind"], report["pii"]["status"], report["pii"]["sent"]), ("collection", "ok", 5))
        self.assertEqual(sorted(ref.split("/", 1)[1] for ref in Vault.held),
                         ["file//share/akten/bericht.pdf", "page/concepts/meins.md", "page/files.md", "page/index.md",
                          "page/sources/bericht.md"])


if __name__ == "__main__":
    unittest.main()
