"""The cases follow the PII service's type states (lib/pii_arten.py, PII service 1.10.0): they
expect masking only for what is on, plain text for what is off, name in their log what is not on,
and are skipped when a type they need is off.

    python3 -m unittest discover -s abnahme/test
"""
import json
import os
import sys
import tempfile
import unittest
from unittest import mock

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
import pii_arten  # noqa: E402
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

HEALTH_110 = {"status": "ok", "version": "1.10.0", "types": {
    "off": ["LOCATION"], "column_only": ["ORGANIZATION"],
    "states": {"PERSON": "on", "ORGANIZATION": "columns", "LOCATION": "off", "IBAN_CODE": "on", "URL": "off", "IP_ADDRESS": "off"}}}
HEALTH_19 = {"status": "ok", "version": "1.9.1", "types": {"off": ["LOCATION"], "column_only": ["ORGANIZATION"]}}
HEALTH_18 = {"status": "ok", "version": "1.8.2"}


class States(unittest.TestCase):
    def test_read_from_each_version_of_the_service(self):
        for health in (HEALTH_110, HEALTH_19):
            a = pii_arten.Arten.from_health(health)
            self.assertEqual((a.state("LOCATION"), a.state("ORGANIZATION"), a.state("PERSON")), ("off", "columns", "on"))
            self.assertEqual(a.state("URL"), "off")
        old = pii_arten.Arten.from_health(HEALTH_18)
        self.assertTrue(old.in_text("LOCATION") and old.in_text("ORGANIZATION"))

    def test_masked_in_text_and_in_columns(self):
        a = pii_arten.Arten({"LOCATION": "off", "ORGANIZATION": "columns", "PHONE_NUMBER": "off"})
        typed = {"Johanna": "PERSON", "Firma AG": "ORGANIZATION", "Graz": "LOCATION", "+43 1": "PHONE_NUMBER"}
        self.assertEqual(a.protected(typed), ["Johanna"])
        self.assertEqual(a.protected(typed, "column"), ["Johanna", "Firma AG"])
        self.assertEqual(a.unprotected(typed), ["Firma AG", "Graz", "+43 1"])

    def test_the_log_line_names_what_is_not_on(self):
        self.assertEqual(pii_arten.Arten.from_health(HEALTH_110).line(), "PII-Arten: aus: Orte; nur Spalten: Firmen")
        self.assertEqual(pii_arten.Arten({}).line(), "PII-Arten: alle an")
        self.assertEqual(pii_arten.Arten({"URL": "on", "EMAIL_ADDRESS": "off"}).line(),
                         "PII-Arten: aus: E-Mail-Adressen; zusätzlich an: Adressen im Netz")
        self.assertIn("nicht abgefragt", pii_arten.Arten(pii_arten.DEFAULT, "Vorgabe").line())

    def test_a_case_is_skipped_only_when_none_of_its_types_is_on(self):
        a = pii_arten.Arten({"PERSON": "off", "IBAN_CODE": "off", "ORGANIZATION": "columns"})
        self.assertEqual(a.skip_reason(["PERSON", "IBAN_CODE"]), "Art aus: Namen, IBANs")
        self.assertEqual(a.skip_reason(["ORGANIZATION"]), "Art aus: Firmen", "only in columns is not in free text")
        self.assertIsNone(a.skip_reason(["PERSON", "PHONE_NUMBER"]))
        self.assertIsNone(a.skip_reason([]))

    def test_fetch_asks_the_service_and_falls_back_to_its_starting_values(self):
        asked = []
        got = pii_arten.fetch("http://pii.test/", opener=lambda url: asked.append(url) or json.dumps(HEALTH_110))
        self.assertEqual(asked, ["http://pii.test/health"])
        self.assertEqual(got.state("LOCATION"), "off")

        def down(url):
            raise OSError("refused")
        fallback = pii_arten.fetch("http://pii.test", opener=down)
        self.assertEqual((fallback.source, fallback.state("ORGANIZATION")), ("Vorgabe", "columns"))
        with mock.patch.dict(os.environ, {"ABNAHME_PII_ARTEN": '{"PERSON": "off"}'}):
            given = pii_arten.fetch()
            self.assertEqual((given.state("PERSON"), given.source), ("off", "Lauf"))


