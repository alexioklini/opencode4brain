"""Wiki lists (global / team / private) and the search scope of wiki.py."""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "skills" / "llm-wiki" / "scripts" / "wiki.py"


class Sandbox:
    def __init__(self) -> None:
        self.root = Path(tempfile.mkdtemp(prefix="wiki-lists-")).resolve()
        self.config = self.root / "config"
        self.config.mkdir()
        self.registry = self.config / "llm-wiki.json"
        self.work = self.root / "work"
        self.work.mkdir()
        self.env = dict(os.environ, HOME=str(self.root), USERPROFILE=str(self.root),
                        LLM_WIKI_REGISTRY=str(self.registry), LLM_WIKI_USER="anna",
                        LLM_WIKI_SHARE=str(self.root / "share"))
        for key in ("LLM_WIKI", "LLM_WIKI_SESSION", "LLM_WIKI_DIR", "OPENCODE_SESSION_ID", "LLM_WIKI_CHATS",
                    "LLM_WIKI_HOME", "XDG_CONFIG_HOME", "PII_VAULT_URL", "PII_VAULT_KEY", "LLM_WIKI_SHARED"):
            self.env.pop(key, None)

    def run(self, *args: str, cwd: Path | None = None) -> subprocess.CompletedProcess:
        return subprocess.run([sys.executable, str(SCRIPT), *args], cwd=cwd or self.work,
                              env=self.env, capture_output=True, text=True)

    def wiki(self, name: str, word: str) -> Path:
        root = self.root / "wikis" / name
        (root / "concepts").mkdir(parents=True)
        (root / "index.md").write_text("# Index\n", encoding="utf-8")
        (root / "log.md").write_text("# Log\n", encoding="utf-8")
        (root / "concepts" / f"{name}.md").write_text(
            f"---\ntype: concept\ntitle: {name} {word}\ntags: [x]\nupdated: 2026-11-28\n---\n"
            f"Reisekosten {word} gelten ab Januar.\n", encoding="utf-8")
        return root

    def write(self, path: Path, data: dict) -> None:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(data), encoding="utf-8")


