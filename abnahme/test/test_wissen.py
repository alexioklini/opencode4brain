"""Self-tests of the area »wissen« without an app: the user's Wissen lists are kept and written back
byte for byte, the set-up is idempotent, the clean-up puts the lists back and removes the area's
collections, and the cases fit their data.

    python3 -m unittest discover -s abnahme/test
"""
import json
import os
import shutil
import sys
import tempfile
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import aufraeumen  # noqa: E402
import runner  # noqa: E402
import wissen_listen as wl  # noqa: E402
from test_aufraeumen import OC_PASSWORD, OC_URL, PII_URL, USER_KEY, World  # noqa: E402

SINGLE = b'{\n  "wikis": {"notizen": {"path": "/x/notizen", "scope": "private"}}\n}\n'


class Lists(unittest.TestCase):
    def setUp(self):
        self.cfg = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.cfg, ignore_errors=True)

    def path(self, name):
        return os.path.join(self.cfg, name)

    def read(self, name):
        with open(self.path(name), "rb") as f:
            return f.read()

    def test_lists_come_back_byte_for_byte(self):
        with open(self.path(wl.MAIN), "wb") as f:
            f.write(SINGLE)
        self.assertTrue(wl.backup(self.cfg))
        team, alle = os.path.join(self.cfg, "z", "team.json"), os.path.join(self.cfg, "z", "alle.json")
        self.assertTrue(wl.add_sources(self.cfg, [(team, "team"), (alle, "global")]))
        main = json.loads(self.read(wl.MAIN))
        self.assertEqual(main["sources"][0], {"file": wl.PRIVATE, "scope": "private"})
        self.assertEqual([s["scope"] for s in main["sources"]], ["private", "team", "global"])
        self.assertIn("notizen", main["wikis"], "the own entries stay readable as private ones")
        with open(self.path(wl.PRIVATE), "w") as f:
            f.write('{"scope": "private", "wikis": {"Abnahme Handbuch": {"path": "/abn"}}}')
        self.assertTrue(wl.restore(self.cfg))
        self.assertEqual(self.read(wl.MAIN), SINGLE)
        self.assertFalse(os.path.exists(self.path(wl.PRIVATE)), "a file that was not there is removed")
        self.assertFalse(wl.kept(self.cfg))
        self.assertFalse(wl.restore(self.cfg), "nothing to put back a second time")

    def test_a_second_set_up_keeps_the_first_copy(self):
        with open(self.path(wl.MAIN), "wb") as f:
            f.write(SINGLE)
        self.assertTrue(wl.backup(self.cfg))
        lists = [(os.path.join(self.cfg, "team.json"), "team")]
        wl.add_sources(self.cfg, lists)
        changed = self.read(wl.MAIN)
        self.assertFalse(wl.backup(self.cfg), "the copy of the user's own files stays")
        self.assertFalse(wl.add_sources(self.cfg, lists), "a list named already is not added again")
        self.assertEqual(self.read(wl.MAIN), changed)
        wl.restore(self.cfg)
        self.assertEqual(self.read(wl.MAIN), SINGLE)

    def test_no_files_at_all(self):
        self.assertTrue(wl.backup(self.cfg))
        wl.add_sources(self.cfg, [(os.path.join(self.cfg, "alle.json"), "global")])
        self.assertTrue(os.path.exists(self.path(wl.MAIN)))
        wl.restore(self.cfg)
        self.assertEqual(sorted(os.listdir(self.cfg)), [])

    def test_existing_sources_get_the_lists_added(self):
        own = {"sources": [{"file": "/it/global.json", "scope": "global"}], "permissions": {"create": True}}
        with open(self.path(wl.MAIN), "w") as f:
            json.dump(own, f)
        wl.add_sources(self.cfg, [(os.path.join(self.cfg, "team.json"), "team")])
        main = json.loads(self.read(wl.MAIN))
        self.assertEqual(main["sources"][0], own["sources"][0])
        self.assertEqual(main["permissions"], {"create": True})
        self.assertEqual(len(main["sources"]), 2)

    def test_central_list_names_its_team(self):
        target = os.path.join(self.cfg, "z", "team.json")
        wl.write_list(target, "team", {"Abnahme Team": {"path": "/t"}}, team="abnahme-kein-team")
        data = json.loads(open(target, encoding="utf-8").read())
        self.assertEqual((data["scope"], data["team"], list(data["wikis"])), ("team", "abnahme-kein-team", ["Abnahme Team"]))
        wl.write_list(target, "global", {})
        self.assertNotIn("team", json.loads(open(target, encoding="utf-8").read()))

    def test_broken_list_is_not_touched(self):
        with open(self.path(wl.MAIN), "w") as f:
            f.write("{kaputt")
        with self.assertRaises(RuntimeError):
            wl.add_sources(self.cfg, [("/t.json", "team")])
        self.assertEqual(self.read(wl.MAIN), b"{kaputt")


