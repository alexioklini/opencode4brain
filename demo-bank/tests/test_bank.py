"""The living bank: the rules hold after any number of changes, and the file stays bounded."""
import json
import sqlite3
import sys
import tempfile
import threading
import unittest
from datetime import date
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from demo_bank import bank as bank_modul, ereignisse  # noqa: E402
from demo_bank.bank import AUF_WUNSCH, SCHRITTE, Bank  # noqa: E402
from demo_bank.pruefung import pruefe  # noqa: E402


class Lebendig(unittest.TestCase):
    def setUp(self):
        self.ordner = tempfile.TemporaryDirectory()
        self.addCleanup(self.ordner.cleanup)

    def bank(self, **mehr) -> Bank:
        b = Bank(Path(self.ordner.name), seed=mehr.pop("seed", 11), heute=lambda: date(2026, 12, 7), **mehr)
        self.addCleanup(b.schliesse)
        return b

    def zahl(self, b, sql):
        db = sqlite3.connect(b.pfad)
        try:
            return db.execute(sql).fetchone()[0]
        finally:
            db.close()

    def test_rules_hold_after_many_steps(self):
        b = self.bank()
        self.assertEqual(pruefe(b.pfad), [])
        gesehen = set()
        for i in range(1500):
            gesehen.add(b.schritt())
            if i in (10, 200):
                self.assertEqual(pruefe(b.pfad), [], f"after {i + 1} steps")
        self.assertEqual(gesehen, {name for name, _ in SCHRITTE})
        self.assertEqual(pruefe(b.pfad), [])
        self.assertEqual(pruefe(b.basis), [], "the base data is never written")
        self.assertGreater(b.live_buchungen(), 1000)
        self.assertGreater(self.zahl(b, "SELECT count(*) FROM kunden"), 250)
        self.assertEqual(self.zahl(b, "SELECT max(buchungsdatum) FROM transaktionen"), "2026-12-07")
        # Everyday bookings never take an account beyond its limit; only the stories of the base data are below it.
        self.assertEqual(self.zahl(b, "SELECT count(*) FROM konten WHERE art='Giro' AND saldo_cent < -dispo_limit_cent"), 1)

    def test_same_seed_same_happenings(self):
        a = self.bank(seed=5)
        for _ in range(60):
            a.schritt()
        zeilen_a = [z[2:] for z in a.ereignisse_nach(0, 1000)]
        zweite = tempfile.TemporaryDirectory()
        self.addCleanup(zweite.cleanup)
        b = Bank(Path(zweite.name), seed=5, heute=lambda: date(2026, 12, 7))
        self.addCleanup(b.schliesse)
        for _ in range(60):
            b.schritt()
        self.assertEqual(zeilen_a, [z[2:] for z in b.ereignisse_nach(0, 1000)])

    def test_on_demand(self):
        b = self.bank()
        for art in sorted(AUF_WUNSCH):
            vorher = b.letztes_ereignis()
            self.assertIsInstance(b.auf_wunsch(art), dict)
            self.assertGreater(b.letztes_ereignis(), vorher, art)
        with self.assertRaises(ValueError):
            b.auf_wunsch("gibt-es-nicht")
        self.assertEqual(pruefe(b.pfad), [])
        zeilen = b.ereignisse_nach(0, 1000)
        daten = lambda art: [json.loads(z[3]) for z in zeilen if z[2] == art]
        self.assertTrue(any(abs(d["betrag_eur"]) >= ereignisse.GROSS_AB_EUR for d in daten("buchung")))
        self.assertTrue(any(d["ueber_rahmen"] for d in daten("ueberziehung")))
        self.assertTrue(any(abs(d["aenderung_prozent"]) >= ereignisse.SPRUNG_AB_PROZENT for d in daten("kurs")))
        self.assertEqual(len(daten("kunde_neu")), 1)
        self.assertEqual(len(daten("konto_neu")), 2)
        self.assertEqual(len(daten("kunde_geaendert")), 1)
        # What an event names is there to be read.
        for d in daten("buchung"):
            self.assertEqual(self.zahl(b, f"SELECT konto_id FROM transaktionen WHERE transaktion_id = {d['transaktion_id']}"), d["konto_id"])

    def test_file_stays_bounded(self):
        vorher = bank_modul.EREIGNISSE_MAX
        bank_modul.EREIGNISSE_MAX = 50
        self.addCleanup(setattr, bank_modul, "EREIGNISSE_MAX", vorher)
        b = self.bank(live_max=120)
        basis = {t: self.zahl(b, f"SELECT count(*) FROM {t}") for t in ("kunden", "konten", "transaktionen", "depotpositionen")}
        hoechstens, letzte = 0, 0
        for _ in range(900):
            b.schritt()
            hoechstens = max(hoechstens, b.live_buchungen())
            self.assertGreaterEqual(b.letztes_ereignis(), letzte, "event numbers never go back")
            letzte = b.letztes_ereignis()
        self.assertLessEqual(hoechstens, 120 + 3, "live transactions stay under the cap")
        self.assertLessEqual(self.zahl(b, "SELECT count(*) FROM ereignisse"), 50)
        self.assertLessEqual(self.zahl(b, "SELECT count(*) FROM transaktionen"), basis["transaktionen"] + 123)
        self.assertLess(self.zahl(b, "SELECT count(*) FROM kunden"), basis["kunden"] + 30)
        self.assertGreater(letzte, 900)
        self.assertEqual(pruefe(b.pfad), [])
        # Set back by hand: exactly the base data again, the numbering of the events goes on.
        b.zuruecksetzen()
        for tabelle, anzahl in basis.items():
            self.assertEqual(self.zahl(b, f"SELECT count(*) FROM {tabelle}"), anzahl, tabelle)
        self.assertEqual(self.zahl(b, "SELECT count(*) FROM ereignisse"), 0)
        self.assertEqual(self.zahl(b, "SELECT count(*) FROM kunden WHERE geaendert_am IS NOT NULL"), 0)
        self.assertEqual(b.letztes_ereignis(), letzte)
        b.buchung()
        self.assertEqual(b.letztes_ereignis(), letzte + 1)
        self.assertEqual(pruefe(b.pfad), [])

    def test_restart_keeps_the_live_data(self):
        b = self.bank()
        for _ in range(40):
            b.schritt()
        stand, letzte = b.live_buchungen(), b.letztes_ereignis()
        b.schliesse()
        wieder = Bank(Path(self.ordner.name), seed=1)
        self.addCleanup(wieder.schliesse)
        self.assertEqual((wieder.live_buchungen(), wieder.letztes_ereignis()), (stand, letzte))

    def test_writers_and_readers_at_once(self):
        b = self.bank()
        fehler = []

        def schreibe():
            try:
                for _ in range(150):
                    b.schritt()
            except Exception as e:  # noqa: BLE001
                fehler.append(e)

        def lies():
            try:
                for _ in range(150):
                    b.ereignisse_nach(0, 50)
                    b.letztes_ereignis()
            except Exception as e:  # noqa: BLE001
                fehler.append(e)
        faeden = [threading.Thread(target=f) for f in (schreibe, schreibe, lies, lies)]
        for f in faeden:
            f.start()
        for f in faeden:
            f.join()
        self.assertEqual(fehler, [])
        self.assertEqual(pruefe(b.pfad), [])


