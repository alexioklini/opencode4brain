"""Tables: recognising them, typing their columns, masking their cells, deciding a column at once."""
import json
import sqlite3

import pytest
from fastapi.testclient import TestClient

from pii_vault import structured as st
from pii_vault.app import create_app
from pii_vault.engine import Engine
from pii_vault.vault import GLOBAL, SessionVault, Store

from conftest import FakeDetector

CSV = ("Kundennr;Vorname;Nachname;E-Mail;Telefon;Status;Betrag\n"
       "1001;Anna;Huber;anna.huber@example.at;+43 664 1234567;aktiv;12,50\n"
       "1002;Max;Koch;max.koch@example.at;0664/7654321;aktiv;8,00\n"
       "1003;Dr. Eva;Gruber;eva@example.org;k.A.;inaktiv;3,10\n")
MASKED = ("Kundennr;Vorname;Nachname;E-Mail;Telefon;Status;Betrag\n"
          "1001;[[PERSON_1v2]];[[PERSON_1v3]];[[EMAIL_ADDRESS_1]];[[PHONE_NUMBER_1]];aktiv;12,50\n"
          "1002;[[PERSON_2v2]];[[PERSON_2v3]];[[EMAIL_ADDRESS_2]];[[PHONE_NUMBER_2]];aktiv;8,00\n"
          "1003;Dr. [[PERSON_3v2]];[[PERSON_3v3]];[[EMAIL_ADDRESS_3]];k.A.;inaktiv;3,10\n")


def typed(text, detector=None, mode="fast"):
    """{header: type} of the first table in `text`."""
    table = st.find_tables(text)[0]
    return {table.headers[column]: found[0] for column, found in st.type_columns(table, detector, mode).items()}


def groups(text, detector=None, mode="fast", strict=False):
    plan = st.analyze(text, detector, mode, strict)
    return {group.label: (group.entity_type, [record.surface for record in group.records]) for group in plan.groups} if plan else {}


def anon(engine, session, text, mode="fast", interactive=False, source="Werkzeug read · kunden.csv", **more):
    return engine.anonymize(session, [{"text": text, "mode": mode, "source": source, **more}], interactive)


# ---- recognition -----------------------------------------------------------------

@pytest.mark.parametrize("text, fmt, headers, rows", [
    ("id;Name;Ort\n1;Anna Huber;Graz\n2;Peter Maier;Wien\n", "csv", ["id", "Name", "Ort"], 2),
    ("id,name,email\n1,Anna Huber,a@b.at\n2,Peter Maier,p@b.at\n3,Eva Lang,e@b.at", "csv", ["id", "name", "email"], 3),
    ("id\tname\temail\r\n1\tAnna Huber\ta@b.at\r\n2\tPeter Maier\tp@b.at\r\n", "tsv", ["id", "name", "email"], 2),
    ("| Name | E-Mail |\n|:---|---:|\n| Anna Huber | a@b.at |\n| Peter Maier | p@b.at |", "markdown", ["Name", "E-Mail"], 2),
    ("id | name | email\n----+------+------\n 1 | Anna Huber | a@b.at\n 2 | Peter Maier | p@b.at", "markdown", ["id", "name", "email"], 2),
    ("id|name|email\n1|Anna Huber|a@b.at\n2|Peter Maier|p@b.at", "csv", ["id", "name", "email"], 2),
    ('[{"name": "Anna Huber", "id": 1}, {"name": "Peter Maier", "id": 2}]', "json", ["name"], 2),
    ('{"name": "Anna Huber", "id": 1}\n{"name": "Peter Maier", "id": 2}\n', "jsonl", ["name"], 2),
    ('{"total": 2, "kunden": [\n  {"name": "Anna Huber"},\n  {"name": "Peter Maier"}\n]}', "json", ["name"], 2),
])
def test_tables_are_recognised_in_every_format(text, fmt, headers, rows):
    tables = st.find_tables(text)
    assert [(table.fmt, table.headers, len(table.rows)) for table in tables] == [(fmt, headers, rows)]


def test_a_table_between_other_text_and_behind_line_numbers():
    text = "Hier die Liste:\n\nNachname;E-Mail\nHuber;a@b.at\nMaier;p@b.at\n\nBitte prüfen."
    table = st.find_tables(text)[0]
    assert text[table.start:table.end] == "Nachname;E-Mail\nHuber;a@b.at\nMaier;p@b.at"
    # What a file reader returns: every line with its number in front, inside a wrapper.
    read = "<path>/tmp/k.csv</path>\n<content>\n1: Nachname;E-Mail\n2: Huber;a@b.at\n3: Maier;p@b.at\n\n(End of file - total 3 lines)\n</content>"
    table = st.find_tables(read)[0]
    assert table.headers == ["Nachname", "E-Mail"] and [[cell[2] for cell in row] for row in table.rows] == \
        [["Huber", "a@b.at"], ["Maier", "p@b.at"]]
    assert read[table.rows[0][0][0]:table.rows[0][0][1]] == "Huber"
    pretty = json.dumps([{"Nachname": "Huber"}, {"Nachname": "Maier"}], indent=2)
    numbered = "\n".join(f"{number}: {line}" for number, line in enumerate(pretty.split("\n"), start=1))
    table = st.find_tables(numbered)[0]
    assert [numbered[row[0][0]:row[0][1]] for row in table.rows] == ["Huber", "Maier"]
    old = "\n".join(f"{number:05d}| {line}" for number, line in enumerate(["Nachname;E-Mail", "Huber;a@b.at", "Maier;p@b.at"], start=1))
    assert st.find_tables(old)[0].headers == ["Nachname", "E-Mail"]


def test_quoted_cells_keep_their_separators_and_quotes():
    text = 'Name;Firma;Notiz\n"Huber, Anna";"Muster ""Bau"" GmbH";ok\n" Peter Maier ";Alpen AG;"a;b"\n'
    table = st.find_tables(text)[0]
    assert [[cell[2] for cell in row] for row in table.rows] == [["Huber, Anna", 'Muster "Bau" GmbH', "ok"], ["Peter Maier", "Alpen AG", "a;b"]]
    assert text[table.rows[1][0][0]:table.rows[1][0][1]] == "Peter Maier"
    assert table.rows[0][1][3] is False and table.rows[0][0][3] is True   # doubled quotes: the text there is not the value


def test_nested_json_objects_and_lists_are_columns_of_their_own():
    doc = json.dumps({"kunden": [
        {"id": 1, "name": "Anna Huber", "adresse": {"strasse": "Hauptplatz 1", "plz": "8010", "ort": "Graz"},
         "kontakte": [{"email": "a@b.at"}, {"email": "anna@c.at"}]},
        {"id": 2, "name": "Peter Maier", "adresse": {"strasse": "Ring 5", "plz": "1010", "ort": "Wien"}, "kontakte": []}]})
    found = groups(doc, strict=True)
    assert found["name"] == ("PERSON", ["Anna Huber", "Peter Maier"])
    assert found["kontakte.email"] == ("EMAIL_ADDRESS", ["a@b.at", "anna@c.at"])
    assert found["adresse.strasse"] == ("STREET_ADDRESS", ["Hauptplatz 1", "Ring 5"])
    assert found["adresse.plz + adresse.ort"] == ("STREET_ADDRESS", ["8010 Graz", "1010 Wien"])


