"""The living bank: the one place that writes.

`basis.sqlite` is the base data, built from the fixed seed and never changed. `bank.sqlite` starts
as its copy; this class books into it what happens afterwards – transactions, changed customers,
new customers and accounts, prices – and writes each happening into the table `ereignisse`.
Every change is one database transaction and keeps the rules of daten.py (balance = opening
balance + transactions; a position = purchases − sales).

The file stays bounded: after `live_max` live transactions everything is set back to the base
data, and only the newest `EREIGNISSE_MAX` rows of `ereignisse` are kept. Event numbers go on
across a reset, so a subscriber's cursor stays valid.
"""
from __future__ import annotations

import json
import random
import shutil
import sqlite3
import threading
import time
from datetime import date, datetime, timezone
from pathlib import Path

from . import daten
from .pruefziffern import iban

EREIGNISSE_MAX = 2000
LIVE_MAX = 20000
SCHRITTE = [("buchung", 78), ("handel", 6), ("kurs", 8), ("kundenaenderung", 4), ("neues_konto", 2), ("neuer_kunde", 2)]
# What `demo_bank_ctl.py ereignis <art>` can ask for, and the method that makes it happen.
AUF_WUNSCH = {"buchung": "buchung", "grosse-buchung": "grosse_buchung", "ueberziehung": "ueberziehung",
              "kundenaenderung": "kundenaenderung", "neuer-kunde": "neuer_kunde", "neues-konto": "neues_konto",
              "kurssprung": "kurssprung", "handel": "handel"}


_GESCHICHTEN = ", ".join(str(nummer) for nummer in daten.GESCHICHTEN)