class Ereignisarten(unittest.TestCase):
    def test_list(self):
        self.assertEqual([e["name"] for e in ereignisse.LISTE],
                         ["buchung.neu", "buchung.gross", "konto.ueberzogen", "kunde.geaendert", "kunde.neu", "konto.neu", "kurs.sprung"])
        for e in ereignisse.LISTE:
            self.assertIn("push", e["delivery"])
            self.assertTrue(e["title"] and e["description"].endswith("."))
            for wort in ("MCP", "Server", "JSON", "ID", "_"):     # the page shows title and description as they are
                self.assertNotIn(wort, e["title"] + " " + e["description"])
            self.assertEqual(e["inputSchema"]["type"], "object")
            for feld in e["inputSchema"]["properties"].values():
                self.assertTrue(feld["title"])
                self.assertIn(feld["type"], ("string", "number", "boolean"))

    def test_filters(self):
        gross = {"betrag_eur": -25000.0, "art": "Überweisung"}
        klein = {"betrag_eur": 12.5, "art": "Kartenzahlung"}
        self.assertTrue(ereignisse.passt("buchung.neu", None, "buchung", klein))
        self.assertTrue(ereignisse.passt("buchung.neu", {"art": "Kartenzahlung"}, "buchung", klein))
        self.assertFalse(ereignisse.passt("buchung.neu", {"art": "Zinsen"}, "buchung", klein))
        self.assertFalse(ereignisse.passt("buchung.neu", None, "kurs", klein))
        self.assertTrue(ereignisse.passt("buchung.gross", {}, "buchung", gross))
        self.assertFalse(ereignisse.passt("buchung.gross", {}, "buchung", klein))
        self.assertTrue(ereignisse.passt("buchung.gross", {"ab_betrag_eur": 10}, "buchung", klein))
        self.assertFalse(ereignisse.passt("buchung.gross", {"ab_betrag_eur": 50000}, "buchung", gross))
        self.assertTrue(ereignisse.passt("konto.ueberzogen", {}, "ueberziehung", {"ueber_rahmen": False}))
        self.assertFalse(ereignisse.passt("konto.ueberzogen", {"nur_ueber_rahmen": True}, "ueberziehung", {"ueber_rahmen": False}))
        self.assertTrue(ereignisse.passt("kurs.sprung", {}, "kurs", {"aenderung_prozent": -6.1}))
        self.assertFalse(ereignisse.passt("kurs.sprung", {}, "kurs", {"aenderung_prozent": 1.2}))
        self.assertTrue(ereignisse.passt("kurs.sprung", {"ab_prozent": 1}, "kurs", {"aenderung_prozent": 1.2}))
        self.assertFalse(ereignisse.passt("konto.neu", {"art": "Spar"}, "konto_neu", {"art": "Giro"}))
        self.assertIsNone(ereignisse.pruefe_filter("buchung.gross", {"ab_betrag_eur": 5000}))
        self.assertIsNone(ereignisse.pruefe_filter("kunde.neu", None))
        for name, falsch in (("buchung.gross", {"ab_betrag_eur": "viel"}), ("buchung.gross", {"ab_betrag_eur": -1}), ("buchung.neu", {"art": "Bargeld"}),
                             ("konto.ueberzogen", {"nur_ueber_rahmen": "ja"}), ("kunde.neu", {"x": 1})):
            self.assertTrue(ereignisse.pruefe_filter(name, falsch), (name, falsch))


if __name__ == "__main__":
    unittest.main()
