"""The base data: the same every time, consistent, invented, and with the stories of the demo."""
import hashlib
import sqlite3
import sys
import tempfile
import unittest
from datetime import date
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from demo_bank import daten, pruefziffern  # noqa: E402
from demo_bank.pruefung import pruefe  # noqa: E402


class Pruefziffern(unittest.TestCase):
    def test_known_numbers(self):
        # Published examples of the standards, not data of this bank.
        self.assertTrue(pruefziffern.iban_gueltig("AT61 1904 3002 3457 3201"))
        self.assertTrue(pruefziffern.iban_gueltig("DE89370400440532013000"))
        self.assertFalse(pruefziffern.iban_gueltig("AT611904300234573202"))
        self.assertEqual(pruefziffern.iban("AT", "1904300234573201"), "AT611904300234573201")
        self.assertTrue(pruefziffern.isin_gueltig("US0378331005"))
        self.assertFalse(pruefziffern.isin_gueltig("US0378331006"))
        self.assertEqual(pruefziffern.isin("US", "037833100"), "US0378331005")


class Basis(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.ordner = tempfile.TemporaryDirectory()
        cls.pfad = daten.baue_basis(Path(cls.ordner.name) / "basis.sqlite")
        cls.db = sqlite3.connect(cls.pfad)

    @classmethod
    def tearDownClass(cls):
        cls.db.close()
        cls.ordner.cleanup()

    def eins(self, sql, *args):
        return self.db.execute(sql, args).fetchone()[0]

    def test_same_bytes_every_time(self):
        zweite = daten.baue_basis(Path(self.ordner.name) / "zweite.sqlite")
        summe = lambda p: hashlib.sha256(Path(p).read_bytes()).hexdigest()
        self.assertEqual(summe(self.pfad), summe(zweite))
        andere = daten.baue_basis(Path(self.ordner.name) / "andere.sqlite", seed=7)
        self.assertNotEqual(summe(self.pfad), summe(andere))
        self.assertEqual(pruefe(andere), [])

    def test_rules_hold(self):
        self.assertEqual(pruefe(self.pfad), [])

    def test_sizes(self):
        self.assertEqual(self.eins("SELECT count(*) FROM kunden"), 250)
        self.assertEqual(self.eins("SELECT count(*) FROM wertpapiere"), 80)
        self.assertTrue(430 <= self.eins("SELECT count(*) FROM konten") <= 490)
        self.assertTrue(15000 <= self.eins("SELECT count(*) FROM transaktionen") <= 22000)
        self.assertTrue(60 <= self.eins("SELECT count(*) FROM depots") <= 75)
        self.assertEqual(self.eins("SELECT count(*) FROM kurse"), 80 * 25)
        self.assertEqual(self.eins("SELECT count(*) FROM ereignisse"), 0)

    def test_period_ends_at_the_reference_date(self):
        self.assertEqual(self.eins("SELECT wert FROM meta WHERE schluessel='stichtag'"), "2026-11-30")
        self.assertEqual(self.eins("SELECT max(buchungsdatum) FROM transaktionen"), "2026-11-30")
        self.assertGreaterEqual(self.eins("SELECT min(buchungsdatum) FROM transaktionen"), "2024-12-01")
        for (tag,) in self.db.execute("SELECT DISTINCT buchungsdatum FROM transaktionen"):
            self.assertLess(date.fromisoformat(tag).weekday(), 5, tag)
        self.assertEqual(self.eins("SELECT count(*) FROM transaktionen a JOIN transaktionen b ON b.transaktion_id = a.transaktion_id + 1 "
                                   "WHERE b.buchungsdatum < a.buchungsdatum"), 0, "ids rise with the date")
        self.assertEqual(self.eins("SELECT count(*) FROM konten k JOIN kunden c ON c.kundennummer = k.kundennummer WHERE k.eroeffnet_am < c.kunde_seit"), 0)

    def test_nobody_real(self):
        for vor, nach in self.db.execute("SELECT vorname, nachname FROM kunden"):
            self.assertNotIn((vor, nach), daten.NICHT_VERWENDEN)
        self.assertEqual(self.eins("SELECT count(*) FROM (SELECT email FROM kunden GROUP BY email HAVING count(*) > 1)"), 0)

    def test_stories(self):
        giro = lambda nr: self.eins("SELECT konto_id FROM konten WHERE kundennummer=? AND art='Giro' ORDER BY konto_id LIMIT 1", nr)
        # Unusually large transfers.
        self.assertEqual(self.eins("SELECT count(*) FROM transaktionen WHERE konto_id=? AND betrag_cent <= -4000000 AND gegenpartei='Meridian Handels Ltd.'",
                                   giro(daten.K_GROSSE_UEBERWEISUNGEN)), 3)
        self.assertEqual(self.eins("SELECT o.kundennummer FROM transaktionen t JOIN konten o ON o.konto_id=t.konto_id WHERE t.art='Überweisung' "
                                   "ORDER BY t.betrag_cent LIMIT 1"), daten.K_GROSSE_UEBERWEISUNGEN)
        # Many transfers just under 10,000 euro.
        self.assertEqual(self.eins("SELECT count(*) FROM transaktionen WHERE konto_id=? AND betrag_cent BETWEEN -999999 AND -940000", giro(daten.K_GESTUECKELT)), 8)
        # A concentrated depot – and it answers the question of the demo.
        self.assertGreater(self.eins("SELECT max(anteil_prozent) FROM depotbestand WHERE kundennummer=?", daten.K_KLUMPEN), 70)
        ueber30 = self.eins("SELECT count(DISTINCT kundennummer) FROM depotbestand WHERE anteil_prozent > 30")
        self.assertTrue(3 <= ueber30 <= 20, ueber30)
        # Overdrawn: one beyond its limit, a few within.
        self.assertEqual(self.eins("SELECT kundennummer FROM konten WHERE art='Giro' AND saldo_cent < -dispo_limit_cent"), daten.K_UEBERZOGEN)
        self.assertEqual(self.eins("SELECT count(*) FROM konten WHERE art='Giro' AND saldo_cent < 0"), 1 + len(daten.K_UEBERZOGEN_IM_RAHMEN))
        # Dormant: money on it, nothing booked for over a year.
        self.assertEqual(self.eins("SELECT count(*) FROM konten WHERE status='ruhend'"), 12)
        self.assertLess(self.eins("SELECT max(t.buchungsdatum) FROM transaktionen t JOIN konten k ON k.konto_id=t.konto_id WHERE k.status='ruhend'"), "2025-06-01")
        self.assertEqual(self.eins("SELECT kundennummer FROM konten WHERE status='ruhend' ORDER BY saldo_cent DESC LIMIT 1"), daten.K_RUHEND_HOCH)
        self.assertEqual(self.eins("SELECT geburtsdatum FROM kunden WHERE kundennummer=?", daten.K_RUHEND_HOCH), "1931-03-14")
        # A salary every month – and one that stopped.
        self.assertGreater(self.eins("SELECT count(*) FROM (SELECT konto_id FROM transaktionen WHERE verwendungszweck LIKE 'Gehalt %' GROUP BY konto_id HAVING count(*) = 24)"), 100)
        self.assertEqual(self.eins("SELECT max(buchungsdatum) < '2026-08-01' FROM transaktionen WHERE konto_id=? AND verwendungszweck LIKE 'Gehalt %'",
                                   giro(daten.K_GEHALT_ENDET)), 1)


if __name__ == "__main__":
    unittest.main()