class ListsTest(unittest.TestCase):
    def setUp(self) -> None:
        self.box = box = Sandbox()
        share = box.root / "share"
        box.write(share / "global.json", {"scope": "global", "wikis": {
            "handbuch": {"path": str(box.wiki("handbuch", "konzernweit")), "permissions": {"write": False}},
            "archiv": {"path": str(box.wiki("archiv", "historisch")), "search": "on-demand"}}})
        box.write(share / "team-vertrieb.json", {"scope": "team", "team": "t-vertrieb", "wikis": {
            "vertrieb": {"path": str(box.wiki("vertrieb", "teamintern"))}}})
        box.write(box.registry, {"sources": [
            {"file": "$LLM_WIKI_SHARE/global.json", "scope": "global"},
            {"file": str(share / "team-vertrieb.json")},
            {"file": str(share / "fehlt.json"), "scope": "team"},
            {"file": "llm-wiki.private.json", "scope": "private"}],
            "permissions": {"create": True}})
        self.private = box.config / "llm-wiki.private.json"
        self.mine = box.wiki("meins", "persoenlich")
        self.notes = box.wiki("notizen", "nebenbei")
        for name, root in (("meins", self.mine), ("notizen", self.notes)):
            result = box.run("register", name, str(root))
            self.assertEqual(result.returncode, 0, result.stderr)

    def titles(self, *args: str) -> list[str]:
        result = self.box.run("search", "Reisekosten", "--json", *args)
        self.assertEqual(result.returncode, 0, result.stderr)
        return sorted(row["title"].split()[0] for row in json.loads(result.stdout))

    def test_lists_merge_and_private_state_stays_in_the_private_file(self) -> None:
        listing = json.loads(self.box.run("list", "--json").stdout)
        rows = {row["name"]: row for row in listing["wikis"]}
        self.assertEqual({name: (row["scope"], row["search"], row["managed"]) for name, row in rows.items()}, {
            "handbuch": ("global", "always", True), "archiv": ("global", "on-demand", True),
            "vertrieb": ("team", "always", True), "meins": ("private", "on-demand", False),
            "notizen": ("private", "on-demand", False)})
        self.assertFalse(rows["handbuch"]["permissions"]["write"])
        self.assertTrue(any("fehlt.json" in warning for warning in listing["warnings"]))
        stored = json.loads(self.private.read_text(encoding="utf-8"))
        self.assertEqual(sorted(stored["wikis"]), ["meins", "notizen"])
        self.assertNotIn("handbuch", stored["wikis"])
        self.assertIn("sources", json.loads(self.box.registry.read_text(encoding="utf-8")))
        self.assertNotIn("wikis", json.loads(self.box.registry.read_text(encoding="utf-8")))

    def test_a_description_is_kept_in_one_line_and_shown_in_list_status_and_chat(self) -> None:
        result = self.box.run("config", "--wiki", "meins", "--description", "  Akten der\n Kreditprüfung  ")
        self.assertEqual(result.returncode, 0, result.stderr)
        rows = {row["name"]: row for row in json.loads(self.box.run("list", "--json").stdout)["wikis"]}
        self.assertEqual((rows["meins"]["description"], rows["notizen"]["description"]), ("Akten der Kreditprüfung", ""))
        report = json.loads(self.box.run("status", "--wiki", "meins", "--json").stdout)
        self.assertEqual(report["description"], "Akten der Kreditprüfung")
        chat = json.loads(self.box.run("chat", "--session", "ses_1", "--json").stdout)
        self.assertEqual({row["name"]: row["description"] for row in chat["collections"]}["meins"], "Akten der Kreditprüfung")
        stored = json.loads(self.private.read_text(encoding="utf-8"))
        self.assertEqual(stored["wikis"]["meins"]["description"], "Akten der Kreditprüfung")
        # Empty: gone; longer than 200 characters: cut; without --wiki: refused.
        self.box.run("config", "--wiki", "meins", "--description", "")
        self.assertNotIn("description", json.loads(self.private.read_text(encoding="utf-8"))["wikis"]["meins"])
        self.box.run("config", "--wiki", "meins", "--description", "x" * 300)
        self.assertEqual(len(json.loads(self.private.read_text(encoding="utf-8"))["wikis"]["meins"]["description"]), 200)
        self.assertNotEqual(self.box.run("config", "--description", "y").returncode, 0)

    def test_a_central_collection_is_kept_only_by_its_head(self) -> None:
        rows = {row["name"]: row for row in json.loads(self.box.run("list", "--json").stdout)["wikis"]}
        self.assertEqual((rows["vertrieb"]["team"], rows["handbuch"]["team"], rows["meins"]["team"]), ("t-vertrieb", "", ""))
        report = json.loads(self.box.run("status", "--wiki", "vertrieb", "--json").stdout)
        self.assertEqual((report["managed"], report["team"]), (True, "t-vertrieb"))
        rights = lambda: json.loads(self.box.run("permissions", "--wiki", "handbuch", "--json").stdout)["permissions"]
        # Everyone else: central »write: false« holds, the description cannot be set.
        self.assertFalse(rights()["write"])
        result = self.box.run("config", "--wiki", "handbuch", "--description", "Konzernhandbuch")
        self.assertEqual(result.returncode, 3, result.stdout + result.stderr)
        # The head (brain-setup says so): may write, and the description goes into the central list.
        self.box.env["LLM_WIKI_HEAD"] = "handbuch"
        self.assertTrue(rights()["write"])
        result = self.box.run("config", "--wiki", "handbuch", "--description", "Konzernhandbuch")
        self.assertEqual(result.returncode, 0, result.stderr)
        central = json.loads((self.box.root / "share" / "global.json").read_text(encoding="utf-8"))
        self.assertEqual(central["wikis"]["handbuch"]["description"], "Konzernhandbuch")
        self.assertEqual(central["wikis"]["handbuch"]["permissions"], {"write": False})
        # Only the description: other changes of a central entry stay refused.
        self.assertEqual(self.box.run("config", "--wiki", "handbuch", "--search", "on-demand").returncode, 3)
        del self.box.env["LLM_WIKI_HEAD"]
        # The chat brain-setup opens for the head carries it; another chat does not.
        self.assertEqual(self.box.run("chat", "--session", "ses_head", "--head", "handbuch", "--json").returncode, 0)
        self.box.env["LLM_WIKI_SESSION"] = "ses_head"
        self.assertTrue(rights()["write"])
        self.box.env["LLM_WIKI_SESSION"] = "ses_other"
        self.assertFalse(rights()["write"])
        del self.box.env["LLM_WIKI_SESSION"]

    def test_without_a_chat_search_takes_the_always_ones_plus_switches(self) -> None:
        self.assertEqual(self.titles(), ["handbuch", "vertrieb"])
        self.assertEqual(self.titles("--on-demand"), ["archiv", "handbuch", "meins", "notizen", "vertrieb"])
        self.assertEqual(self.titles("--with", "notizen"), ["handbuch", "notizen", "vertrieb"])
        self.assertEqual(self.titles("--all"), ["archiv", "handbuch", "meins", "notizen", "vertrieb"])
        self.assertEqual(self.titles("--wiki", "archiv"), ["archiv"])
        text = self.box.run("search", "Reisekosten").stdout
        self.assertIn("[handbuch]", text)
        self.assertIn("searched: handbuch, vertrieb | not in this chat: archiv, meins, notizen", text)
        # A collection stored in the folder the command runs in belongs to the preset.
        result = self.box.run("search", "Reisekosten", "--json", cwd=self.mine)
        self.assertEqual(sorted(row["title"].split()[0] for row in json.loads(result.stdout)),
                         ["handbuch", "meins", "vertrieb"])

    def test_status_and_dashboard_show_origin_and_visibility(self) -> None:
        report = json.loads(self.box.run("status", "--wiki", "meins", "--json").stdout)
        self.assertEqual((report["name"], report["scope"], report["search"], report["kind"]),
                         ("meins", "private", "on-demand", "collection"))
        self.assertEqual(report["counts"], {"ok": 0, "old": 0, "miss": 0, "none": 0})
        rows = {row["name"]: row for row in report["wikis"]}
        self.assertEqual({name: (row["scope"], row["search"], row["in_search"]) for name, row in rows.items()}, {
            "handbuch": ("global", "always", True), "archiv": ("global", "on-demand", False),
            "vertrieb": ("team", "always", True), "meins": ("private", "on-demand", False),
            "notizen": ("private", "on-demand", False)})
        self.assertEqual(report["ocr"], {"mode": "reject", "model": ""})
        text = self.box.run("status", "--wiki", "meins").stdout
        self.assertIn("name:    meins (origin private, visible on-demand)", text)
        self.assertRegex(text, r"handbuch\s+global\s+always\s+yes")
        self.assertEqual(self.box.run("dashboard", "--wiki", "meins").returncode, 0)
        panel = json.loads((self.mine / ".wiki-cache" / "dashboard.json").read_text(encoding="utf-8"))
        self.assertEqual(sorted(row["name"] for row in panel["wikis"]), sorted(rows))
        self.assertEqual((panel["name"], panel["scope"]), ("meins", "private"))
        self.assertNotIn("active", panel)
        self.assertIn("<th>Herkunft</th>", (self.mine / ".wiki-cache" / "dashboard.html").read_text(encoding="utf-8"))

    def test_rename_moves_entry_folder_cache_paths_and_chat_choices(self) -> None:
        box = self.box
        self.assertEqual(box.run("chat", "--session", "s1", "--set", "meins", "--on").returncode, 0)
        cache = self.mine / ".wiki-cache" / "imports"
        cache.mkdir(parents=True)
        parsed = self.mine / ".wiki-cache" / "parsed" / "a.md"
        (cache / "index.json").write_text(json.dumps({"abc": {"source": "/elsewhere/a.pdf", "markdown": str(parsed)}}),
                                          encoding="utf-8")
        result = box.run("rename", "meins", "projekt-a", "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        target = self.mine.parent / "projekt-a"
        self.assertTrue(report["folder_renamed"])
        self.assertTrue((target / "index.md").is_file())
        self.assertFalse(self.mine.exists())
        stored = json.loads(self.private.read_text(encoding="utf-8"))
        self.assertEqual(stored["wikis"]["projekt-a"]["path"], str(target))
        self.assertNotIn("meins", stored["wikis"])
        self.assertNotIn("active", stored)
        index = json.loads((target / ".wiki-cache" / "imports" / "index.json").read_text(encoding="utf-8"))
        self.assertEqual(index["abc"], {"source": "/elsewhere/a.pdf",
                                        "markdown": str(target / ".wiki-cache" / "parsed" / "a.md")})
        self.assertEqual(self.titles("--wiki", "projekt-a"), ["meins"])  # page titles are untouched
        self.assertEqual(box.run("which", "--wiki", "projekt-a").stdout.strip(), str(target))
        chat = json.loads(box.run("chat", "--session", "s1", "--json").stdout)
        self.assertIn("projekt-a", [row["name"] for row in chat["collections"] if row["on"]])

    def test_rename_can_keep_or_force_the_folder_and_refuses_collisions(self) -> None:
        box = self.box
        self.assertEqual(box.run("rename", "notizen", "merkzettel", "--keep-folder").returncode, 0)
        stored = json.loads(self.private.read_text(encoding="utf-8"))
        self.assertEqual(stored["wikis"]["merkzettel"]["path"], str(self.notes))
        self.assertTrue(self.notes.is_dir())
        # The folder no longer carries the wiki name: it stays unless asked for.
        result = box.run("rename", "merkzettel", "zettel")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("folder:  unchanged", result.stdout)
        self.assertEqual(box.run("rename", "zettel", "kasten", "--folder", "kasten").returncode, 0)
        self.assertTrue((self.notes.parent / "kasten" / "log.md").is_file())
        for args in (("rename", "kasten", "meins"), ("rename", "kasten", "handbuch"),
                     ("rename", "kasten", "neu", "--folder", "meins"),
                     ("rename", "kasten", "../oben"), ("rename", "gibtsnicht", "x")):
            self.assertEqual(box.run(*args).returncode, 2, args)
        self.assertTrue((self.notes.parent / "kasten").is_dir())

    def test_central_wikis_are_renamed_in_their_list_by_the_maintainer(self) -> None:
        box = self.box
        self.assertEqual(box.run("rename", "vertrieb", "sales").returncode, 3)
        team = box.root / "share" / "team-vertrieb.json"
        result = box.run("rename", "vertrieb", "sales", "--list", str(team))
        self.assertEqual(result.returncode, 0, result.stderr)
        listing = json.loads(team.read_text(encoding="utf-8"))
        self.assertEqual(list(listing["wikis"]), ["sales"])
        self.assertTrue(Path(listing["wikis"]["sales"]["path"]).name == "sales")
        rows = {row["name"]: row for row in json.loads(box.run("list", "--json").stdout)["wikis"]}
        self.assertEqual((rows["sales"]["scope"], rows["sales"]["exists"]), ("team", True))
        self.assertNotIn("vertrieb", rows)

    def test_user_can_put_a_private_wiki_into_every_chat(self) -> None:
        result = self.box.run("config", "--wiki", "notizen", "--search", "always")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.titles(), ["handbuch", "notizen", "vertrieb"])
        self.box.run("config", "--wiki", "notizen", "--search", "active")  # the earlier mode means on-demand
        self.assertEqual(self.titles(), ["handbuch", "vertrieb"])
        self.assertNotIn("search", json.loads(self.private.read_text(encoding="utf-8"))["wikis"]["notizen"])

    def test_central_entries_cannot_be_changed_by_the_user(self) -> None:
        for args in (("config", "--wiki", "handbuch", "--search", "active"),
                     ("config", "--wiki", "handbuch", "--write"),
                     ("unregister", "vertrieb"),
                     ("register", "handbuch", str(self.mine))):
            result = self.box.run(*args)
            self.assertEqual(result.returncode, 3, (args, result.stdout, result.stderr))
            self.assertIn("central list", result.stderr)
        self.assertEqual(self.box.run("guard", "--right", "write", "--wiki", "handbuch").returncode, 3)
        self.assertEqual(self.box.run("guard", "--right", "read", "--wiki", "handbuch").returncode, 0)

    def test_search_works_without_any_private_wiki(self) -> None:
        self.box.run("unregister", "meins")
        self.box.run("unregister", "notizen")
        self.assertEqual(self.titles(), ["handbuch", "vertrieb"])

    def test_central_deny_is_a_ceiling(self) -> None:
        data = json.loads(self.box.registry.read_text(encoding="utf-8"))
        data["permissions"] = {"create": False}
        self.box.write(self.box.registry, data)
        self.assertEqual(self.box.run("config", "--create").returncode, 3)
        self.assertEqual(self.box.run("guard", "--right", "create").returncode, 3)