@pytest.mark.parametrize("text", [
    "Liebe Anna, danke für alles\nIch komme morgen, versprochen\nBis dann, Peter\nGruß, Eva",
    "Erstens; zweitens\ndrittens; viertens\nfünftens; sechstens",
    "def f(a, b):\n    return a, b\nx, y = f(1, 2)\nprint(x, y)",
    "const { a, b, c } = require('x')\nfoo(a, b, c)\nbar(c, b, a)",
    "2026-11-29 07:51:00, INFO, started\n2026-11-29 07:51:01, INFO, ok\n2026-11-29 07:51:02, WARN, slow",
    "name: demo\nversion: 1\nitems:\n  - a\n  - b",
    '{"name": "eslint", "version": "9.1"}',
    '["Anna Huber", "Peter Maier", "Eva Lang"]',
    '[{"name": "Anna Huber"}]',
    "Name;E-Mail\nAnna Huber;a@b.at",                       # one row is not a table
    "Name;E-Mail\nAnna Huber;a@b.at;x\nPeter Maier\n",      # rows that do not fit the header
    "a | b\nc | d\ne | f",
    "[2026-11-29] start\n[2026-11-29] läuft\n[2026-11-29] ende",
    "Anna Huber\nPeter Maier\nEva Lang",
])
def test_prose_code_and_logs_are_not_tables(text):
    assert st.find_tables(text) == []
    assert st.analyze(text) is None


def test_a_table_without_personal_columns_changes_nothing():
    for text in ("name,stars,lang\nreact,1000,js\nvue,900,js\nsvelte,800,js",
                 "Name;Preis\nKaffeemaschine;10\nToaster;20\nMixer;5",
                 "Datum;Status;Betrag\n01.02.2026;offen;12,50\n02.02.2026;bezahlt;8,00",
                 '[{"name": "eslint", "version": "9.1"}, {"name": "vite", "version": "5.0"}]'):
        assert len(st.find_tables(text)) == 1 and st.analyze(text) is None, text


# ---- typing ------------------------------------------------------------------------

@pytest.mark.parametrize("header, expected", [
    ("Vorname", ("PERSON", "first")), ("first_name", ("PERSON", "first")), ("firstName", ("PERSON", "first")),
    ("Nachname", ("PERSON", "last")), ("Familienname", ("PERSON", "last")), ("Surname", ("PERSON", "last")),
    ("Name", ("PERSON", "full")), ("Kunde", ("PERSON", "full")), ("Ansprechpartner", ("PERSON", "full")),
    ("Firma", ("ORGANIZATION", "org")), ("Company", ("ORGANIZATION", "org")),
    ("Adresse", ("STREET_ADDRESS", "street")), ("Straße", ("STREET_ADDRESS", "street")), ("Anschrift", ("STREET_ADDRESS", "street")),
    ("PLZ", ("STREET_ADDRESS", "plz")), ("Postleitzahl", ("STREET_ADDRESS", "plz")), ("zip_code", ("STREET_ADDRESS", "plz")),
    ("Ort", ("LOCATION", "city")), ("City", ("LOCATION", "city")), ("PLZ/Ort", ("STREET_ADDRESS", "street")),
    ("Telefon", ("PHONE_NUMBER", "")), ("Mobil", ("PHONE_NUMBER", "")), ("Tel.", ("PHONE_NUMBER", "")),
    ("Telefon (privat)", ("PHONE_NUMBER", "")), ("phone_number", ("PHONE_NUMBER", "")),
    ("E-Mail", ("EMAIL_ADDRESS", "")), ("E-Mail-Adresse", ("EMAIL_ADDRESS", "")), ("email", ("EMAIL_ADDRESS", "")),
    ("IBAN", ("IBAN_CODE", "")), ("BIC", ("BIC_CODE", "")), ("Geburtsdatum", ("DATE_OF_BIRTH", "")),
    ("Geb.-Datum", ("DATE_OF_BIRTH", "")), ("date_of_birth", ("DATE_OF_BIRTH", "")), ("SVNR", ("AT_SVNR", "")),
    ("UID", ("AT_DE_UID", "")), ("UID-Nummer", ("AT_DE_UID", "")), ("Steuernummer", ("AT_DE_TAX_ID", "")),
])
def test_headers_say_what_a_column_holds(header, expected):
    hint = st.header_hint(header)
    assert hint is not None and (hint.entity_type, hint.role) == expected


@pytest.mark.parametrize("header", ["Kunden-Nr.", "Kundennummer", "customer_id", "Firma ID", "Datum", "Rechnungsdatum", "Status",
                                    "Betrag", "Produktname", "file_name", "Dateiname", "username", "hostname", "Artikel",
                                    "Kunde seit", "Ort-Code", "id", "Menge", "Beschreibung"])
def test_headers_of_ids_dates_and_things_say_nothing(header):
    assert st.header_hint(header) is None


def test_a_header_needs_values_that_fit_it():
    # "Name" over products, "Telefon" over extension numbers, "Geburtsdatum" over free text: not personal.
    assert typed("Name;Telefon;Geburtsdatum;E-Mail\nToaster 2000;12;unbekannt;-\nMixer X5;17;siehe Akt;-\nKanne 1l;23;?;-") == {}
    # The same headers over values that are what the header says.
    assert typed("Name;Telefon;Geburtsdatum;E-Mail\nAnna Huber;0664 1234567;14.05.1985;a@b.at\nPeter Maier;01 5871234;1990-01-31;p@b.at") == \
        {"Name": "PERSON", "Telefon": "PHONE_NUMBER", "Geburtsdatum": "DATE_OF_BIRTH", "E-Mail": "EMAIL_ADDRESS"}


def test_a_vague_header_counts_only_next_to_another_personal_column():
    alone = "Name;Bestand\nSchmidt;4\nFischer;7\nWagner;1"
    assert typed(alone) == {}
    assert typed(alone.replace("Bestand", "Telefon").replace(";4", ";0664 1234567").replace(";7", ";0664 7654321")
                 .replace(";1", ";0664 1112223")) == {"Name": "PERSON", "Telefon": "PHONE_NUMBER"}
    # With the language model the values themselves can back the header.
    names = FakeDetector({"Schmidt": "PERSON", "Fischer": "PERSON", "Wagner": "PERSON"})
    assert typed(alone, names, "full") == {"Name": "PERSON"}
    assert typed("Ort;Einwohner\nGraz;300000\nWien;2000000\nLinz;200000") == {}


def test_values_alone_decide_when_they_are_unambiguous():
    detector = FakeDetector({"a@b.at": "EMAIL_ADDRESS", "p@b.at": "EMAIL_ADDRESS", "e@b.at": "EMAIL_ADDRESS",
                             "+43 664 1234567": "PHONE_NUMBER", "0664 7654321": "PHONE_NUMBER", "01 5871234": "PHONE_NUMBER",
                             "AT61 1904 3002 3457 3201": "IBAN_CODE"}, fast=("EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE"))
    text = "Spalte A;Spalte B;Telefon;Konto\na@b.at;+43 664 1234567;p@b.at;AT61 1904 3002 3457 3201\n" \
           "p@b.at;0664 7654321;e@b.at;Rest\ne@b.at;01 5871234;a@b.at;offen\n"
    # No header says so (and one says something else), the values do. One IBAN among three values is not a column.
    assert typed(text, detector) == {"Spalte A": "EMAIL_ADDRESS", "Spalte B": "PHONE_NUMBER", "Telefon": "EMAIL_ADDRESS"}


def test_names_found_by_the_language_model_need_most_of_the_column():
    people = {name: "PERSON" for name in ("Schmidt", "Fischer", "Wagner", "Becker", "Hoffmann")}
    text = "Betreff;Menge;Lager\n" + "".join(f"{name};{index};A\n" for index, name in enumerate(people))
    assert typed(text, FakeDetector(people), "full") == {"Betreff": "PERSON"}
    assert typed(text, FakeDetector({"Schmidt": "PERSON", "Fischer": "PERSON"}), "full") == {}
    assert typed(text, FakeDetector(people), "fast") == {}   # the fast check has no language model


def test_first_name_and_surname_of_a_row_are_one_person():
    found = groups("Vorname;Nachname;Ort\nAnna;Huber;Graz\nPeter;Huber;Wien\n;Maier;Linz\nEva;;Linz\n")
    assert found["Vorname + Nachname"] == ("PERSON", ["Anna Huber", "Peter Huber", "Maier", "Eva"])
    # "Name; Vorname": next to a first name, the name is the surname.
    assert groups("Name;Vorname;E-Mail\nHuber;Anna;a@b.at\nMaier;Peter;p@b.at\n")["Vorname + Name"] == \
        ("PERSON", ["Anna Huber", "Peter Maier"])


