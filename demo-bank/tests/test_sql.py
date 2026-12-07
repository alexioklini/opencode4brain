"""The SQL tool can only read, and only so much."""
import hashlib
import sqlite3
import sys
import tempfile
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from demo_bank import daten, sql, werkzeuge  # noqa: E402


class Lesen(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.ordner = tempfile.TemporaryDirectory()
        cls.pfad = daten.baue_basis(Path(cls.ordner.name) / "bank.sqlite")
        cls.vorher = hashlib.sha256(cls.pfad.read_bytes()).hexdigest()

    @classmethod
    def tearDownClass(cls):
        cls.ordner.cleanup()

    def tearDown(self):
        self.assertEqual(hashlib.sha256(self.pfad.read_bytes()).hexdigest(), self.vorher, "the file changed")
        self.assertEqual(sorted(p.name for p in Path(self.ordner.name).iterdir()), ["bank.sqlite"], "a file appeared beside the database")

    def abgelehnt(self, abfrage, teil=""):
        with self.assertRaises(sql.Abgelehnt) as fang:
            sql.frage(self.pfad, abfrage)
        self.assertIn(teil, str(fang.exception))
        return str(fang.exception)

    def test_select(self):
        ergebnis = sql.frage(self.pfad, "SELECT kundennummer, nachname FROM kunden ORDER BY kundennummer LIMIT 2;")
        self.assertEqual(ergebnis["spalten"], ["kundennummer", "nachname"])
        self.assertEqual([z[0] for z in ergebnis["zeilen"]], [100001, 100002])
        self.assertFalse(ergebnis["gekuerzt"])
        text = sql.tabelle(ergebnis)
        self.assertTrue(text.startswith("kundennummer | nachname\n100001 | "))
        self.assertTrue(text.endswith("(2 rows)"))
        with_cte = sql.frage(self.pfad, "-- Kommentar\nWITH g AS (SELECT art, count(*) n FROM konten GROUP BY art) SELECT * FROM g ORDER BY n DESC")
        self.assertEqual(len(with_cte["zeilen"]), 4)
        self.assertEqual(len(sql.frage(self.pfad, "SELECT * FROM pragma_table_info('kunden')")["zeilen"]), 15)
        self.assertEqual(sql.frage(self.pfad, "SELECT name FROM sqlite_master WHERE name = 'depotbestand'")["zeilen"], [("depotbestand",)])

    def test_writing_is_refused(self):
        for abfrage in ["INSERT INTO kunden (kundennummer) VALUES (1)", "UPDATE konten SET saldo_cent = 0", "DELETE FROM transaktionen",
                        "DROP TABLE kunden", "CREATE TABLE x (a)", "ALTER TABLE kunden ADD COLUMN x", "REPLACE INTO meta VALUES ('a', 'b')",
                        "ATTACH DATABASE 'x.sqlite' AS x", "PRAGMA journal_mode = DELETE", "PRAGMA writable_schema = 1", "VACUUM",
                        "VACUUM INTO 'x.sqlite'", "BEGIN", "EXPLAIN SELECT 1", ""]:
            self.abgelehnt(abfrage)
        # Dressed up as a SELECT, the authorizer still says no.
        for abfrage in ["WITH x AS (SELECT 1) DELETE FROM kunden", "WITH x AS (SELECT 1) INSERT INTO meta SELECT 'a', 'b' FROM x",
                        "WITH x AS (SELECT 1) UPDATE konten SET saldo_cent = 0", "SELECT * FROM pragma_journal_mode",
                        "SELECT load_extension('x')", "SELECT writefile('x', 'y')", "SELECT readfile('x')", "SELECT zeroblob(10)"]:
            text = self.abgelehnt(abfrage)
            self.assertTrue("read-only" in text or "no such" in text, text)

    def test_one_statement(self):
        self.abgelehnt("SELECT 1; DROP TABLE kunden", "one statement")
        self.abgelehnt("SELECT 1; SELECT 2", "one statement")
        self.abgelehnt("SELECT 1; -- x\nDELETE FROM kunden", "one statement")

    def test_even_a_plain_connection_cannot_write(self):
        db = sql.oeffne(self.pfad)
        try:
            for abfrage in ["DELETE FROM kunden", "PRAGMA query_only = OFF", "ATTACH DATABASE ':memory:' AS m"]:
                with self.assertRaises(sqlite3.Error):
                    db.execute(abfrage)
            db.set_authorizer(None)     # were the authorizer gone, the file is still opened read-only
            with self.assertRaises(sqlite3.Error):
                db.execute("DELETE FROM kunden")
        finally:
            db.close()

    def test_large_result_is_cut(self):
        ergebnis = sql.frage(self.pfad, "SELECT * FROM transaktionen")
        self.assertTrue(ergebnis["gekuerzt"])
        self.assertEqual(len(ergebnis["zeilen"]), sql.ZEILEN_MAX)
        self.assertGreater(ergebnis["gesamt"], 15000)
        text = sql.tabelle(ergebnis)
        self.assertIn(f"({sql.ZEILEN_MAX} of {ergebnis['gesamt']} rows shown – result truncated", text)
        self.assertLessEqual(len(text), sql.AUSGABE_MAX + 400)
        breit = sql.tabelle(sql.frage(self.pfad, "SELECT printf('%.2000c', 'x') AS a, hex(printf('%.2000c', 'y')) AS b FROM transaktionen LIMIT 150"))
        self.assertLessEqual(len(breit), sql.AUSGABE_MAX + 400)
        self.assertIn("…", breit)
        self.abgelehnt("SELECT printf('%.2000000c', 'x')", "SQL error")      # a value larger than the cap

    def test_endless_query_is_stopped(self):
        beginn = time.monotonic()
        with self.assertRaises(sql.Abgelehnt) as fang:
            sql.frage(self.pfad, "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r) SELECT sum(n) FROM r", zeit_max=0.5)
        self.assertIn("stopped", str(fang.exception))
        self.assertLess(time.monotonic() - beginn, 3)
        beginn = time.monotonic()
        with self.assertRaises(sql.Abgelehnt):
            sql.frage(self.pfad, "SELECT count(*) FROM transaktionen a, transaktionen b, transaktionen c WHERE a.betrag_cent + b.betrag_cent = c.betrag_cent", zeit_max=0.5)
        self.assertLess(time.monotonic() - beginn, 3)
        # Cut and too slow to count: the result still comes, without the total.
        ergebnis = sql.frage(self.pfad, "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r) SELECT n FROM r", zeit_max=0.5)
        self.assertTrue(ergebnis["gekuerzt"])
        self.assertIsNone(ergebnis["gesamt"])
        self.assertIn("of more than", sql.tabelle(ergebnis))

    def test_errors_help(self):
        self.assertIn("Tables: depotbestand, depotpositionen, depots", self.abgelehnt("SELECT * FROM kunde"))
        self.assertIn("konten(konto_id, kundennummer, iban", self.abgelehnt("SELECT saldo FROM konten"))
        self.abgelehnt("SELEKT 1", "Only one SELECT")
        self.abgelehnt("SELECT FROM WHERE", "SQL error")
        self.abgelehnt("SELECT " + "1, " * 5000 + "1", "longer than")

    def test_tools(self):
        text, falsch = werkzeuge.rufe(self.pfad, "describe_database", {})
        self.assertFalse(falsch)
        for teil in ["kunden (250 rows)", "Stichtag): 2026-11-30", "depotbestand", "_cent", "Examples:"]:
            self.assertIn(teil, text)
        self.assertLess(len(text), 6000)
        for _, abfrage in werkzeuge.BEISPIELE:      # the examples it gives run and find something
            self.assertGreater(len(sql.frage(self.pfad, abfrage)["zeilen"]), 0, abfrage)
        for tabelle, _, spalten in werkzeuge.TABELLEN:     # and the columns it names are the real ones
            echt = [z[1] for z in sql.frage(self.pfad, f"SELECT * FROM pragma_table_info('{tabelle}')")["zeilen"]]
            self.assertEqual([s for s, _ in spalten], echt, tabelle)
        self.assertEqual(werkzeuge.rufe(self.pfad, "run_sql", {"query": "DELETE FROM kunden"})[1], True)
        self.assertEqual(werkzeuge.rufe(self.pfad, "run_sql", {})[1], True)
        text, falsch = werkzeuge.rufe(self.pfad, "customer_overview", {"customer": "100042"})
        self.assertFalse(falsch)
        for teil in ["Kunde 100042:", "Konten (", "Depot ", "Letzte Buchungen"]:
            self.assertIn(teil, text)
        text, falsch = werkzeuge.rufe(self.pfad, "customer_overview", {"customer": "gruber"})
        self.assertIn("Several customers match", text)
        self.assertTrue(werkzeuge.rufe(self.pfad, "customer_overview", {"customer": "Niemand'; DROP TABLE kunden; --"})[1])
        self.assertTrue(werkzeuge.rufe(self.pfad, "customer_overview", {})[1])
        self.assertIsNone(werkzeuge.rufe(self.pfad, "gibt_es_nicht", {}))


if __name__ == "__main__":
    unittest.main()