class Runner(unittest.TestCase):
    def setUp(self):
        self.out = tempfile.mkdtemp()

    def report(self, case):
        return runner.Report("pii-modus", case, self.out)

    def test_cases_through_the_service_note_the_states_and_skip_when_their_type_is_off(self):
        with mock.patch.dict(os.environ, {"ABNAHME_PII_ARTEN": '{"PERSON": "off", "IBAN_CODE": "off", "PHONE_NUMBER": "off"}'}):
            rep = self.report({"id": "x", "requires": ["pii"], "pii_arten": ["PERSON", "IBAN_CODE"]})
            self.assertEqual(runner.pii_types(rep, rep.case), "Art aus: Namen, IBANs")
            self.assertTrue(any("PII-Arten: aus: Namen, Telefonnummern, IBANs" in line for line in rep.lines), rep.lines)
            rep = self.report({"id": "y", "requires": ["pii"]})
            self.assertIsNone(runner.pii_types(rep, rep.case))
            self.assertTrue(any("PII-Arten:" in line for line in rep.lines))
            rep = self.report({"id": "z", "requires": ["router"]})
            self.assertIsNone(runner.pii_types(rep, rep.case))
            self.assertFalse(any("PII-Arten:" in line for line in rep.lines), "a case without the service is not told")

    def test_every_case_that_depends_on_a_type_names_known_types(self):
        for area in ("pii-modus", "uebersetzungen", "ansichten"):
            cases, _ = runner.load_area(area)
            named = [c for c in cases if c.get("pii_arten")]
            self.assertTrue(named, area)
            for c in named:
                self.assertTrue(set(c["pii_arten"]) <= set(pii_arten.PLURAL), c["id"])
                self.assertIn("pii", c.get("requires", []), c["id"])


class App:
    """The app's calls the window case's check makes: the PII service's mode and findings of the chat."""

    def __init__(self, findings, mode="ask"):
        self.findings, self.mode = findings, mode

    def call(self, method, path, body=None):
        target = body["pii"]["path"]
        if target.endswith("/mode"):
            answer = {"mode": self.mode, "chosen": True}
        else:
            masked = [f for f in self.findings if f.get("masked")]
            answer = {"findings": self.findings, "open": len(masked), "auto": 0}
        return {"status": 200, "body": json.dumps(answer)}


class WindowCase(unittest.TestCase):
    """pii-modus/gui-automatisch-geschuetzt judged under different type states."""

    def setUp(self):
        _, self.M = runner.load_area("pii-modus")
        self.data = self.M.DATA["frei_und_tabelle"]
        self.out = tempfile.mkdtemp()

    def run_check(self, states, found):
        rows = [{"entity_type": t, "masked": True, "auto": True, "rating": "open"} for _, t in found]
        with mock.patch.dict(os.environ, {"ABNAHME_PII_ARTEN": json.dumps(states)}):
            rep = runner.Report("pii-modus", {"id": "gui-automatisch-geschuetzt"}, self.out, sub="pruefung")
            with open(os.path.join(os.path.dirname(rep.dir), self.M.AUTO_FILE), "w", encoding="utf-8") as f:
                json.dump({"review": False, "open": len(rows), "auto": len(rows), "rows": rows}, f)
            findings = [{"entity_type": t, "text": v, "masked": True, "rating": "confirmed"} for v, t in found]
            self.M.p_auto_geschuetzt(App(findings), rep, {"id": "gui-automatisch-geschuetzt"}, {"chat": "ses_x"})
        return rep

    def values(self, people=True, firms_column=True, firm_free=False):
        d = self.data
        out = []
        if people:
            out.append((self.M.DATA["werte"][0], "PERSON"))
        out += [(self.M.DATA["werte"][1], "IBAN_CODE"), (self.M.DATA["werte"][2], "PHONE_NUMBER")]
        if people:
            out += [(v, "PERSON") for v in d["personen_spalte"]]
        if firms_column:
            out += [(v, "ORGANIZATION") for v in d["firmen_spalte"]]
        if firm_free:
            out.append((d["firma_frei"], "ORGANIZATION"))
        return out

    def test_with_the_starting_values(self):
        rep = self.run_check({"LOCATION": "off", "ORGANIZATION": "columns"}, self.values())
        self.assertEqual(rep.reasons, [])
        self.assertTrue(any("PII-Arten: aus: Orte; nur Spalten: Firmen" in line for line in rep.lines))

    def test_firms_on_everywhere_expects_the_firm_in_the_text_masked(self):
        rep = self.run_check({"LOCATION": "on", "ORGANIZATION": "on"}, self.values(firm_free=True))
        self.assertEqual(rep.reasons, [])
        rep = self.run_check({"LOCATION": "on", "ORGANIZATION": "on"}, self.values())
        self.assertTrue(any("Firma im Text" in r for r in rep.reasons), rep.reasons)

    def test_people_and_firms_off_expect_them_in_plain_text(self):
        states = {"LOCATION": "off", "ORGANIZATION": "off", "PERSON": "off"}
        rep = self.run_check(states, self.values(people=False, firms_column=False))
        self.assertEqual(rep.reasons, [])
        self.assertTrue(any("übersprungen" not in line and "Werte einer Art, die aus ist" in line for line in rep.lines))
        # the service still masks a firm of the column although firms are off: a failure
        rep = self.run_check(states, self.values(people=False))
        self.assertTrue(any("Spalte Firma" in r for r in rep.reasons), rep.reasons)
        # and a name although names are off
        rep = self.run_check(states, self.values(firms_column=False))
        self.assertTrue(any("Werte einer Art, die aus ist" in r for r in rep.reasons), rep.reasons)


if __name__ == "__main__":
    unittest.main()