def test_titles_companies_addresses_and_mixed_cells():
    found = groups("Kunde;Anschrift;Telefon;Geburtsdatum\n"
                   "Herr Mag. Lukas Maier;Mariahilfer Straße 42/3, 1070 Wien;+43 664 1234567;14.05.1985\n"
                   "Frau Dr. Anna Berger, MSc;Hauptplatz 1;k.A.;1990-01-31T00:00:00\n"
                   "K-10023;Postfach;0664/7654321;unbekannt\n")
    assert found["Kunde"] == ("PERSON", ["Lukas Maier", "Anna Berger"])                    # titles are not part of a name
    assert found["Anschrift"] == ("STREET_ADDRESS", ["Mariahilfer Straße 42/3", "1070 Wien", "Hauptplatz 1", "Postfach"])
    assert found["Telefon"] == ("PHONE_NUMBER", ["+43 664 1234567", "0664/7654321"])       # "k.A." is not a number
    assert found["Geburtsdatum"] == ("DATE_OF_BIRTH", ["14.05.1985", "1990-01-31"])
    assert groups("Kunde;E-Mail\nHuber GmbH;a@b.at\nAlpenTech Ges.m.b.H.;p@b.at\nAnna Berger;e@b.at")["Kunde"][0] == "ORGANIZATION"
    paired = groups("Straße;Hausnummer;PLZ;Ort;Telefon\nHauptstraße;5;8010;Graz;0664 1234567\nRing;12a;1010;Wien;0664 7654321\n")
    assert paired["Straße + Hausnummer"] == ("STREET_ADDRESS", ["Hauptstraße 5", "Ring 12a"])
    assert paired["PLZ + Ort"] == ("STREET_ADDRESS", ["8010 Graz", "1010 Wien"])


# ---- masking and turning back --------------------------------------------------------

def test_every_cell_of_a_personal_column_is_masked_and_turns_back_exactly(make_engine):
    engine = make_engine({})
    masked = anon(engine, "s", CSV)["texts"][0]
    assert masked == MASKED    # ids, status and amounts stay; the title stays in front of the name
    assert engine.deanonymize("s", [masked]) == [CSV]
    assert engine.deanonymize("s", ["[[PERSON_1]] / [[PERSON_2v2]] [[PERSON_2v3]]"]) == ["Anna Huber / Max Koch"]


@pytest.mark.parametrize("text", [
    "| Name | E-Mail |\n|---|---|\n| Anna Huber | a@b.at |\n| Herr Peter Maier | p@b.at |\n\nDanke, Anna Huber!",
    "<content>\n1: Nachname,Vorname,Mail\n2: Huber,Anna,a@b.at\n3: Maier,Peter,p@b.at\n</content>",
    'Name;Notiz;Mail\n"Huber, Anna";"sagt ""ja""";a@b.at\n"  Peter Maier ";ok;p@b.at\n',
    json.dumps([{"name": "Anna Huber", "mail": "a@b.at", "n": 1}, {"name": "Peter Maier", "mail": "p@b.at", "n": None}], indent=1),
    '{"name": "Anna Huber", "mail": "a@b.at", "notiz": "sagt \\"ja\\""}\n{"name": "Peter M\\u0061ier", "mail": "p@b.at", "notiz": ""}\n',
    "id\tname\tmail\n1\tAnna  Huber\ta@b.at\n2\tPeter Maier\tp@b.at\n",
])
def test_every_format_turns_back_exactly(make_engine, text):
    engine = make_engine({})
    masked = anon(engine, "s", text)["texts"][0]
    for clear in ("Huber", "Maier", "a@b.at", "p@b.at"):
        assert clear not in masked, (clear, masked)
    back = engine.deanonymize("s", [masked])[0]
    # White space inside a value is one space, as everywhere; a value written with escapes comes back as the value.
    assert back == text.replace("Anna  Huber", "Anna Huber").replace("M\\u0061ier", "Maier")


