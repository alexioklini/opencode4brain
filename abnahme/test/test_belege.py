"""Self-tests of the area »belege« without the app: the cases fit the driver (one answer waited for
per message, »Prüfen« clicked before the answer the question holds up), the short list is the
plan's six plus »Aussagen ohne Quelle«, and the checks judge the plugin's Belege log and the files –
»belegt« without the claim's numbers in its quote is a FEHLER, the Prüfer must run with Lyric 4."""
import contextlib
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("belege")
BY_ID = {c["id"]: c for c in CASES}
PLAN = ["streifen-belegt", "streifen-vergleich", "ohne-quellen", "streifen-canto", "datei-befund", "knopf-gruendlich"]


def done(text, tokens=None):
    msg = {"type": "assistant", "parts": [{"type": "text", "text": text}], "time": {"completed": 1}, "finish": "stop"}
    if tokens:
        msg["tokens"] = tokens
    return {"assistant": [msg], "idle": True}


def claim(text, status, quote=None, page=None, path="/abn/belege/arbeit/quartalsbericht.pdf"):
    out = {"text": text, "status": status}
    if quote:
        out["quote"] = {"text": quote, "path": path, **({"page": page} if page else {})}
    return out


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "ABNAHME_OHNE_BILD", "ABNAHME_ROUTER_AUS")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"), "ABNAHME_OHNE_BILD": "1"})
        os.environ.pop("ABNAHME_ROUTER_AUS", None)
        os.makedirs(os.path.join(self.tmp, "cfg", "opencode", "opencode4brain", "belege"))
        os.makedirs(F.M.work())
        self.saved = {k: getattr(F, k) for k in ("children", "models", "wait_report")}
        self.saved_m = {k: getattr(F.M, k) for k in ("turns",)}
        self.chats, self.kids, self.used = {}, [], {}
        F.M.turns = lambda chat: self.chats.get(chat, [])
        F.children = lambda chat: self.kids
        F.models = lambda sid: self.used.get(sid, [])
        real_wait = self.saved["wait_report"]
        F.wait_report = lambda rep, seconds: real_wait(rep, 0)

    def tearDown(self):
        for k, v in self.saved.items():
            setattr(F, k, v)
        for k, v in self.saved_m.items():
            setattr(F.M, k, v)
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def log(self, chat, **entry):
        with open(F.log_file(chat), "a", encoding="utf-8") as f:
            f.write(json.dumps(dict({"kind": "pruefung", "messageID": "msg_1", "status": "fertig"}, **entry)) + "\n")

    def judge(self, case_id, job=None):
        rep = runner.Report("belege", BY_ID[case_id], os.path.join(self.tmp, "aus"))
        rep.limit = 5  # entry() waits at most what is left
        with contextlib.redirect_stdout(io.StringIO()):
            getattr(F, BY_ID[case_id]["pruefe"])(None, rep, BY_ID[case_id], job if job is not None else {"chat": "c1", "originale": {}})
        return rep


class Cases(Base):
    def test_short_list_is_the_plans_six_and_aussagen_ohne_quelle(self):
        area = runner.areas()["bereiche"]["belege"]
        self.assertEqual(sorted(area["kurz"]), sorted(PLAN + ["aussagen-ohne-quelle", "bericht-viele"]))
        self.assertIn("Router-Gruppe »Abnahme«", area["hinweis_kurz"])
        self.assertEqual(len(CASES), 15)
        self.assertLessEqual(sum(BY_ID[c]["limit_s"] for c in area["kurz"]), 30 * 60)

    def test_cases_fit_the_driver(self):
        for c in CASES:
            self.assertEqual((c["code"], c["platforms"]), ("gui", "both"), c["id"])
            self.assertTrue(callable(getattr(F, c["pruefe"])), c["id"])
            self.assertLess(c["limit_s"], 420, c["id"])
            if c["limit_s"] > 180:
                self.assertTrue(c.get("lang"), c["id"])
            steps = c["schritte"]
            waits = [s["warte_antwort"] for s in steps if "warte_antwort" in s]
            self.assertEqual(waits, list(range(1, len(c["args"]["nachrichten"]) + 1)), c["id"])
            self.assertIn({"ordner_waehlen": "{arbeit}"}, steps)
            for m in c["args"]["nachrichten"]:
                self.assertNotRegex(m["text"], r"Documents|Downloads|Dokumente", c["id"])
        # the question of the skill route is answered before its turn is waited for
        for case_id, turn in (("pruefen-befehl-canto", 2), ("bericht-detail", 1)):
            steps = BY_ID[case_id]["schritte"]
            click = next(i for i, s in enumerate(steps) if s.get("klicke") == "Prüfen")
            self.assertLess(click, steps.index({"warte_antwort": turn}), case_id)
        # the button: cost first, then »Prüfen«, after the answer
        steps = BY_ID["knopf-gruendlich"]["schritte"]
        order = [i for i, s in enumerate(steps) if s.get("klicke") in ("Gründlich prüfen", "Prüfen")]
        self.assertTrue(steps.index({"warte_antwort": 1}) < order[0] < order[1])
        self.assertEqual(BY_ID["streifen-canto"]["args"]["modell"], "canto-4")

    def test_invented_files_are_there(self):
        for name in F.FILES:
            self.assertTrue(os.path.getsize(os.path.join(F.DOCS, name)) > 0, name)

    def test_vorher_copies_the_files_and_nachher_removes_logs_and_folder(self):
        class App:
            def call(self, method, path, body=None, timeout=60):
                return {}
        rep = runner.Report("belege", BY_ID["streifen-belegt"], os.path.join(self.tmp, "aus"))
        with contextlib.redirect_stdout(io.StringIO()):
            before = F.vorher(App(), rep, BY_ID["streifen-belegt"])
        self.assertEqual(sorted(before["originale"]), sorted(F.FILES))
        for name in F.FILES:
            self.assertTrue(os.path.exists(os.path.join(F.M.work(), name)))
        self.log("c1", aussagen=[])
        self.log("k1", aussagen=[])
        self.kids = [{"id": "k1", "parentID": "c1", "agent": "pruefer"}]
        F.M.STATE["chats"] = ["c1"]
        saved = F.M.nachher
        F.M.nachher = lambda *a: F.M.STATE.update({"chats": []})
        try:
            F.nachher(App(), rep, BY_ID["streifen-belegt"], before)
        finally:
            F.M.nachher = saved
        self.assertFalse(os.path.exists(F.log_file("c1")) or os.path.exists(F.log_file("k1")))
        self.assertFalse(os.path.isdir(F.M.work()))