class CleanUp(unittest.TestCase):
    """--aufraeumen after the area: own collections go, the lists come back, central ones vanish."""

    def setUp(self):
        self.out = tempfile.mkdtemp()
        self.guest = os.path.join(self.out, "gast")
        self.cfg = os.path.join(self.out, "config")
        os.makedirs(os.path.join(self.guest, "wissen", "zentral"))
        os.makedirs(self.cfg)

    def tearDown(self):
        shutil.rmtree(self.out, ignore_errors=True)

    def test_lists_back_and_area_gone(self):
        with open(os.path.join(self.cfg, wl.MAIN), "wb") as f:
            f.write(SINGLE)
        wl.backup(self.cfg)
        wl.add_sources(self.cfg, [(os.path.join(self.guest, "wissen", "zentral", "team.json"), "team")])
        world = World()
        world.wikis = [{"name": "Abnahme Handbuch", "managed": False, "path": os.path.join(self.guest, "wissen", "speicher", "handbuch")},
                       {"name": "Abnahme Team", "managed": True, "path": "/t"}, {"name": "it-handbuch", "managed": True, "path": "/it"}]
        original = World.call

        def call(world_self, method, path, body=None, timeout=60):
            if method == "GET" and path == "wissen" and not wl.kept(self.cfg):
                # back to the user's lists: the area's central collections are no longer named
                world_self.wikis = [w for w in world_self.wikis if w["name"] != "Abnahme Team"]
            return original(world_self, method, path, body, timeout)
        world.call = call.__get__(world)
        dev = aufraeumen.Device(http=world.http, pii_url=PII_URL, pii_key=USER_KEY, oc_url=OC_URL, oc_password=OC_PASSWORD)
        lines = []
        code = aufraeumen.Cleanup(lambda: world, dev, self.out, platform="mac", sleep=lambda s: None,
                                  guest=self.guest, say=lines.append, config=self.cfg).run()
        self.assertEqual(code, 0, "\n".join(lines))
        with open(os.path.join(self.cfg, wl.MAIN), "rb") as f:
            self.assertEqual(f.read(), SINGLE)
        self.assertFalse(wl.kept(self.cfg))
        self.assertFalse(os.path.exists(os.path.join(self.guest, "wissen")))
        line = [l for l in lines if l.startswith("Wissen:")][0]
        self.assertIn("Listen wie vor der Abnahme", line)
        self.assertIn("it-handbuch", line)
        self.assertNotIn("Abnahme Team", line)


class Area(unittest.TestCase):
    def test_the_data_is_made_up_and_complete(self):
        _, module = runner.load_area("wissen")
        files = module.handbook_files()
        self.assertEqual(len(files), 6)
        for src in files.values():
            self.assertTrue(os.path.exists(src), src)
        kinds = {os.path.splitext(n)[1] for n in files}
        self.assertFalse(kinds & {".md", ".txt"}, "no text file in the handbook: nothing waits for a summary")
        self.assertEqual(sorted(os.listdir(os.path.join(module.DOCS, "neu"))), ["Ablauf-Kontoeroeffnung.md", "Rueckruf-Service.md"])
        for folder in ("handbuch", "neu", "team", "alle", "kreditbuch"):
            for name in os.listdir(os.path.join(module.DOCS, folder)):
                with open(os.path.join(module.DOCS, folder, name), encoding="utf-8") as f:
                    self.assertIn("rfunden", f.read(), name)

    def test_central_entries_are_read_only_lists_on_demand(self):
        _, module = runner.load_area("wissen")
        p = {"team_store": "/abn/wissen/zentral/team", "alle_store": "/abn/wissen/zentral/alle"}
        out = module.central_entries(p, {module.TEAM, module.ALL})
        self.assertEqual(list(out["team"]), [module.TEAM])
        self.assertEqual(list(out["global"]), [module.ALL])
        self.assertEqual(out["team"][module.TEAM]["search"], "on-demand", "not switched on in every chat of the test user")
        self.assertEqual(module.central_entries(p, {module.ALL})["team"], {})

    def test_the_test_teams_collection_names_its_router_team(self):
        _, module = runner.load_area("wissen")
        p = {"team_store": "/t", "alle_store": "/a", "kreditbuch_store": "/k"}
        out = module.central_entries(p, set(module.NAMES))
        self.assertEqual(sorted(out["team"]), sorted([module.TEAM, module.KEPT]))
        self.assertEqual(out["team"][module.KEPT]["team"], module.KEPT_TEAM, "the entry's team wins over the list's")
        self.assertNotIn("team", out["team"][module.TEAM], "the read-only team collection keeps the list's team")
        self.assertNotEqual(module.KEPT_TEAM, module.TEAM_ID)
        for a in module.NAMES:
            for b in module.NAMES:
                self.assertTrue(a == b or not b.startswith(a), "a click on %s must not hit %s" % (a, b))

    def test_keeping_cases_put_the_collection_back(self):
        cases, module = runner.load_area("wissen")
        ids = {c["id"]: c for c in cases}
        self.assertTrue(set(module.KEPT_RESETS) <= set(ids))
        self.assertEqual(ids["zentral-verantwortlich-pflegen"]["code"], "c_keep")
        self.assertTrue(callable(getattr(module, ids["gui-wissen-verantwortlich"]["pruefe"])))

    def test_the_cases_reset_what_they_change(self):
        cases, module = runner.load_area("wissen")
        ids = {c["id"] for c in cases}
        self.assertTrue(set(module.RESETS) <= ids)
        for c in cases:
            if c["code"] in ("c_description", "c_plan", "gui"):
                self.assertIn(c["id"], module.RESETS)

if __name__ == "__main__":
    unittest.main()