def test_a_json_document_keeps_its_shape(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON"}, fast=("PERSON",))
    anon(engine, "s", "Bitte an Lukas Maier.", "fast")
    value = {"total": 2, "ok": True, "next": None, "Lukas Maier": "ein Schlüssel", "rows": [
        {"id": 1, "name": "Anna Huber", "mail": "a@b.at", "saldo": -12.5, "tags": ["neu", "Lukas Maier"],
         "notiz": 'sagt "hallo"\n zu Lukas Maier \\ Ende'},
        {"id": 2, "name": "Peter Maier", "mail": "p@b.at", "saldo": 0, "tags": [], "notiz": ""}]}
    text = json.dumps(value, ensure_ascii=False)
    masked = json.loads(anon(engine, "s", text, "fast", format="json")["texts"][0])
    assert masked == {"total": 2, "ok": True, "next": None, "Lukas Maier": "ein Schlüssel", "rows": [
        {"id": 1, "name": "[[PERSON_2]]", "mail": "[[EMAIL_ADDRESS_1]]", "saldo": -12.5, "tags": ["neu", "[[PERSON_1]]"],
         "notiz": 'sagt "hallo"\n zu [[PERSON_1]] \\ Ende'},
        {"id": 2, "name": "[[PERSON_3]]", "mail": "[[EMAIL_ADDRESS_2]]", "saldo": 0, "tags": [], "notiz": ""}]}
    # Known values only: nothing is typed, the document still stays one.
    known = json.loads(anon(engine, "s", text, "vault", format="json")["texts"][0])
    assert known["rows"][0]["tags"] == ["neu", "[[PERSON_1]]"] and known["rows"][1]["name"] == "[[PERSON_3]]"
    assert list(known) == list(value)
    # Not JSON after all: handled as the text it is.
    assert anon(engine, "s", "kein JSON: Lukas Maier", "fast", format="json")["texts"] == ["kein JSON: [[PERSON_1]]"]


def test_values_of_a_column_follow_the_spelling_rules_in_other_texts(make_engine):
    engine = make_engine({})
    anon(engine, "s", CSV)
    later = "der koch sagt max. 5 Stück; Herr Koch, Anna Huber, HUBER, A. Huber und Huber, Anna; Eva; 0043 664 1234567"
    out = engine.anonymize("s", [{"text": later, "mode": "vault"}], False)["texts"][0]
    # Lower-case name parts and short first names stay; full names, surnames as written, other spellings are masked.
    assert out == ("der koch sagt max. 5 Stück; Herr [[PERSON_2v3]], [[PERSON_1]], [[PERSON_1v4]], [[PERSON_1v5]] und "
                   "[[PERSON_1v6]]; Eva; [[PHONE_NUMBER_1v2]]")
    assert engine.deanonymize("s", [out]) == [later]


def test_lone_names_postal_codes_and_short_names_stay_in_their_cells(make_engine):
    engine = make_engine({})
    text = "Nachname;PLZ;Mail\nKoch;1070;a@b.at\nKlein;8010;p@b.at\nLi;1070;l@b.at\n"
    masked = anon(engine, "s", text)["texts"][0]
    assert masked == ("Nachname;PLZ;Mail\n[[PERSON_1]];[[STREET_ADDRESS_1]];[[EMAIL_ADDRESS_1]]\n"
                      "[[PERSON_2]];[[STREET_ADDRESS_2]];[[EMAIL_ADDRESS_2]]\n[[PERSON_3]];[[STREET_ADDRESS_1]];[[EMAIL_ADDRESS_3]]\n")
    assert engine.deanonymize("s", [masked]) == [text]
    other = "ein klein wenig koch, 1070 Stück, Li-Ion; Frau Koch und KLEIN"
    assert engine.anonymize("s", [{"text": other, "mode": "vault"}], False)["texts"][0] == \
        "ein klein wenig koch, 1070 Stück, Li-Ion; Frau [[PERSON_1]] und [[PERSON_2v2]]"


def test_text_around_a_table_and_the_other_columns_are_checked_as_before(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON", "AT61 1904 3002 3457 3201": "IBAN_CODE", "Sabine Gruber": "PERSON"},
                         fast=("IBAN_CODE",))
    text = ("Liste von Lukas Maier:\nNachname;Notiz;Mail\nHuber;zahlt von AT61 1904 3002 3457 3201;a@b.at\n"
            "Lang;Sabine Gruber fragen;p@b.at\n")
    masked = anon(engine, "s", text, "full")["texts"][0]
    # Around the table and in cells that hold sentences: names as ever.
    assert masked == ("Liste von [[PERSON_3]]:\nNachname;Notiz;Mail\n[[PERSON_1]];zahlt von [[IBAN_CODE_1]];[[EMAIL_ADDRESS_1]]\n"
                      "[[PERSON_2]];[[PERSON_4]] fragen;[[EMAIL_ADDRESS_2]]\n")
    # Other cells get the patterns only (no language model over every cell), and so does free text beyond the first 20 000 characters.
    plan = st.analyze("Nachname;Kürzel;Notiz\n" + "".join(f"Huber;SG;Notiz Nummer {n} zu Sabine Gruber\n" for n in range(1000)))
    assert 19_000 < len(plan.outside) <= st.MAX_PROSE + 700 and plan.inside.count("Sabine Gruber") > 300
    assert plan.inside.count("SG") == 1000 and "Huber" not in plan.inside + plan.outside


# ---- review -----------------------------------------------------------------------

def review(engine, session="s", text=CSV, **more):
    result = anon(engine, session, text, interactive=True, **more)
    return result, engine.pending_reviews(session)[0]["items"]


def test_a_column_is_one_item_of_the_review(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON"}, fast=("PERSON",))
    result = engine.anonymize("s", [{"text": "Bitte an Lukas Maier.", "mode": "fast", "source": "Eingabe"},
                                    {"text": CSV, "mode": "fast", "source": "Werkzeug read · kunden.csv"}], True)
    items = engine.pending_reviews("s")[0]["items"]
    assert result["review"]["count"] == 4 and result["texts"][1] == CSV     # nothing is masked before the decision
    assert items[0] == {"index": 1, "entity_type": "PERSON", "text": "Lukas Maier", "score": 0.9,
                        "context": "Bitte an Lukas Maier.", "source": "Eingabe", "masked": False}
    assert items[1] == {"index": 2, "entity_type": "PERSON", "text": "Vorname + Nachname", "score": None, "context": "",
                        "source": "Werkzeug read · kunden.csv", "masked": False,
                        "column": {"headers": ["Vorname", "Nachname"], "format": "csv", "rows": 3, "count": 3,
                                   "samples": ["Anna Huber", "Max Koch", "Eva Gruber"]}}
    assert [(item["text"], item["entity_type"], item["column"]["count"]) for item in items[2:]] == \
        [("E-Mail", "EMAIL_ADDRESS", 3), ("Telefon", "PHONE_NUMBER", 2)]
    assert engine.attend_review(result["review"]["id"])["items"] == items


def test_a_large_table_is_listed_as_groups_and_in_pages_and_only_asked_placeholders_are_returned(make_engine):
    engine = make_engine({"Konrad Wiesinger": "PERSON"})
    result, _ = review(engine)
    engine.resolve_review(result["review"]["id"], {}, "confirmed")
    assert anon(engine, "s", CSV)["texts"][0] == MASKED
    # A value outside any column, undecided, beside the values the column rules decided.
    anon(engine, "s", "Rückruf an Herrn Mag. Konrad Wiesinger erbeten.", mode="full")
    everything = engine.findings("s")
    assert "groups" not in everything and len(everything["findings"]) == everything["values"]
    by_rule = [f for f in everything["findings"] if f["reason"] == "column"]
    assert len(by_rule) >= 8 and everything["open"] == 1

    grouped = engine.findings("s", limit=50, columns="group")
    assert [f["text"] for f in grouped["findings"]] == ["Konrad Wiesinger"]
    assert (grouped["total"], grouped["values"], grouped["open"]) == (1, everything["values"], 1)
    assert [(g["column"]["label"], g["entity_type"], g["rating"], g["masked"]) for g in grouped["groups"]] == \
        [("E-Mail", "EMAIL_ADDRESS", "confirmed", True), ("Telefon", "PHONE_NUMBER", "confirmed", True),
         ("Vorname + Nachname", "PERSON", "confirmed", True)]
    assert sum(g["count"] for g in grouped["groups"]) == len(by_rule)
    assert all(1 <= len(g["examples"]) <= 3 for g in grouped["groups"])

    # Looking into one group, page by page, in a fixed order.
    people = engine.findings("s", limit=2, columns="only", entity_type="PERSON")
    count = next(g["count"] for g in grouped["groups"] if g["entity_type"] == "PERSON")
    assert (people["total"], len(people["findings"]), people["offset"]) == (count, 2, 0)
    rest = engine.findings("s", limit=50, offset=2, columns="only", entity_type="PERSON")
    assert len(rest["findings"]) == count - 2
    listed = [f["index"] for f in people["findings"] + rest["findings"]]
    assert listed == sorted(listed) and {f["entity_type"] for f in rest["findings"]} == {"PERSON"}
    # Undecided values come first in a page of everything.
    assert engine.findings("s", limit=1)["findings"][0]["text"] == "Konrad Wiesinger"

    # Placeholders: all of them, or only the ones a request carried.
    full = engine.tokens("s")
    wanted = sorted(full)[:2]
    assert engine.tokens("s", wanted) == {token: full[token] for token in wanted}
    assert engine.tokens("s", ["[[PERSON_999]]", "kein Platzhalter", "[[PERSON_1v9]]", ""]) == {}
    assert engine.tokens("s", []) == {}

    client = TestClient(create_app(engine, "geheim"))
    auth = {"Authorization": "Bearer geheim"}
    assert client.post("/v1/sessions/s/tokens", headers=auth, json={"tokens": wanted + ["[[PERSON_999]]"]}).json() == \
        {"tokens": {token: full[token] for token in wanted}}
    paged = client.get("/v1/sessions/s/findings?limit=1&columns=only&type=PERSON", headers=auth).json()
    assert (len(paged["findings"]), paged["total"]) == (1, count)
    assert client.get("/v1/sessions/s/findings?limit=999999", headers=auth).status_code == 422
    assert client.get("/v1/sessions/s/findings", headers=auth).json()["findings"] == everything["findings"]


MAILS = ("Nachname;E-Mail;E-Mail privat\nHuber;a@b.at;a@privat.at\nKoch;k@b.at;k@privat.at\n"
         "Gruber;g@b.at;g@privat.at\n")


def test_columns_of_the_same_type_are_listed_and_rated_apart(make_engine):
    engine = make_engine({})
    result, _ = review(engine, text=MAILS)
    engine.resolve_review(result["review"]["id"], {}, "once")
    anon(engine, "s", MAILS)
    groups = engine.findings("s", columns="group")["groups"]
    assert [(g["column"], g["entity_type"], g["rating"], g["count"]) for g in groups] == [
        ({"label": "E-Mail", "source": "Werkzeug read · kunden.csv"}, "EMAIL_ADDRESS", "once", 3),
        ({"label": "E-Mail privat", "source": "Werkzeug read · kunden.csv"}, "EMAIL_ADDRESS", "once", 3),
        ({"label": "Nachname", "source": "Werkzeug read · kunden.csv"}, "PERSON", "once", 3)]
    work, private = groups[0], groups[1]
    assert work["key"] != private["key"] and work["examples"] == ["a@b.at", "k@b.at", "g@b.at"]
    only = engine.findings("s", columns="only", column=private["key"])["findings"]
    assert sorted(f["text"] for f in only) == ["a@privat.at", "g@privat.at", "k@privat.at"]

    # One column called a false positive: only its values are released, the other column stays.
    assert engine.decide_column("s", private["key"], "false_positive") == {"status": "ok", "values": 3}
    assert engine.decide_column("s", "unbekannt", "confirmed") is None
    assert engine.decide_column("t", private["key"], "confirmed") is None
    after = {g["column"]["label"]: (g["key"], g["rating"], g["masked"]) for g in engine.findings("s", columns="group")["groups"]}
    assert after["E-Mail privat"] == (private["key"], "false_positive", False)
    assert after["E-Mail"] == (work["key"], "once", True)
    masked = anon(engine, "s", MAILS)["texts"][0]
    assert "[[EMAIL_ADDRESS_1]];a@privat.at" in masked and "k@privat.at" in masked
    assert engine.store.events(kind="decision")[0]["data"]["column"] == private["key"]

    # Deleting the chat takes its columns along.
    engine.delete_session("s")
    assert engine.store.db.execute("SELECT COUNT(*) FROM column_members WHERE session_id='s'").fetchone()[0] == 0


def test_a_column_is_rated_anew_over_http(make_engine):
    engine = make_engine({})
    result, _ = review(engine, text=MAILS)
    engine.resolve_review(result["review"]["id"], {}, "once")
    anon(engine, "s", MAILS)
    client = TestClient(create_app(engine, "geheim"))
    auth = {"Authorization": "Bearer geheim"}
    groups = client.get("/v1/sessions/s/findings?columns=group", headers=auth).json()["groups"]
    key = next(g["key"] for g in groups if g["column"]["label"] == "E-Mail")
    listed = client.get(f"/v1/sessions/s/findings?columns=only&column={key}", headers=auth).json()
    assert sorted(f["text"] for f in listed["findings"]) == ["a@b.at", "g@b.at", "k@b.at"]
    assert client.get("/v1/sessions/s/findings?columns=only&column=a/b", headers=auth).status_code == 422
    assert client.post("/v1/sessions/s/columns", headers=auth, json={"key": key, "decision": "false_positive"}).json() == \
        {"status": "ok", "values": 3}
    assert client.post("/v1/sessions/s/columns", headers=auth, json={"key": key, "decision": "vielleicht"}).status_code == 400
    assert client.post("/v1/sessions/s/columns", headers=auth, json={"key": "gibtsnicht", "decision": "once"}).status_code == 404
    assert client.post("/v1/sessions/s/columns", headers=auth, json={"key": "a b", "decision": "once"}).status_code == 422
    ratings = {g["column"]["label"]: g["rating"] for g in client.get("/v1/sessions/s/findings?columns=group", headers=auth).json()["groups"]}
    assert ratings == {"E-Mail": "false_positive", "E-Mail privat": "once", "Nachname": "once"}


def test_a_column_called_a_false_positive_in_the_review_is_listed_and_can_be_rated_anew(make_engine):
    engine = make_engine({})
    result, items = review(engine)
    mails = next(item["index"] for item in items if item["text"] == "E-Mail")
    engine.resolve_review(result["review"]["id"], {mails: "false_positive"}, "once")
    assert "anna.huber@example.at" in anon(engine, "s", CSV)["texts"][0]
    found = engine.findings("s", columns="group")
    group = next(g for g in found["groups"] if g["column"]["label"] == "E-Mail")
    assert {k: group[k] for k in ("entity_type", "rating", "masked", "count")} == \
        {"entity_type": "EMAIL_ADDRESS", "rating": "false_positive", "masked": False, "count": 3}
    assert group["examples"] == ["anna.huber@example.at", "max.koch@example.at", "eva@example.org"]
    assert group["column"]["source"] == "Werkzeug read · kunden.csv"
    # Not values of the vault (no placeholder): `values` counts as before.
    assert found["values"] == engine.findings("s")["values"]
    only = engine.findings("s", columns="only", column=group["key"])
    assert only["total"] == 3 and {(f["text"], f["token"], f["rating"], f["reason"], f["masked"]) for f in only["findings"]} == {
        (text, "", "false_positive", "column", False) for text in ("anna.huber@example.at", "max.koch@example.at", "eva@example.org")}

    # Rated anew: masked from the next time the table comes.
    assert engine.decide_column("s", group["key"], "once") == {"status": "ok", "values": 3}
    masked = anon(engine, "s", CSV)["texts"][0]
    assert "@example" not in masked and "[[EMAIL_ADDRESS_1]]" in masked
    after = next(g for g in engine.findings("s", columns="group")["groups"] if g["key"] == group["key"])
    assert (after["rating"], after["masked"], after["count"]) == ("once", True, 3)


def test_mask_and_remember_a_column_holds_in_every_chat(make_engine):
    engine = make_engine({})
    result, _ = review(engine)
    assert engine.resolve_review(result["review"]["id"], {}, "confirmed") == {"status": "resolved", "count": 3}
    assert anon(engine, "s", CSV)["texts"][0] == MASKED
    # One rule per column is kept, no decision per value.
    assert engine.decisions() == []
    assert sorted((r["scope_id"], r["entity_type"], r["label"], r["decision"]) for r in engine.column_rules()) == \
        [(GLOBAL, "EMAIL_ADDRESS", "E-Mail", "confirmed"), (GLOBAL, "PERSON", "Vorname + Nachname", "confirmed"),
         (GLOBAL, "PHONE_NUMBER", "Telefon", "confirmed")]
    assert {(finding["rating"], finding["reason"]) for finding in engine.findings("s")["findings"]} == {("confirmed", "column")}
    # Another chat: the same table is masked without a question, also with a new row.
    assert anon(engine, "t", CSV, interactive=True)["review"] is None
    more = CSV + "1004;Petra;Novak;petra@example.at;+43 664 1234567;aktiv;1,00\n"
    result = anon(engine, "t", more, interactive=True)
    assert result["review"] is None and "Petra" not in result["texts"][0] and "petra@" not in result["texts"][0]
    # A table with other columns is another table: its column is asked about.
    other = "Nachname;Ort\nHuber;Wien\nKoch;Graz\n"
    assert anon(engine, "t", other, interactive=True)["review"] is not None
    # Without the rule the next table is asked about again.
    rule = next(r for r in engine.column_rules() if r["entity_type"] == "PERSON")
    assert engine.drop_column_rule(rule["id"]) and not engine.drop_column_rule(rule["id"])
    assert [item["text"] for item in review(engine, "u")[1]] == ["Vorname + Nachname"]


def test_only_this_chat_asks_again_in_the_next_one(make_engine):
    engine = make_engine({})
    result, _ = review(engine)
    engine.resolve_review(result["review"]["id"], {}, "once")
    assert anon(engine, "s", CSV)["texts"][0] == MASKED
    assert engine.decisions() == []
    assert {(r["scope_id"], r["decision"]) for r in engine.column_rules()} == {("s", "confirmed")}
    assert {finding["rating"] for finding in engine.findings("s")["findings"]} == {"once"}
    assert anon(engine, "s", CSV, interactive=True)["review"] is None
    assert anon(engine, "t", CSV, interactive=True)["review"]["count"] == 3


def test_a_false_positive_for_a_column_holds_for_this_chat_only(make_engine):
    engine = make_engine({"Anna Huber": "PERSON"})
    result, items = review(engine)
    names = next(item["index"] for item in items if item["text"] == "Vorname + Nachname")
    engine.resolve_review(result["review"]["id"], {names: "false_positive"}, "confirmed")
    masked = anon(engine, "s", CSV)["texts"][0]
    assert "1001;Anna;Huber;[[EMAIL_ADDRESS_1]];[[PHONE_NUMBER_1]]" in masked and "Dr. Eva;Gruber" in masked
    # Nothing of the column is on the general list of values that are never masked.
    assert engine.decisions() == [] and engine.stats()["decisions"] == {}
    assert [(r["scope_id"], r["decision"]) for r in engine.column_rules() if r["entity_type"] == "PERSON"] == [("s", "false_positive")]
    # In this chat the names are not asked about again, wherever they come up.
    assert engine.anonymize("s", [{"text": "Anna Huber fragt.", "mode": "full"}, {"text": CSV, "mode": "fast"}], True)["review"] is None
    assert {f["text"]: f["rating"] for f in engine.findings("s")["findings"] if f["entity_type"] == "PERSON"} == {}
    # The next chat asks again, and a value can still be rated on its own.
    assert [item["text"] for item in review(engine, "t")[1]] == ["Vorname + Nachname"]
    engine.decide("s", [{"entity_type": "PERSON", "text": "Anna Huber", "decision": "confirmed"}])
    assert "1001;[[PERSON_1v2]];[[PERSON_1v3]];" in anon(engine, "s", CSV)["texts"][0]


def test_a_false_positive_releases_what_was_masked_without_a_decision(make_engine):
    engine = make_engine({})
    assert anon(engine, "s", CSV)["texts"][0] == MASKED                      # nobody there: masked
    result, items = review(engine)
    assert [item["masked"] for item in items] == [True, True, True]
    engine.resolve_review(result["review"]["id"], {}, "false_positive")
    assert anon(engine, "s", CSV)["texts"][0] == CSV
    assert engine.deanonymize("s", [MASKED]) == [CSV]                        # what the model already has still turns back
    assert all(d["scope_id"] == "s" for d in engine.decisions())


def test_single_findings_and_columns_are_decided_together(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON", "LoggerFactory": "ORGANIZATION", "Anna Huber": "PERSON"})
    result = engine.anonymize("s", [{"text": "Lukas Maier prüft LoggerFactory und fragt Anna Huber.", "mode": "full", "source": "Eingabe"},
                                    {"text": CSV, "mode": "fast", "source": "Werkzeug bash"}], True)
    items = engine.pending_reviews("s")[0]["items"]
    assert [item["text"] for item in items] == ["Lukas Maier", "LoggerFactory", "Anna Huber", "Vorname + Nachname", "E-Mail", "Telefon"]
    # What is said about a single value has the last word over what is said about its column.
    engine.resolve_review(result["review"]["id"], {2: "false_positive", 3: "false_positive", 5: "once"}, "confirmed")
    texts = engine.anonymize("s", [{"text": "Lukas Maier prüft LoggerFactory und fragt Anna Huber.", "mode": "full"},
                                   {"text": CSV, "mode": "fast"}], False)["texts"]
    assert texts[0] == "[[PERSON_1]] prüft LoggerFactory und fragt Anna Huber."
    assert "1001;Anna;Huber;[[EMAIL_ADDRESS_1]];[[PHONE_NUMBER_1]]" in texts[1] and "1002;[[PERSON_2v2]];[[PERSON_2v3]]" in texts[1]
    scopes = {(d["entity_type"], d["text"]): (d["scope_id"], d["decision"]) for d in engine.decisions()}
    assert scopes[("PERSON", "Anna Huber")] == (GLOBAL, "false_positive")
    assert ("EMAIL_ADDRESS", "eva@example.org") not in scopes              # columns are kept as rules
    assert {r["label"]: (r["scope_id"], r["decision"]) for r in engine.column_rules()} == {
        "Vorname + Nachname": (GLOBAL, "confirmed"), "E-Mail": ("s", "confirmed"), "Telefon": (GLOBAL, "confirmed")}


def test_values_that_are_already_decided_are_not_asked_about(make_engine):
    engine = make_engine({})
    engine.decide(GLOBAL, [{"entity_type": "PERSON", "text": "Anna Huber", "decision": "false_positive"},
                           {"entity_type": "PERSON", "text": "Max Koch", "decision": "confirmed"},
                           {"entity_type": "PHONE_NUMBER", "text": "0043 664 123 45 67", "decision": "confirmed"}])
    result, items = review(engine)
    assert [(item["text"], item["column"]["count"]) for item in items] == [("Vorname + Nachname", 1), ("E-Mail", 3), ("Telefon", 1)]
    assert "1001;Anna;Huber;" in result["texts"][0] and "1002;[[PERSON_1v2]];[[PERSON_1v3]];" in result["texts"][0]
    assert "[[PHONE_NUMBER_1]];aktiv;12,50" in result["texts"][0]             # the decision covers every spelling


def test_two_tables_with_the_same_column_are_one_item(make_engine):
    engine = make_engine({})
    second = "Nachname;Mail\nHuber;x@b.at\nNovak;y@b.at\n"
    result = engine.anonymize("s", [{"text": "Nachname;Mail\nHuber;a@b.at\nMaier;p@b.at\n", "mode": "fast", "source": "eins"},
                                    {"text": second, "mode": "fast", "source": "zwei"}], True)
    assert [(item["text"], item["column"]["count"], item["source"]) for item in engine.pending_reviews("s")[0]["items"]] == \
        [("Nachname", 3, "eins"), ("Mail", 4, "eins")]
    engine.resolve_review(result["review"]["id"], {}, "once")
    assert anon(engine, "s", second)["texts"][0] == "Nachname;Mail\n[[PERSON_1]];[[EMAIL_ADDRESS_1]]\n[[PERSON_2]];[[EMAIL_ADDRESS_2]]\n"
    assert engine.decisions() == [] and [(r["scope_id"], r["label"]) for r in engine.column_rules()] == [("s", "Mail"), ("s", "Nachname")]


# ---- nobody there ---------------------------------------------------------------------

def test_unattended_requests_mask_columns_and_ask_later_as_one_item(make_engine):
    engine = make_engine({})
    result = anon(engine, "s", CSV, interactive=True)
    assert engine.wait_review(result["review"]["id"], timeout=2) == "unattended"
    assert anon(engine, "s", CSV)["texts"][0] == MASKED                      # what the plugin asks for next
    assert {finding["rating"] for finding in engine.findings("s")["findings"]} == {"open"}
    # The next request with somebody there: the columns again, not their values one by one.
    answer = "Das sind [[PERSON_1v2]] [[PERSON_1v3]] und [[PERSON_2]]."
    again = engine.anonymize("s", [{"text": CSV, "mode": "fast", "source": "Werkzeug read"}, {"text": answer, "mode": "vault"}], True)
    items = engine.pending_reviews("s")[0]["items"]
    assert again["texts"][0] == MASKED and [(item["text"], item["masked"]) for item in items] == \
        [("Vorname + Nachname", True), ("E-Mail", True), ("Telefon", True)]
    # Without the table in the request, values that are still in play are asked about one by one.
    alone = engine.anonymize("s", [{"text": answer, "mode": "vault"}], True)
    assert sorted(item["text"] for item in engine.pending_reviews("s")[0]["items"]) == ["Anna Huber", "Max Koch"]
    engine.resolve_review(alone["review"]["id"], {}, "confirmed")
    assert {f["text"]: f["rating"] for f in engine.findings("s")["findings"] if f["rating"] != "open"} == \
        {"Anna Huber": "confirmed", "Max Koch": "confirmed"}


# ---- caches ---------------------------------------------------------------------------

def test_a_repeated_table_costs_lookups_only(make_engine):
    engine = make_engine({})
    history = [{"text": "Systemprompt", "mode": "vault"}, {"text": CSV, "mode": "fast", "source": "Werkzeug read"}]
    first = engine.anonymize("s", history, False)["texts"]
    calls, typed_before, masked_before = engine.detector.calls, engine.structures.misses, engine.masked.misses
    epoch = engine.vault("s").epoch
    for _ in range(3):
        assert engine.anonymize("s", history, False)["texts"] == first
    assert (engine.detector.calls, engine.structures.misses, engine.vault("s").epoch) == (calls, typed_before, epoch)
    assert engine.masked.misses <= masked_before + 2          # once more under the state the first request left
    # The types of the columns hold for every chat; the masking does not.
    assert anon(engine, "t", CSV)["texts"][0] == MASKED and engine.structures.misses == typed_before
    assert engine.detector.calls == calls
    # A decision is seen at once.
    engine.decide("s", [{"entity_type": "PERSON", "text": "Max Koch", "decision": "false_positive"}])
    assert "1002;Max;Koch;[[EMAIL_ADDRESS_2]]" in engine.anonymize("s", history, False)["texts"][1]
    assert "1002;Max;Koch;" in anon(engine, "t", CSV)["texts"][0]
    # A new value in the chat: the table is masked again and comes out the same.
    engine.anonymize("s", history + [{"text": "Neu: lukas@example.at", "mode": "fast"}], False)
    assert engine.anonymize("s", history, False)["texts"][1] == engine.anonymize("s", history, False)["texts"][1]


def test_many_rows_are_typed_from_a_sample_and_written_at_once(make_engine):
    rows = 3000
    text = "Nr;Vorname;Nachname;Mail\n" + "".join(f"{n};Vor{chr(97 + n % 26)}{chr(97 + n // 26 % 26)}{chr(97 + n // 676)};"
                                                   f"Nach{chr(97 + n % 26)}{chr(97 + n // 26 % 26)}{chr(97 + n // 676)};p{n}@example.at\n"
                                                   for n in range(rows))
    seen = []
    engine = make_engine({})
    analyze = engine.detector.analyze
    engine.detector.analyze = lambda value, mode: seen.append(len(value)) or analyze(value, mode)
    masked = anon(engine, "s", text)["texts"][0]
    assert masked.count("[[PERSON_") == 2 * rows and masked.count("[[EMAIL_ADDRESS_") == rows and "@" not in masked
    assert engine.deanonymize("s", [masked]) == [text]
    # The detectors saw a sample of the columns and what is left of the table, never the cells of the personal columns.
    assert len(seen) == 2 and seen[0] < 5000 and seen[1] < len(text) / 3
    event = engine.store.events(kind="anonymize", limit=1)[0]["data"]
    assert event["new_count"] == 2 * rows and len(event["new_values"]) == 50


# ---- the diary, the database, the interface --------------------------------------------

def test_the_diary_counts_tables_and_columns_without_values_or_headers(make_engine):
    engine = make_engine({})
    result, _ = review(engine)
    engine.resolve_review(result["review"]["id"], {1: "false_positive"}, "once")
    anon(engine, "s", CSV)
    events = {event["kind"]: event["data"] for event in reversed(engine.store.events("s"))}
    assert events["anonymize"]["tables"] == [{"format": "csv", "rows": 3, "columns": 7, "typed": [
        {"type": "PERSON", "by": "header", "header_word": "vorname", "columns": 2, "values": 3},
        {"type": "EMAIL_ADDRESS", "by": "header", "header_word": "email", "columns": 1, "values": 3},
        {"type": "PHONE_NUMBER", "by": "header", "header_word": "telefon", "columns": 1, "values": 2}]}]
    assert events["review_opened"]["columns"] == 3 and events["review_opened"]["column_values"] == 8
    assert events["review_resolved"]["columns"] == [{"type": "PERSON", "values": 3, "decision": "false_positive"},
                                                    {"type": "EMAIL_ADDRESS", "values": 3, "decision": "once"},
                                                    {"type": "PHONE_NUMBER", "values": 2, "decision": "once"}]
    # Only what is text: time stamps and measured milliseconds can spell "664" by chance.
    def texts(value):
        if isinstance(value, str):
            return [value]
        if isinstance(value, dict):
            return [text for key, item in value.items() for text in [key, *texts(item)]]
        if isinstance(value, list):
            return [text for item in value for text in texts(item)]
        return []

    written = json.dumps([[event["kind"], event["session_id"], texts(event["data"])] for event in engine.store.events()], ensure_ascii=False)
    for value in ("Huber", "Koch", "Gruber", "Anna", "example", "664", "Nachname", "Kundennr", "kunden.csv"):
        assert value not in written.replace("Werkzeug read · kunden.csv", ""), value


OLD_SCHEMA = """
CREATE TABLE entities (session_id TEXT NOT NULL, entity_type TEXT NOT NULL, idx INTEGER NOT NULL, norm_key TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active', origin TEXT NOT NULL DEFAULT 'auto', extra_key TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY (session_id, entity_type, idx));
CREATE TABLE surfaces (session_id TEXT NOT NULL, entity_type TEXT NOT NULL, idx INTEGER NOT NULL, variant INTEGER NOT NULL,
    surface TEXT NOT NULL, PRIMARY KEY (session_id, entity_type, idx, variant));
CREATE TABLE aliases (session_id TEXT NOT NULL, alias TEXT NOT NULL, ignore_case INTEGER NOT NULL, entity_type TEXT NOT NULL,
    idx INTEGER NOT NULL, PRIMARY KEY (session_id, alias));
CREATE TABLE decisions (scope_id TEXT NOT NULL, entity_type TEXT NOT NULL, norm_key TEXT NOT NULL, raw_sample TEXT NOT NULL,
    decision TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY (scope_id, entity_type, norm_key));
"""


def test_a_database_from_before_keeps_working(tmp_path):
    path = str(tmp_path / "vault.db")
    old = sqlite3.connect(path)
    old.executescript(OLD_SCHEMA)
    old.execute("INSERT INTO entities (session_id, entity_type, idx, norm_key, origin) VALUES ('s', 'PERSON', 1, 'lukas maier', 'confirmed')")
    old.executemany("INSERT INTO surfaces VALUES ('s', 'PERSON', 1, ?, ?)", [(1, "Lukas Maier"), (2, "L. Maier")])
    old.execute("INSERT INTO aliases VALUES ('s', 'Maier', 0, 'PERSON', 1)")
    old.execute("INSERT INTO decisions (scope_id, entity_type, norm_key, raw_sample, decision) VALUES ('GLOBAL', 'PERSON', 'lukas maier', 'Lukas Maier', 'confirmed')")
    old.commit()
    old.close()
    for _ in range(2):   # the second start finds the column already there
        engine = Engine(Store(path), FakeDetector({}), grace=0.2)
        assert engine.deanonymize("s", ["[[PERSON_1]] und [[PERSON_1v2]]"]) == ["Lukas Maier und L. Maier"]
        assert engine.anonymize("s", [{"text": "Herr Maier und Lukas Maier", "mode": "vault"}], False)["texts"] == \
            ["Herr [[PERSON_1v3]] und [[PERSON_1]]"]
        assert anon(engine, "s", CSV)["texts"][0] == MASKED.replace("PERSON_3", "PERSON_4").replace("PERSON_2", "PERSON_3") \
            .replace("PERSON_1", "PERSON_2")
        engine.store.db.close()
    # What was written is there after a restart, and spellings of cells are not looked for in other texts.
    vault = SessionVault(Store(path), "s")
    assert vault.restore("[[PERSON_3v2]] [[PERSON_3v3]]") == "Max Koch"
    assert vault.replace("max. 5 Stück, Herr Koch") == "max. 5 Stück, Herr [[PERSON_3v3]]"
    columns = [row[1] for row in vault.store.db.execute("PRAGMA table_info(surfaces)")]
    assert columns == ["session_id", "entity_type", "idx", "variant", "surface", "scope"]


def test_the_interface_takes_json_documents_and_returns_column_items(make_engine, tmp_path):
    client = TestClient(create_app(make_engine({}, grace=5), token="geheim", directory=tmp_path))
    auth = {"Authorization": "Bearer geheim"}
    rows = [{"id": 1, "Nachname": "Huber", "E-Mail": "a@b.at"}, {"id": 2, "Nachname": "Maier", "E-Mail": "p@b.at"}]
    body = {"session_id": "s", "items": [{"text": json.dumps(rows), "mode": "fast", "source": "Werkzeug mcp_crm", "format": "json"}]}
    first = client.post("/v1/anonymize", json=body, headers=auth).json()
    items = client.post(f"/v1/review/{first['review']['id']}/attend", headers=auth).json()["items"]
    assert [(item["text"], item["column"]["count"], item["column"]["samples"]) for item in items] == \
        [("Nachname", 2, ["Huber", "Maier"]), ("E-Mail", 2, ["a@b.at", "p@b.at"])]
    client.post(f"/v1/review/{first['review']['id']}/resolve", json={"decisions": [{"index": 2, "decision": "false_positive"}]}, headers=auth)
    masked = client.post("/v1/anonymize", json={**body, "interactive": False}, headers=auth).json()["texts"][0]
    assert json.loads(masked) == [{"id": 1, "Nachname": "[[PERSON_1]]", "E-Mail": "a@b.at"}, {"id": 2, "Nachname": "[[PERSON_2]]", "E-Mail": "p@b.at"}]
    body["items"][0]["format"] = "xml"
    assert client.post("/v1/anonymize", json=body, headers=auth).status_code == 400


# ---- masked texts are kept while nothing new can touch them ----------------------------

def test_a_history_is_masked_anew_only_where_a_new_value_or_a_decision_can_show(make_engine):
    """A chat that grows: plain texts, tables as CSV and as JSON, new values with every turn and
    decisions in between. `verify_reuse` (set for every test engine) masks each kept text afresh
    and compares; here it is made sure that texts are in fact kept, and when they are not."""
    import json as jsonlib
    import random
    rnd = random.Random(7)
    first = ["Anna", "Lukas", "Sabine", "Georg", "Petra", "Thomas", "Maria", "Stefan", "Özlem", "Max"]
    last = ["Huber", "Maier", "Mayer", "Gruber", "Koch", "Weber", "Groß", "Müller", "Novak", "Berger"]
    people = [f"{a} {b}" for a in first for b in last]
    known = {name: "PERSON" for name in people}
    known.update({"AlpenTech GmbH": "ORGANIZATION", "Wien": "LOCATION", "+43 664 1234567": "PHONE_NUMBER"})
    engine = make_engine(known, fast=("PERSON", "ORGANIZATION", "LOCATION", "PHONE_NUMBER"))
    assert engine.verify_reuse

    def row():
        a, b = rnd.choice(first), rnd.choice(last)
        return a, b, f"{a}.{b}@example.at".lower(), f"+43 664 {rnd.randint(1000000, 9999999)}"

    def text():
        kind = rnd.random()
        if kind < 0.25:
            rows = [row() for _ in range(rnd.randint(2, 5))]
            return "Kundennr;Vorname;Nachname;E-Mail;Telefon\n" + "".join(f"{n};{a};{b};{mail};{phone}\n" for n, (a, b, mail, phone) in enumerate(rows))
        if kind < 0.4:
            rows = [row() for _ in range(rnd.randint(2, 4))]
            return jsonlib.dumps({"kunden": [{"id": n, "Vorname": a, "Nachname": b, "E-Mail": mail, "notiz": f"Anruf von {rnd.choice(people)}\nwegen Wien"}
                                             for n, (a, b, mail, _) in enumerate(rows)]}, ensure_ascii=rnd.random() < 0.5)
        words = [rnd.choice(people + last + ["Wien", "WIEN", "AlpenTech", "alpentech gmbh", "0664 1234567", "die Rechnung", "und", "der Termin", "L. Maier"])
                 for _ in range(rnd.randint(2, 7))]
        return "Notiz: " + ", ".join(words) + "."

    history = []
    kept = 0
    for turn in range(120):
        history.append({"text": text(), "mode": "fast", "source": "Werkzeug read"})
        if rnd.random() < 0.2:
            history.append({"text": "Antwort ohne jeden Wert, nur gewöhnliche Wörter.", "mode": "vault", "source": ""})
        if rnd.random() < 0.15:
            engine.decide("s" if rnd.random() < 0.7 else "GLOBAL", [{"entity_type": "PERSON", "text": rnd.choice(people),
                                                                      "decision": rnd.choice(["once", "confirmed", "false_positive", "reset"])}][:1])
        hits = engine.masked.hits
        for item, masked in zip(history, engine.anonymize("s", history, False)["texts"]):
            assert engine.vault("s").restore(masked).replace(" ", "") != "" or not item["text"]
        kept += engine.masked.hits - hits
        if len(history) > 25:
            del history[:5]
    assert kept > 400, kept


def test_a_new_value_voids_only_the_texts_it_stands_in(make_engine):
    engine = make_engine({"Anna Huber": "PERSON", "Peter Maier": "PERSON", "Eva Lang": "PERSON"}, fast=("PERSON",))
    engine.verify_reuse = False   # count what is really masked anew
    history = [{"text": "Bericht über Anna Huber.", "mode": "fast", "source": "Eingabe"},
               {"text": "Eine Notiz ohne Namen, aber mit Eva Lang am Rand.", "mode": "vault", "source": ""},
               {"text": "id;Name;Ort\n1;Anna Huber;Graz\n2;Peter Maier;Wien\n", "mode": "fast", "source": "Werkzeug read"},
               {"text": "Und noch ein Absatz ganz ohne Personen.", "mode": "vault", "source": ""}]
    engine.anonymize("s", history, False)
    misses = engine.masked.misses
    engine.anonymize("s", history, False)
    assert engine.masked.misses == misses, "an unchanged history is masked from the cache"
    history.append({"text": "Jetzt kommt Eva Lang dazu.", "mode": "fast", "source": "Eingabe"})
    texts = engine.anonymize("s", history, False)["texts"]
    # The new text, and the one earlier text the new name stands in; the table and the others are kept.
    assert engine.masked.misses == misses + 2
    assert texts[1] == "Eine Notiz ohne Namen, aber mit [[PERSON_3]] am Rand." and "[[PERSON_3]]" in texts[4]
    assert texts[3] == history[3]["text"]
    # A decision on a value of the chat can show anywhere: everything is masked anew.
    misses = engine.masked.misses
    engine.decide("s", [{"entity_type": "PERSON", "text": "Anna Huber", "decision": "false_positive"}])
    texts = engine.anonymize("s", history, False)["texts"]
    assert engine.masked.misses == misses + 5 and "Anna Huber" in texts[0] and "Anna Huber" in texts[2]
    # A decision in another chat about a value this chat does not hold leaves it alone.
    misses = engine.masked.misses
    engine.anonymize("other", [{"text": "Hier steht Otto Normal.", "mode": "vault", "source": ""}], False)
    other = engine.masked.misses
    engine.decide("other", [{"entity_type": "PERSON", "text": "Otto Normal", "decision": "confirmed"}])
    engine.anonymize("s", history, False)
    assert engine.masked.misses == other


def test_a_value_that_only_stands_in_cells_voids_the_tables_it_stands_in_and_nothing_else():
    from pii_vault.vault import SessionVault, Store
    vault = SessionVault(Store(":memory:"), "s")
    table = "Kundennr;PLZ;Vorname\n1;8010;Max\n2;1070;Jan\n"
    cells = frozenset({("STREET_ADDRESS", "8010"), "8010", ("PERSON", "max"), "max"})
    mark = len(vault.log)
    # A postal code and a first name are masked in their cells only: nothing is looked for in texts.
    vault.add_record("8010", "STREET_ADDRESS", norm_key="8010", searchable=False, texts=("8010",))
    vault.flush()
    assert vault.untouched(mark, table) and vault.untouched(mark, "Im Text steht 8010 einfach so.")
    assert not vault.untouched(mark, table, cells)
    assert vault.untouched(mark, table, frozenset({("STREET_ADDRESS", "1070"), "1070"})), "a table without that value"
    mark = len(vault.log)
    vault.add_record("Anna Huber", "PERSON", texts=("Anna", "Huber"))
    vault.flush()
    assert vault.untouched(mark, table, cells) and not vault.untouched(mark, "Brief an Anna Huber")
    assert not vault.untouched(mark, "x", frozenset({"huber"})), "the spelling of a cell that now has a token"
    mark = len(vault.log)
    vault.set_status(vault.entities[("PERSON", 1)], "released")
    assert not vault.untouched(mark, "ein Text ohne alles"), "a change of state can show anywhere"