class SingleFileTest(unittest.TestCase):
    """Without `sources` everything behaves as before."""

    def test_registry_without_sources_keeps_one_file(self) -> None:
        box = Sandbox()
        one, two = box.wiki("eins", "alpha"), box.wiki("zwei", "beta")
        self.assertEqual(box.run("register", "eins", str(one)).returncode, 0)
        self.assertEqual(box.run("register", "zwei", str(two), "--search", "always").returncode, 0)
        data = json.loads(box.registry.read_text(encoding="utf-8"))
        self.assertEqual(sorted(data["wikis"]), ["eins", "zwei"])
        self.assertNotIn("search", data["wikis"]["eins"])
        self.assertEqual(data["wikis"]["zwei"]["search"], "always")
        self.assertFalse((box.config / "llm-wiki.private.json").exists())
        self.assertFalse(any(key.startswith("_") for key in data))
        # Settings the script does not manage survive its writes.
        data["ocr"] = {"mode": "router", "model": "m"}
        box.write(box.registry, data)
        self.assertEqual(box.run("config", "--wiki", "eins", "--search", "on-demand").returncode, 0)
        self.assertEqual(json.loads(box.registry.read_text(encoding="utf-8"))["ocr"], {"mode": "router", "model": "m"})
        result = box.run("search", "Reisekosten", "--json")
        self.assertEqual([row["title"].split()[0] for row in json.loads(result.stdout)], ["zwei"])
        result = box.run("search", "Reisekosten", "--all", "--json")
        self.assertEqual(sorted(row["title"].split()[0] for row in json.loads(result.stdout)), ["eins", "zwei"])
        # The earlier selection keys go with the next write.
        data = json.loads(box.registry.read_text(encoding="utf-8"))
        data.update(active="eins", default="eins")
        box.write(box.registry, data)
        self.assertEqual(box.run("config", "--wiki", "eins", "--search", "always").returncode, 0)
        data = json.loads(box.registry.read_text(encoding="utf-8"))
        self.assertFalse({"active", "default"} & set(data))


if __name__ == "__main__":
    unittest.main()