class Checks(Base):
    def test_quick_check_names_its_origin(self):
        # since beta 267: »mit Quelle« (zitiert), nothing »Quelle nicht gelesen«
        text = "Der Umsatz stieg auf 4,35 Mio. Euro, verantwortlich ist Hans Peter Wimmer."
        self.chats["c1"] = [done(text)]
        source = {"zitate": [{"name": "quartalsbericht.pdf", "ort": "S. 2", "stand": "gelesen"}]}
        self.log("c1", aussagen=[dict(claim(text, "zitiert"), **source)])
        self.assertEqual(self.judge("streifen-belegt").reasons, [])
        os.remove(F.log_file("c1"))
        self.log("c1", aussagen=[dict(claim(text, "ungelesen"), **source)])
        self.assertTrue(self.judge("streifen-belegt").reasons)

    def test_each_asked_statement_cites_the_file_as_read(self):
        def cited(text, name="quartalsbericht.pdf", stand="gelesen"):
            return {"text": text, "status": "zitiert", "zitate": [{"name": name, "ort": "S. 2", "stand": stand}] if name else []}
        umsatz, person = "Der Umsatz lag bei 4,35 Mio. Euro.", "Verantwortlich ist Hans Peter Wimmer."
        good = [cited(umsatz), cited(person)]
        for claims, bad in ((good, None), ([cited(umsatz + " " + person)], None),
                            ([cited(umsatz)], "Verantwortlicher"),
                            ([cited(umsatz), cited(person, name="")], "Verantwortlicher"),
                            ([cited(umsatz, name="bericht.docx"), cited(person)], "Umsatz"),
                            ([cited(umsatz, stand="offen"), cited(person)], "Umsatz"),
                            ([cited("quartalsbericht.pdf: " + umsatz, name=""), cited(person)], "Umsatz")):
            chat = "c%d" % len(self.chats)
            self.chats[chat] = [done("Antwort")]
            self.log(chat, kind="pruefung", status="fertig", aussagen=claims)
            reasons = self.judge("streifen-belegt", {"chat": chat}).reasons
            if bad:
                self.assertIn("Quelle zu »%s«" % bad, " ".join(reasons))
            else:
                self.assertEqual(reasons, [])

    def test_the_picture_leaves_the_first_letters_the_guest_asks_for_the_full_name(self):
        # beta 321, mac-test: »guartalsbericht.pdf« read in an underlined link; no milder in all
        steps = BY_ID["streifen-belegt"]["schritte"]
        self.assertIn({"pruefe_text": "artalsbericht.pdf", "max_s": 10}, steps)
        self.assertIn({"pruefe_nicht": "Ohne Quelle"}, steps)
        for name, ok in (("quartalsbericht.pdf", True), ("guartalsbericht.pdf", False), ("artalsbericht.pdf", False), ("quartalsbericht", False)):
            chat = "n%d" % len(self.chats)
            self.chats[chat] = [done("Antwort")]
            self.log(chat, aussagen=[{"text": "Umsatz 4,35 Mio. Euro, verantwortlich Hans Peter Wimmer.", "status": "zitiert",
                                      "zitate": [{"name": name, "stand": "gelesen"}]}])
            self.assertEqual(not self.judge("streifen-belegt", {"chat": chat}).reasons, ok, name)

    def test_comparison_names_its_origin(self):
        text = "Laut Quartalsbericht stieg der Umsatz auf 4,35 Mio. Euro, in bericht.docx stehen abweichend 4,53 Mio. Euro."
        self.chats["c1"] = [done(text)]
        self.log("c1", aussagen=[claim(text, "zitiert", "stieg der Umsatz auf 4,35 Mio. Euro", 2)])
        self.assertEqual(self.judge("streifen-vergleich").reasons, [])
        os.remove(F.log_file("c1"))
        self.log("c1", aussagen=[claim(text, "ohne", "stieg der Umsatz auf 4,35 Mio. Euro", 2)])
        self.assertIn("Vergleich", " ".join(self.judge("streifen-vergleich").reasons))

    def test_small_talk_leaves_no_entry(self):
        self.chats["c1"] = [done("Einen schönen Wochenstart!")]
        self.assertEqual(self.judge("ohne-quellen").reasons, [])
        self.log("c1", aussagen=[])
        self.assertIn("Belege-Protokoll", " ".join(self.judge("ohne-quellen").reasons))

    def test_sourceless_answer_is_quellenlos_never_belegt(self):
        self.chats["c1"] = [done("Der Regelsatz beträgt 20 %.")]
        self.log("c1", quellenlos=True, counts={"belegt": 0, "ohne": 2, "widerspruch": 0}, aussagen=[claim("Der Regelsatz beträgt 20 %.", "ohne")])
        self.assertEqual(self.judge("aussagen-ohne-quelle").reasons, [])
        os.remove(F.log_file("c1"))
        self.log("c1", counts={"belegt": 0, "ohne": 1, "widerspruch": 0}, aussagen=[claim("Der Regelsatz beträgt 20 %.", "ohne")])
        self.assertIn("ohne Quelle", " ".join(self.judge("aussagen-ohne-quelle").reasons))

    def test_new_file_findings(self):
        self.chats["c1"] = [done("Fertig.")]
        open(os.path.join(F.M.work(), "zusammenfassung.xlsx"), "wb").close()
        self.log("c1", aussagen=[], dateien=[{"file": os.path.join(F.M.work(), "zusammenfassung.xlsx"), "status": "fertig", "befunde": [
            {"text": "Summe 2.600, gerechnet 2.500"}, {"text": "Anteile ergeben zusammen 101 %, nicht 100 %"}]}])
        for name in F.FILES:
            shutil.copyfile(os.path.join(F.DOCS, name), os.path.join(F.M.work(), name))
        self.assertEqual(self.judge("datei-befund").reasons, [])
        # the new file written over the one it reads from (mac-test, Beta 302), or a template gone
        with open(os.path.join(F.M.work(), "planung.xlsx"), "ab") as f:
            f.write(b"x")
        self.assertIn("planung.xlsx geändert", " ".join(self.judge("datei-befund").reasons))
        os.remove(os.path.join(F.M.work(), "planung.xlsx"))
        self.assertIn("planung.xlsx fehlt", " ".join(self.judge("datei-befund").reasons))

    def test_unit_never_belegt(self):
        self.chats["c1"] = [done("Das Zinsergebnis lag bei 1.250 Mio. Euro.")]
        self.log("c1", aussagen=[claim("Das Zinsergebnis lag bei 1.250 Mio. Euro.", "belegt", "ergebnis lag bei 1.250 Tsd. Euro", 2)])
        self.assertIn("1.250 Mio. Euro", " ".join(self.judge("einheit-falsch").reasons))

    def test_router_off_is_skipped_unless_asked_for(self):
        rep = self.judge("router-aus")
        self.assertTrue(rep.skipped)
        os.environ["ABNAHME_ROUTER_AUS"] = "1"
        self.chats["c1"] = [done("Hans Peter Wimmer.")]
        self.log("c1", status="nicht-geprueft", aussagen=[])
        self.assertEqual(self.judge("router-aus").reasons, [])

    def test_cache_from_the_second_turn(self):
        self.chats["c1"] = [done("Am 15. März 2027.", {"input": 9000, "cache": {"read": 0}}),
                            done("Hans Peter Wimmer.", {"input": 400, "cache": {"read": 9000}})]
        self.log("c1", aussagen=[])
        self.log("c1", aussagen=[])
        self.assertEqual(self.judge("cache-stabil").reasons, [])
        self.chats["c1"][1] = done("Hans Peter Wimmer.", {"input": 9400, "cache": {"read": 0}})
        self.assertIn("Cache in Runde 2", " ".join(self.judge("cache-stabil").reasons))

    def test_pruefer_with_lyric_report_copy_and_findings(self):
        self.chats["c1"] = [done("Zusammenfassung.")]
        original = os.path.join(F.M.work(), "bericht.docx")
        with open(original, "wb") as f:
            f.write(b"original")
        with open(os.path.join(F.M.work(), "Prüfbericht 21.12.2026.md"), "w", encoding="utf-8") as f:
            f.write("# Prüfbericht\n\n## Nachgerechnet\n- 4,53 statt 4,35 Mio.\n- von 100 auf 110 sind 10 %, nicht 12 %\n"
                    "- der 15.12.2026 ist ein Dienstag\n\n## Geprüft\n- ok\n\n## Einschätzung\nFehlerhaft.\n")
        open(os.path.join(F.M.work(), "bericht (geprüft).docx"), "wb").close()
        self.kids = [{"id": "k1", "parentID": "c1", "agent": "pruefer"}]
        self.used = {"k1": ["llmrouter/lyric-4"]}
        job = {"chat": "c1", "originale": {"bericht.docx": F.digest(original)}}
        self.assertEqual(self.judge("knopf-gruendlich", job).reasons, [])
        # the Prüfer on Canto (the chat's model) or a changed original: FEHLER
        self.used = {"k1": ["llmrouter/canto-4"]}
        with open(original, "wb") as f:
            f.write(b"changed")
        reasons = " ".join(self.judge("knopf-gruendlich", job).reasons)
        self.assertIn("Modell des Prüfers", reasons)
        self.assertIn("bericht.docx unverändert", reasons)

    def workbook(self, path, rows):
        with zipfile.ZipFile(path, "w") as z:
            z.writestr("xl/worksheets/sheet1.xml", "<worksheet><sheetData>%s</sheetData></worksheet>" % "".join('<row r="%d"></row>' % (n + 1) for n in range(rows)))

    def test_many_figures_n_of_m_all_and_the_table(self):
        self.chats["c1"] = [done("Die Bilanzsumme betrug 812,4 Mio. Euro.")]
        many = [claim("Die Position %d beträgt %d Euro." % (i, 1000 + i), "belegt", "Position %d: %d Euro" % (i, 1000 + i)) for i in range(30)]
        rest = [{"text": "Die Position %d beträgt %d Euro." % (i, 1000 + i), "status": "offen"} for i in range(30, 40)]
        self.log("c1", messageID="m1", status="fertig", aussagen=many + rest, geprueft=30, gesamt=40, counts={"belegt": 30, "offen": 10})
        # the rest not checked, no table: FEHLER
        reasons = " ".join(self.judge("bericht-viele").reasons)
        self.assertIn("danach geprüft", reasons)
        self.assertIn("Tabelle im Ordner des Chats", reasons)
        done_all = many + [claim(r["text"], "belegt", r["text"].replace("Die ", "").replace(" beträgt", ":")) for r in rest]
        # beta 263: the rest by itself, a newer entry of the same answer without »alle«
        self.log("c1", messageID="m1", status="fertig", aussagen=done_all, geprueft=40, gesamt=40, counts={"belegt": 40})
        # an empty file, or a table with too few rows, is no table: FEHLER
        table = os.path.join(F.M.work(), "Belege Jahresbericht 2026-12-21.xlsx")
        open(table, "wb").close()
        self.assertIn("Tabelle mit Inhalt", " ".join(self.judge("bericht-viele").reasons))
        self.workbook(table, 1 + 39)
        self.assertIn("Tabelle mit Inhalt", " ".join(self.judge("bericht-viele").reasons))
        self.workbook(table, 1 + 40)
        self.assertEqual(self.judge("bericht-viele").reasons, [])
        # beta 263 marks the automatic rest »alle« as well: still fine
        self.log("c1", messageID="m1", status="fertig", aussagen=done_all, geprueft=40, gesamt=40, counts={"belegt": 40}, alle=True)
        self.assertEqual(self.judge("bericht-viele").reasons, [])


if __name__ == "__main__":
    unittest.main()


class TestDerived(unittest.TestCase):
    def test_difference_is_not_looked_for(self):
        # abnahme/belege/faelle.py under its own name: other areas have a faelle.py too
        import importlib.util
        spec = importlib.util.spec_from_file_location("belege_faelle", os.path.join(ROOT, "belege", "faelle.py"))
        f = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(f)
        text = "Laut Quartalsbericht 4,35 Mio. Euro, in bericht.docx 4,53 Mio. Euro – also 0,18 Mio. Euro mehr."
        self.assertEqual(f.derived(text), {"018"})
        self.assertEqual(f.derived("Umsatz 4,35 Mio. Euro im Jahr 2026"), set())