class Bank:
    def __init__(self, ordner: Path, *, seed: int | None = None, live_max: int = LIVE_MAX, heute=date.today):
        self.ordner = Path(ordner)
        self.ordner.mkdir(parents=True, exist_ok=True)
        self.basis = self.ordner / "basis.sqlite"
        self.pfad = self.ordner / "bank.sqlite"
        self.live_max = live_max
        self.heute = heute
        self.rng = random.Random(seed)
        self.sperre = threading.Lock()          # one writer
        self.neues = threading.Condition()      # told after every commit that wrote events
        if not self._basis_passt():
            daten.baue_basis(self.basis)
            for alt in (self.pfad, Path(str(self.pfad) + "-wal"), Path(str(self.pfad) + "-shm")):
                alt.unlink(missing_ok=True)
        if not self.pfad.exists():
            shutil.copyfile(self.basis, self.pfad)
        self.db = sqlite3.connect(self.pfad, check_same_thread=False, isolation_level=None, timeout=10)
        self.db.execute("PRAGMA journal_mode=WAL")
        self.db.execute("PRAGMA synchronous=NORMAL")
        self.db.execute("PRAGMA foreign_keys=ON")
        self.basis_buchungen = int(self.meta("basis_transaktionen"))
        # The events are read on a connection of their own, so that reading never meets a half-done change.
        self.lese = sqlite3.connect(f"file:{self.pfad.as_posix()}?mode=ro", uri=True, check_same_thread=False, timeout=10)
        self.lese_sperre = threading.Lock()

    def _basis_passt(self) -> bool:
        if not self.basis.exists():
            return False
        try:
            db = sqlite3.connect(f"file:{self.basis.as_posix()}?mode=ro", uri=True)
            try:
                return db.execute("SELECT wert FROM meta WHERE schluessel='daten_version'").fetchone() == (daten.DATEN_VERSION,)
            finally:
                db.close()
        except sqlite3.Error:
            return False

    def schliesse(self) -> None:
        with self.sperre, self.lese_sperre:
            self.lese.close()
            self.db.close()

    def meta(self, schluessel: str) -> str:
        return self.db.execute("SELECT wert FROM meta WHERE schluessel=?", (schluessel,)).fetchone()[0]

    # ---- one change = one transaction ---------------------------------------------------------

    def _aendere(self, tun):
        """Runs `tun(db)` as one transaction; what it returns is returned. Wakes the subscribers."""
        with self.sperre:
            self.db.execute("BEGIN IMMEDIATE")
            try:
                ergebnis = tun(self.db)
                self.db.execute("DELETE FROM ereignisse WHERE ereignis_id <= (SELECT max(ereignis_id) FROM ereignisse) - ?", (EREIGNISSE_MAX,))
                self.db.execute("COMMIT")
            except BaseException:
                self.db.execute("ROLLBACK")
                raise
        with self.neues:
            self.neues.notify_all()
        return ergebnis

    def _melde(self, db, zeilenart: str, /, **angaben) -> None:
        jetzt = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        db.execute("INSERT INTO ereignisse (zeitpunkt, art, daten) VALUES (?, ?, ?)",
                   (jetzt, zeilenart, json.dumps(angaben, ensure_ascii=False, separators=(",", ":"))))

    def _buche(self, db, konto_id: int, betrag: int, art: str, gegenpartei: str, zweck: str, kennung: str | None = None,
               stueck: int | None = None) -> int:
        """Books one transaction, moves the balance with it and writes the events down."""
        kunde, kontoart, waehrung, saldo, dispo = db.execute(
            "SELECT kundennummer, art, waehrung, saldo_cent, dispo_limit_cent FROM konten WHERE konto_id=?", (konto_id,)).fetchone()
        tag = self.heute().isoformat()
        nummer = db.execute("INSERT INTO transaktionen (konto_id, buchungsdatum, betrag_cent, waehrung, art, gegenpartei, verwendungszweck, isin, stueck) "
                            "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", (konto_id, tag, betrag, waehrung, art, gegenpartei, zweck, kennung, stueck)).lastrowid
        db.execute("UPDATE konten SET saldo_cent = saldo_cent + ? WHERE konto_id=?", (betrag, konto_id))
        self._melde(db, "buchung", transaktion_id=nummer, konto_id=konto_id, kundennummer=kunde, buchungsdatum=tag,
                    betrag_eur=betrag / 100, waehrung=waehrung, art=art, gegenpartei=gegenpartei)
        if kontoart == "Giro" and saldo >= 0 > saldo + betrag:
            self._melde(db, "ueberziehung", konto_id=konto_id, kundennummer=kunde, saldo_eur=(saldo + betrag) / 100,
                        dispo_limit_eur=dispo / 100, ueber_rahmen=saldo + betrag < -dispo, transaktion_id=nummer)
        return nummer

    def _giro(self, db, bedingung: str = "") -> tuple[int, int, int]:
        """A random current account in euro: (konto_id, saldo_cent, dispo_limit_cent). Never one
        of the customers the stories of the demo are about."""
        zeilen = db.execute("SELECT konto_id, saldo_cent, dispo_limit_cent FROM konten WHERE art='Giro' AND status='aktiv' AND waehrung='EUR' "
                            f"AND kundennummer NOT IN ({_GESCHICHTEN}) " + bedingung + " ORDER BY konto_id").fetchall()
        return self.rng.choice(zeilen)

    def _name(self, db, kunde: int) -> str:
        return " ".join(db.execute("SELECT vorname, nachname FROM kunden WHERE kundennummer=?", (kunde,)).fetchone())

    def _neue_iban(self, db, land: str) -> str:
        while True:
            konto = self.rng.randrange(10 ** 9, 10 ** 10)
            text = iban("AT", f"00000{konto:011d}") if land == "AT" else iban("DE", f"00000000{konto:010d}")
            if not db.execute("SELECT 1 FROM konten WHERE iban=?", (text,)).fetchone():
                return text

    # ---- what can happen ----------------------------------------------------------------------

    def buchung(self) -> dict:
        """An everyday booking on a current account. It never overdraws beyond the limit."""
        rng = self.rng

        def tun(db):
            konto, saldo, dispo = self._giro(db)
            art = rng.choices(["karte", "raus", "rein", "lastschrift", "gebuehr"], [45, 20, 17, 15, 3])[0]
            if art == "karte":
                betrag, buchung = -rng.randint(450, 24000), ("Kartenzahlung", rng.choice(daten.HAENDLER), f"Kartenzahlung Karte {konto:04d}")
            elif art == "raus":
                betrag, buchung = -rng.randint(2000, 300000), ("Überweisung", rng.choice(["Tischlerei Holzwurm", "Zahnarztpraxis Dr. Edlinger", "Reisebüro Sonnenweg",
                                                                                         "Installateur Rohrfrei GmbH", "Fahrschule Vorfahrt"]), f"Rechnung {rng.randint(1000, 99999)}")
            elif art == "lastschrift":
                firma, wofuer = rng.choice(daten.VERSORGER)
                betrag, buchung = -rng.randint(1800, 14000), ("Lastschrift", firma, wofuer)
            elif art == "gebuehr":
                betrag, buchung = -rng.choice([150, 390, 990]), ("Gebühr", "Demo-Bank", rng.choice(["Kartenersatz", "Auslandsüberweisung", "Kontoauszug per Post"]))
            if art == "rein" or saldo + betrag < -dispo:
                betrag = rng.randint(3000, 420000)
                buchung = ("Überweisung", f"{rng.choice(daten.VORNAMEN_M + daten.VORNAMEN_W)} {rng.choice(daten.NACHNAMEN)}",
                           rng.choice(["Rückzahlung", "Honorar", "Mieteinnahme", "Geschenk", "Anteil Urlaub"]))
            return {"transaktion_id": self._buche(db, konto, betrag, *buchung)}
        return self._aendere(tun)

    def grosse_buchung(self, betrag_eur: float | None = None) -> dict:
        """A large transfer: money comes in, or goes out of an account that holds enough."""
        rng = self.rng

        def tun(db):
            betrag = int(round(betrag_eur * 100)) if betrag_eur else rng.randint(1200000, 9500000)
            reich = db.execute("SELECT count(*) FROM konten WHERE art='Giro' AND status='aktiv' AND waehrung='EUR' AND saldo_cent >= ? "
                               f"AND kundennummer NOT IN ({_GESCHICHTEN})", (betrag,)).fetchone()[0]
            if reich and rng.random() < 0.6:
                konto, _, _ = self._giro(db, f"AND saldo_cent >= {int(betrag)}")
                return {"transaktion_id": self._buche(db, konto, -betrag, "Überweisung", rng.choice(["Meridian Handels Ltd.", "Nordkap Trading", "Bartl Edelmetalle"]),
                                                      rng.choice(["Darlehen lt. Vereinbarung", "Beteiligung", "Ankauf lt. Rechnung"]))}
            konto, _, _ = self._giro(db)
            return {"transaktion_id": self._buche(db, konto, betrag, "Überweisung", rng.choice(["Notariat Dr. Wiesinger Treuhand", "Kanzlei Fuchsberger & Partner"]),
                                                  rng.choice(["Kaufpreis Liegenschaft", "Auszahlung Vergleich", "Erbteil"]))}
        return self._aendere(tun)

    def ueberziehung(self) -> dict:
        """A payment that takes a current account below zero, beyond its limit."""
        rng = self.rng

        def tun(db):
            konto, saldo, dispo = self._giro(db, "AND saldo_cent BETWEEN 0 AND 600000")
            betrag = -(saldo + dispo + rng.randint(5000, 180000))
            return {"transaktion_id": self._buche(db, konto, betrag, "Überweisung", rng.choice(["Autohaus Kirchberger GmbH", "Küchenstudio Maßwerk", "Möbelhaus Wohnwelt"]),
                                                  f"Rechnung {rng.randint(1000, 99999)}")}
        return self._aendere(tun)

    def handel(self) -> dict:
        """A purchase or a sale in a depot, with its booking on the settlement account."""
        rng = self.rng

        def tun(db):
            depot, konto, geld = rng.choice(db.execute("SELECT d.depot_id, d.verrechnungskonto_id, k.saldo_cent FROM depots d JOIN konten k "
                                                       f"ON k.konto_id = d.verrechnungskonto_id WHERE d.kundennummer NOT IN ({_GESCHICHTEN}) "
                                                       "ORDER BY d.depot_id").fetchall())
            bestand = db.execute("SELECT p.isin, p.stueck, p.einstandskurs_cent, w.letzter_kurs_cent, w.name FROM depotpositionen p JOIN wertpapiere w "
                                 "ON w.isin = p.isin WHERE p.depot_id=? ORDER BY p.isin", (depot,)).fetchall()
            papiere = db.execute("SELECT isin, letzter_kurs_cent, name FROM wertpapiere WHERE letzter_kurs_cent <= ? ORDER BY isin", (min(geld, 800000),)).fetchall()
            if papiere and (not bestand or rng.random() < 0.6):
                kennung, kurs, name = rng.choice(papiere)
                stueck = rng.randint(1, max(1, min(geld, 800000) // kurs))
                nummer = self._buche(db, konto, -stueck * kurs, "Wertpapierkauf", "Demo-Bank Wertpapierhandel", f"Kauf {stueck} Stk {name}", kennung, stueck)
                alt = db.execute("SELECT stueck, einstandskurs_cent FROM depotpositionen WHERE depot_id=? AND isin=?", (depot, kennung)).fetchone() or (0, 0)
                neu = alt[0] + stueck
                db.execute("INSERT OR REPLACE INTO depotpositionen (depot_id, isin, stueck, einstandskurs_cent) VALUES (?, ?, ?, ?)",
                           (depot, kennung, neu, int(round((alt[0] * alt[1] + stueck * kurs) / neu))))
            elif bestand:
                kennung, hat, _, kurs, name = rng.choice(bestand)
                stueck = hat if rng.random() < 0.2 else rng.randint(1, hat)
                nummer = self._buche(db, konto, stueck * kurs, "Wertpapierverkauf", "Demo-Bank Wertpapierhandel", f"Verkauf {stueck} Stk {name}", kennung, stueck)
                if stueck == hat:
                    db.execute("DELETE FROM depotpositionen WHERE depot_id=? AND isin=?", (depot, kennung))
                else:
                    db.execute("UPDATE depotpositionen SET stueck = stueck - ? WHERE depot_id=? AND isin=?", (stueck, depot, kennung))
            else:
                return {}
            return {"transaktion_id": nummer}
        return self._aendere(tun)

    def kurs(self, prozent: float | None = None) -> dict:
        """A new price for one security; `prozent` sets the change, else it is a small one."""
        rng = self.rng

        def tun(db):
            kennung, name, alt = rng.choice(db.execute("SELECT isin, name, letzter_kurs_cent FROM wertpapiere ORDER BY isin").fetchall())
            aenderung = prozent if prozent is not None else max(-12.0, min(12.0, rng.gauss(0, 1.6)))
            neu = max(50, int(round(alt * (1 + aenderung / 100))))
            if neu == alt:
                neu = alt + 1
            tag = self.heute().isoformat()
            db.execute("UPDATE wertpapiere SET letzter_kurs_cent=?, kurs_datum=? WHERE isin=?", (neu, tag, kennung))
            db.execute("INSERT OR REPLACE INTO kurse (isin, datum, kurs_cent) VALUES (?, ?, ?)", (kennung, tag, neu))
            self._melde(db, "kurs", isin=kennung, name=name, kurs_alt_eur=alt / 100, kurs_neu_eur=neu / 100,
                        aenderung_prozent=round((neu - alt) * 100 / alt, 2))
            return {"isin": kennung}
        return self._aendere(tun)

    def kurssprung(self) -> dict:
        return self.kurs(self.rng.choice([-1, 1]) * self.rng.uniform(5.5, 12))

    def kundenaenderung(self) -> dict:
        rng = self.rng

        def tun(db):
            kunde, land = rng.choice(db.execute(f"SELECT kundennummer, land FROM kunden WHERE kundennummer NOT IN ({_GESCHICHTEN}) "
                                                "ORDER BY kundennummer").fetchall())
            was = rng.choice(["adresse", "telefon", "betreuer"])
            if was == "adresse":
                plz, ort = rng.choice(daten.ORTE_DE if land == "DE" else daten.ORTE_AT)
                db.execute("UPDATE kunden SET strasse=?, plz=?, ort=? WHERE kundennummer=?",
                           (f"{rng.choice(daten.STRASSEN)} {rng.randint(1, 96)}", plz, ort, kunde))
                felder = ["strasse", "plz", "ort"]
            elif was == "telefon":
                db.execute("UPDATE kunden SET telefon=? WHERE kundennummer=?",
                           (f"+{'49' if land == 'DE' else '43'} 000 {rng.randint(100, 999)} {rng.randint(1000, 9999)}", kunde))
                felder = ["telefon"]
            else:
                alt = db.execute("SELECT kundenbetreuer FROM kunden WHERE kundennummer=?", (kunde,)).fetchone()[0]
                db.execute("UPDATE kunden SET kundenbetreuer=? WHERE kundennummer=?", (rng.choice([b for b in daten.BETREUER if b != alt]), kunde))
                felder = ["kundenbetreuer"]
            db.execute("UPDATE kunden SET geaendert_am=? WHERE kundennummer=?", (self.heute().isoformat(), kunde))
            self._melde(db, "kunde_geaendert", kundennummer=kunde, felder=felder)
            return {"kundennummer": kunde}
        return self._aendere(tun)

    def _konto(self, db, kunde: int, art: str, land: str) -> int:
        nummer = db.execute("INSERT INTO konten (kundennummer, iban, art, waehrung, eroeffnungssaldo_cent, saldo_cent, dispo_limit_cent, eroeffnet_am, status) "
                            "VALUES (?, ?, ?, 'EUR', 0, 0, 0, ?, 'aktiv')", (kunde, self._neue_iban(db, land), art, self.heute().isoformat())).lastrowid
        self._melde(db, "konto_neu", konto_id=nummer, kundennummer=kunde, art=art)
        return nummer

    def neuer_kunde(self) -> dict:
        """A new customer with a current account and a first deposit."""
        rng = self.rng

        def tun(db):
            while True:
                frau = rng.random() < 0.5
                vor, nach = rng.choice(daten.VORNAMEN_W if frau else daten.VORNAMEN_M), rng.choice(daten.NACHNAMEN)
                if (vor, nach) not in daten.NICHT_VERWENDEN:
                    break
            heute = self.heute()
            plz, ort = rng.choice(daten.ORTE_AT)
            kunde = db.execute("SELECT max(kundennummer) FROM kunden").fetchone()[0] + 1
            betreuer = rng.choice(daten.BETREUER)
            db.execute("INSERT INTO kunden VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'AT', ?, ?, ?, ?, ?, NULL)",
                       (kunde, "Frau" if frau else "Herr", vor, nach, date(heute.year - rng.randint(19, 70), rng.randint(1, 12), rng.randint(1, 28)).isoformat(),
                        f"{rng.choice(daten.STRASSEN)} {rng.randint(1, 96)}", plz, ort,
                        f"{daten.ascii_name(vor)}.{daten.ascii_name(nach)}{kunde % 1000}@example.com",
                        f"+43 000 {rng.randint(100, 999)} {rng.randint(1000, 9999)}", betreuer, rng.randint(1, 4), heute.isoformat()))
            konto = self._konto(db, kunde, "Giro", "AT")
            self._melde(db, "kunde_neu", kundennummer=kunde, kundenbetreuer=betreuer, konto_id=konto)
            self._buche(db, konto, rng.randint(20000, 900000), "Überweisung", f"{vor} {nach}", "Ersteinzahlung")
            return {"kundennummer": kunde, "konto_id": konto}
        return self._aendere(tun)

    def neues_konto(self) -> dict:
        """A savings account for a customer, filled from the current account when that holds enough."""
        rng = self.rng

        def tun(db):
            giro, saldo, _ = self._giro(db)
            kunde, land = db.execute("SELECT k.kundennummer, k.land FROM konten o JOIN kunden k ON k.kundennummer = o.kundennummer WHERE o.konto_id=?", (giro,)).fetchone()
            konto = self._konto(db, kunde, "Spar", land)
            if saldo > 60000:
                betrag, name = rng.randint(50000, max(50000, saldo // 3)), self._name(db, kunde)
                self._buche(db, giro, -betrag, "Überweisung", name, "Übertrag auf Sparkonto")
                self._buche(db, konto, betrag, "Überweisung", name, "Übertrag auf Sparkonto")
            return {"kundennummer": kunde, "konto_id": konto}
        return self._aendere(tun)

    # ---- the simulator ------------------------------------------------------------------------

    def schritt(self) -> str:
        """One random happening; sets everything back when the live part has grown to its limit."""
        if self.live_buchungen() >= self.live_max:
            self.zuruecksetzen()
        name = self.rng.choices([s for s, _ in SCHRITTE], [g for _, g in SCHRITTE])[0]
        getattr(self, name)()
        return name

    def auf_wunsch(self, art: str) -> dict:
        if art not in AUF_WUNSCH:
            raise ValueError("unbekannte Art: " + art)
        return getattr(self, AUF_WUNSCH[art])()

    def live_buchungen(self) -> int:
        with self.sperre:
            return (self.db.execute("SELECT max(transaktion_id) FROM transaktionen").fetchone()[0] or 0) - self.basis_buchungen

    def zuruecksetzen(self) -> None:
        """Back to the base data. The numbering of the events goes on."""
        with self.sperre:
            self.db.execute("ATTACH DATABASE ? AS basis", (str(self.basis),))
            self.db.execute("PRAGMA foreign_keys=OFF")      # the tables are emptied and filled one after the other
            try:
                self.db.execute("BEGIN IMMEDIATE")
                try:
                    for tabelle in daten.TABELLEN:
                        self.db.execute(f"DELETE FROM main.{tabelle}")
                        if tabelle != "ereignisse":
                            self.db.execute(f"INSERT INTO main.{tabelle} SELECT * FROM basis.{tabelle}")
                    if self.db.execute("PRAGMA main.foreign_key_check").fetchone():
                        raise RuntimeError("the base data does not fit together")
                    self.db.execute("COMMIT")
                except BaseException:
                    self.db.execute("ROLLBACK")
                    raise
            finally:
                self.db.execute("PRAGMA foreign_keys=ON")
                self.db.execute("DETACH DATABASE basis")

    def laufe(self, je_minute: float, halt: threading.Event, melde=print) -> None:
        """The simulator's loop: `je_minute` happenings a minute, a little uneven, until `halt`."""
        if je_minute <= 0:
            return
        while not halt.wait(self.rng.uniform(0.4, 1.6) * 60 / je_minute):
            try:
                self.schritt()
            except Exception as fehler:  # noqa: BLE001 - one failed happening must not end the bank
                melde(f"simulator: {type(fehler).__name__}: {fehler}")
                time.sleep(1)

    # ---- the events, read ---------------------------------------------------------------------

    def letztes_ereignis(self) -> int:
        with self.lese_sperre:
            zeile = self.lese.execute("SELECT seq FROM sqlite_sequence WHERE name='ereignisse'").fetchone()
        return zeile[0] if zeile else 0

    def ereignisse_nach(self, nummer: int, hoechstens: int = 500) -> list[tuple]:
        """Rows (ereignis_id, zeitpunkt, art, daten) after a number, oldest first."""
        with self.lese_sperre:
            return self.lese.execute("SELECT ereignis_id, zeitpunkt, art, daten FROM ereignisse WHERE ereignis_id > ? ORDER BY ereignis_id LIMIT ?",
                                     (nummer, hoechstens)).fetchall()

    def aeltestes_ereignis(self) -> int:
        with self.lese_sperre:
            erste = self.lese.execute("SELECT min(ereignis_id) FROM ereignisse").fetchone()[0]
        return erste or self.letztes_ereignis() + 1
