"""Folders chats worked in (lib/ordner.py): on Windows emptied at once and removed only after opencode's
next start, on a Mac removed at once; never a folder that is not the suite's."""
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import ordner  # noqa: E402

VARS = ("ABNAHME_ORDNER_LISTE", "XDG_STATE_HOME", "HOME")  # HOME: not the opencode of this Mac


class Folders(unittest.TestCase):
    def setUp(self):
        self.tmp = os.path.realpath(tempfile.mkdtemp())
        self.guest = os.path.join(self.tmp, "abn")
        self.work = os.path.join(self.guest, "belege", "arbeit")
        self.old = {k: os.environ.get(k) for k in VARS}
        os.environ["ABNAHME_ORDNER_LISTE"] = os.path.join(self.tmp, "liste.json")
        os.environ["XDG_STATE_HOME"] = os.path.join(self.tmp, "state")
        os.environ["HOME"] = self.tmp
        self.start("lauf-1")

    def tearDown(self):
        for k, v in self.old.items():
            os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v)
        shutil.rmtree(self.tmp, ignore_errors=True)

    def start(self, run):
        """opencode started: a new id in service.json; None: it does not run."""
        folder = os.path.join(self.tmp, "state", "opencode")
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, "service.json"), "w") as f:
            json.dump({"url": "http://127.0.0.1:1", "id": run} if run else {}, f)

    def put(self, *parts):
        path = os.path.join(*parts)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w") as f:
            f.write("x")

    def win(self, fn, *a, **kw):
        return fn(*a, platform="windows", guest=self.guest, **kw)

    def test_mac_removes_at_once_and_keeps_no_list(self):
        ordner.frisch(self.work, "mac", self.guest)
        self.put(self.work, "a.txt")
        self.assertTrue(ordner.entferne(self.work, "mac", self.guest))
        self.assertFalse(os.path.exists(self.work))
        self.assertFalse(os.path.exists(ordner.list_file()))
        self.assertEqual(ordner.nachholen("mac", self.guest), (0, 0))

    def test_windows_empties_now_and_removes_after_the_next_start(self):
        self.win(ordner.frisch, self.work)
        self.put(self.work, "a.txt")
        self.put(self.work, ".opencode", "work", "ses_1", "b.txt")
        self.assertFalse(self.win(ordner.entferne, self.work))
        self.assertEqual(os.listdir(self.work), [".opencode"], "files and subfolders go at once, watched folders stay")
        self.assertEqual(os.listdir(os.path.join(self.work, ".opencode")), [])
        self.assertEqual(self.win(ordner.nachholen), (0, 1), "the same run may still watch it")
        self.assertTrue(os.path.isdir(self.work))
        self.start(None)
        self.assertEqual(self.win(ordner.nachholen), (0, 1), "no run is known")
        self.start("lauf-2")
        self.assertEqual(self.win(ordner.nachholen), (1, 0))
        self.assertFalse(os.path.exists(os.path.join(self.guest, "belege")), "the empty area goes with it")
        self.assertTrue(os.path.isdir(self.guest))
        self.assertFalse(os.path.exists(ordner.list_file()))

    def test_used_again_is_not_removed(self):
        self.win(ordner.frisch, self.work)
        self.win(ordner.entferne, self.work)
        self.win(ordner.frisch, self.work)
        self.start("lauf-2")
        self.assertEqual(self.win(ordner.nachholen), (0, 0))
        self.assertTrue(os.path.isdir(self.work))
        # noted and yet a file in it: somebody works there
        self.win(ordner.entferne, self.work)
        self.put(self.work, "neu.txt")
        self.start("lauf-3")
        self.assertEqual(self.win(ordner.nachholen), (0, 1))
        self.assertTrue(os.path.exists(os.path.join(self.work, "neu.txt")))

    def test_emptied_while_no_opencode_ran(self):
        self.start(None)
        self.win(ordner.frisch, self.work)
        self.win(ordner.entferne, self.work)
        self.start("lauf-1")
        self.assertEqual(self.win(ordner.nachholen), (1, 0))

    def test_a_broken_off_run_is_cleaned_up_by_the_next(self):
        self.win(ordner.frisch, self.work)
        self.put(self.work, "a.txt")
        self.put(self.guest, "belege", "stufen.json")
        # the clean-up takes the whole area: all goes but the folder a chat worked in
        self.assertFalse(self.win(ordner.entferne, os.path.join(self.guest, "belege"), chat=False))
        self.assertEqual(os.listdir(os.path.join(self.guest, "belege")), ["arbeit"])
        self.assertEqual(os.listdir(self.work), [])
        self.start("lauf-2")
        self.assertEqual(self.win(ordner.nachholen), (1, 0))
        self.assertEqual(os.listdir(self.guest), [])

    def test_a_folder_without_chats_goes_at_once(self):
        self.put(self.guest, "wissen", "quellen", "a.md")
        self.assertTrue(self.win(ordner.entferne, os.path.join(self.guest, "wissen"), chat=False))
        self.assertFalse(os.path.exists(os.path.join(self.guest, "wissen")))
        # the work folder of a suite that knew no list yet stays, too
        self.put(self.guest, "tambas", "arbeit", "a.txt")
        self.assertFalse(self.win(ordner.entferne, os.path.join(self.guest, "tambas"), chat=False))
        self.assertTrue(os.path.isdir(os.path.join(self.guest, "tambas", "arbeit")))

    def test_chats_in_unknown_subfolders(self):
        root = os.path.join(self.guest, "projekte")
        self.put(root, "ABN A", "2026-12-27 01.02.03", "a.txt")
        self.win(ordner.entferne_baum, root)
        self.assertTrue(os.path.isdir(os.path.join(root, "ABN A", "2026-12-27 01.02.03")))
        self.assertFalse(ordner.holds_file(root))
        self.start("lauf-2")
        self.win(ordner.nachholen)
        self.assertFalse(os.path.exists(root))

    def test_only_the_suites_own_folders(self):
        other = os.path.join(self.tmp, "Dokumente")
        self.put(other, "brief.txt")
        for path in (other, os.path.join(self.tmp), self.guest):
            os.makedirs(path, exist_ok=True)
            with self.assertRaises(ValueError):
                self.win(ordner.entferne, path)
        self.assertTrue(os.path.exists(os.path.join(other, "brief.txt")))
        link = os.path.join(self.guest, "link")
        os.makedirs(self.guest, exist_ok=True)
        os.symlink(other, link)
        with self.assertRaises(ValueError):
            self.win(ordner.entferne, link)
        # a list that names a foreign folder removes nothing either
        with open(ordner.list_file(), "w") as f:
            json.dump({os.path.realpath(os.path.join(self.tmp, "leer")): {"lauf": "lauf-0", "leer": True}}, f)
        os.makedirs(os.path.join(self.tmp, "leer"))
        self.win(ordner.nachholen)
        self.assertTrue(os.path.isdir(os.path.join(self.tmp, "leer")))
        # the app's dated chat folders are the suite's test user's
        chat = os.path.join(self.tmp, "Brain Agent", "Chats", "2026-12-27 01.02.03")
        self.put(chat, "a.txt")
        self.assertFalse(self.win(ordner.entferne, chat))
        self.assertEqual(os.listdir(chat), [])
        # Windows: the list holds the paths in lower case
        lower = os.path.join(self.tmp, "brain agent", "chats", "2026-12-27 01.02.03")
        self.assertTrue(ordner.allowed(lower, self.guest))
        self.assertFalse(ordner.allowed(os.path.join(self.tmp, "brain agent", "chats", "eigenes"), self.guest))
        self.assertFalse(ordner.allowed(os.path.join(self.tmp, "brain agent", "projekte", "2026-12-27 01.02.03"), self.guest))

    def test_leftovers_line(self):
        self.assertIsNone(self.win(ordner.reste, self.work))
        self.win(ordner.frisch, self.work)
        self.assertIn("geleert", self.win(ordner.reste, self.work))
        self.assertIsNone(self.win(ordner.reste, self.work), "only waiting: nothing to report")
        self.assertIn("entfernt", ordner.reste(self.work, "mac", self.guest))


if __name__ == "__main__":
    unittest.main()
