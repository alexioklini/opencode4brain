"""The real detectors (Presidio with the German and English spaCy models) end to end.
Skipped when the models are not installed."""
import json
import re


def run(engine, session, text, mode="full"):
    return engine.anonymize(session, [{"text": text, "mode": mode}], False)["texts"][0]


def test_salutations_titles_and_spelling_variants(real_engine):
    text = ("Sehr geehrter Herr Univ.-Prof. Dr. med. Lukas Maier, bitte leiten Sie das an L. Mayer weiter. "
            "Später schrieb auch Herr Lukas Meier dazu.")
    masked = run(real_engine, "s", text)
    assert not any(name in masked for name in ("Maier", "Mayer", "Meier"))
    assert masked.count("[[PERSON_1") == 3 and "[[PERSON_2" not in masked
    assert masked.startswith("Sehr geehrter Herr Univ.-Prof. Dr. med. [[PERSON_1]],")   # titles stay readable
    assert real_engine.deanonymize("s", [masked]) == [text]
    assert real_engine.deanonymize("s", ["Hallo [[PERSON_1]], erledigt."]) == ["Hallo Lukas Maier, erledigt."]


def test_same_surname_different_first_name_stays_two_people(real_engine):
    masked = run(real_engine, "s", "Teilnehmer sind Lukas Maier und Anna Mayer aus Graz.")
    assert "[[PERSON_1]]" in masked and "[[PERSON_2]]" in masked


def test_phone_formats_are_one_number(real_engine):
    first = run(real_engine, "s", "Rufen Sie an unter +43 (0) 664 123 45 67.")
    assert first == "Rufen Sie an unter [[PHONE_NUMBER_1]]."
    later = run(real_engine, "s", "Alt: 0043-664/1234567 oder +43 -0664 123-45-67 bzw. 0664 1234567.", "vault")
    assert later.count("[[PHONE_NUMBER_1") == 3 and "664" not in later


def test_company_and_its_numbers(real_engine):
    text = ("Vertrag mit AlpenTech Ges.m.b.H. (FN 123456a, UID ATU12345678, Steuernummer 12 345/6789). "
            "Kurzform: Alpentech GmbH bzw. Alpentech.")
    masked = run(real_engine, "s", text)
    assert "lpentech" not in masked.lower() and masked.count("[[ORGANIZATION_1") == 3
    for token in ("[[AT_DE_COMPANY_REG_1]]", "[[AT_DE_UID_1]]", "[[AT_DE_TAX_ID_1]]"):
        assert token in masked
    posting = run(real_engine, "s", "Buchung auf KZ 000 mit Steuercode 20 und USt 20 %.")
    assert posting == "Buchung auf KZ 000 mit Steuercode 20 und USt 20 %."


def test_address_birth_date_and_secrets_but_not_timestamps(real_engine):
    text = ("Kunde wohnhaft Mariahilfer Straße 42/3, A-1070 Wien, geb. 14.05.1985. "
            "Log timestamp: 2026-11-29 07:51:00. "
            "DB: postgres://admin:SuperSecret99@db.internal:5432/prod "
            "Key: sk-proj-abcdefghijklmnopqrstuvwxyz123456")
    masked = run(real_engine, "s", text)
    for clear in ("Mariahilfer", "1070", "14.05.1985", "SuperSecret99", "sk-proj-"):
        assert clear not in masked, clear
    assert "2026-11-29 07:51:00" in masked
    assert run(real_engine, "s", "Lieferung an Mariahilfer Str. 42/3.", "vault").startswith("Lieferung an [[STREET_ADDRESS_1")


def test_bank_and_identity_numbers(real_engine):
    text = ("Mail lukas.maier@example.at, IBAN AT61 1904 3002 3457 3201, BIC RLNWATWW, SVNR 1237 010180, "
            "Reisepass P1234567, Steuer-ID 12345678901.")
    masked = run(real_engine, "s", text, "fast")
    for token in ("[[EMAIL_ADDRESS_1]]", "[[IBAN_CODE_1]]", "[[BIC_CODE_1]]", "[[AT_SVNR_1]]", "[[PASSPORT_ID_1]]",
                  "[[AT_DE_TAX_ID_1]]"):
        assert token in masked, (token, masked)


def test_fast_mode_finds_patterns_and_names_with_a_known_first_name(real_engine):
    # since 1.10.2 a name with a known first name is found by patterns too (vornamen.py)
    masked = run(real_engine, "s", "Markus Weber zahlt von AT61 1904 3002 3457 3201.", "fast")
    assert masked == "[[PERSON_1]] zahlt von [[IBAN_CODE_1]]."
    assert run(real_engine, "s2", "Kunde Weber zahlt von AT61 1904 3002 3457 3201.", "fast") == "Kunde Weber zahlt von [[IBAN_CODE_1]]."


def test_ordinary_text_and_code_stay_untouched(real_engine):
    text = ("Am 01.02.2026 um 14:30 erscheint Version 2.4.1. Betrag 1.234,56 EUR, Server 192.168.1.214, "
            "const max = Math.max(a, b); return path.join(dir, 'README.md')")
    assert run(real_engine, "s", text) == text


def test_english_text(real_engine):
    masked = run(real_engine, "s", "Please contact John Doe at Acme Inc. about the invoice; his number is +44 20 7946 0958.")
    assert "John Doe" not in masked and "Acme" not in masked and "7946" not in masked


def test_structured_data_and_tool_roundtrip(real_engine):
    prompt = run(real_engine, "s", "Suche Rechnung von Markus Weber (IBAN AT61 1904 3002 3457 3201).")
    assert prompt == "Suche Rechnung von [[PERSON_1]] (IBAN [[IBAN_CODE_1]])."
    args = real_engine.deanonymize("s", ["[[PERSON_1]]", "[[IBAN_CODE_1]]"])
    assert args == ["Markus Weber", "AT61 1904 3002 3457 3201"]
    xml = "<Invoice><Customer>Markus\n  Weber</Customer><IBAN>AT61\n1904 3002 3457 3201</IBAN></Invoice>"
    assert run(real_engine, "s", xml, "vault") == \
        "<Invoice><Customer>[[PERSON_1]]</Customer><IBAN>[[IBAN_CODE_1]]</IBAN></Invoice>"
    found = run(real_engine, "t", json.dumps({"kunde": {"name": "Anna Berger", "mail": "anna.berger@example.at"}}))
    assert json.loads(found) == {"kunde": {"name": "[[PERSON_1]]", "mail": "[[EMAIL_ADDRESS_1]]"}}
    tagged = run(real_engine, "u", "<Kunde><Name>Herr Peter Huber</Name><Tel>+43 1 5551234</Tel></Kunde>")
    assert tagged == "<Kunde><Name>Herr [[PERSON_1]]</Name><Tel>[[PHONE_NUMBER_1]]</Tel></Kunde>"


def test_review_with_real_detection(real_engine):
    text = "Bitte sende den Bericht an Herrn Mag. Lukas Maier (+43 (0) 664 987 65 43, ATU12345678) und prüfe das Modul LoggerFactory."
    first = real_engine.anonymize("s", [{"text": text, "mode": "full", "source": "Eingabe"}], True)
    items = real_engine.pending_reviews("s")[0]["items"]
    assert {"PERSON", "PHONE_NUMBER", "AT_DE_UID"} <= {item["entity_type"] for item in items}
    assert next(item for item in items if item["entity_type"] == "PERSON")["text"] == "Lukas Maier"
    wrong = {item["index"]: "false_positive" for item in items if "LoggerFactory" in item["text"]}
    real_engine.resolve_review(first["review"]["id"], wrong, "confirmed")
    masked = run(real_engine, "s", text)
    assert masked == ("Bitte sende den Bericht an Herrn Mag. [[PERSON_1]] ([[PHONE_NUMBER_1]], [[AT_DE_UID_1]]) "
                      "und prüfe das Modul LoggerFactory.")
    out = run(real_engine, "s", "Treffer für L. Mayer unter 0043-664/9876543 (LoggerFactory.ts:42)", "vault")
    assert out == "Treffer für [[PERSON_1v2]] unter [[PHONE_NUMBER_1v2]] (LoggerFactory.ts:42)"


def test_phone_in_brackets_of_a_sentence(real_engine):
    # Handtest 06.12.2026: the model wrote "Petra Steiner ([[PHONE_NUMBER_1]])" into a file and
    # read back "[[PHONE_NUMBER_1v2]])" – the opening bracket had gone into the value.
    run(real_engine, "s", "Ansprechpartner: Petra Steiner · E-Mail oder Telefon: 0662 123456")
    for mode in ("vault", "fast", "full"):
        out = run(real_engine, "s", "Ansprechpartner ist Petra Steiner (0662 123456), Sachbearbeiter.", mode)
        assert "([[PHONE_NUMBER_1]])" in out, (mode, out)
    out = run(real_engine, "s", "Neu: (0664 1234567) und (0662)123456", "full")
    assert "664" not in out and "662" not in out and "([[PHONE_NUMBER_2]])" in out
    assert real_engine.tokens("s")["[[PHONE_NUMBER_2]]"] == "0664 1234567"


def test_large_text_is_chunked_and_cached(real_engine):
    line = "Zeile mit Text ohne Personenbezug, nur Zahlen 12345 und Wörter. "
    text = line * 800 + "Am Ende steht Sabine Gruber mit sabine.gruber@example.org."
    masked = run(real_engine, "s", text)
    assert masked.endswith("Am Ende steht [[PERSON_1]] mit [[EMAIL_ADDRESS_1]].")
    misses = real_engine.detections.misses
    assert run(real_engine, "s", text) == masked and real_engine.detections.misses == misses


def test_assigned_secrets_but_not_code_references(detector):
    found = lambda text: [f.text for f in detector.analyze(text, "fast") if f.entity_type == "API_KEY"]
    assert found('password = "SuperGeheimesPasswort"') == ["SuperGeheimesPasswort"]
    assert found("DB_PASSWORD=hunter2secret") == ["hunter2secret"]
    assert found("client = OpenAI(api_key=os.environ['OPENAI_API_KEY'])") == []
    assert found("token = settings.auth_token") == []
    assert found("password: ${DB_PASSWORD}") == []


def test_everyday_prompts_raise_no_findings(detector):
    for text in (
        "Bitte refaktoriere die Funktion createVaultClient in src/core.js und schreibe Tests dafür. Danach führe npm run check aus.",
        "Warum schlägt der Build auf dem M4 fehl? Schau dir die Logs von llm-router an und prüfe Python 3.12, FastAPI und SQLite.",
        "You are an AI agent running in OpenCode, a coding agent harness. Use Bash, Read and Grep. Working directory: /Users/dev/project",
    ):
        assert detector.analyze(text, "full") == [], text


def test_a_command_at_the_start_of_a_sentence_is_no_name_a_surname_is(detector):
    people = lambda text: [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"]
    for word in ("Schreib", "Mach", "Zeig", "Such", "Lies", "Prüf", "Lösch", "Kürz", "Füg", "Verfass"):
        for rest in ("direkt in die Antwort, in dieser Reihenfolge: eine Überschrift, eine Liste.", "mir eine kurze Mail an die Kollegen.",
                     "den Bericht als Word-Datei.", "das bitte kürzer."):
            assert people(word + " " + rest) == [], (word, rest)
            assert people("Danke. " + word + " " + rest) == [], (word, rest)
    assert people("Such in den Unterlagen nach dem Betrag.") == []
    for text, name in (("Kontakt: Lösch, das Team Wien", "Lösch"), ("Zuständig ist Lösch. Mach das bitte.", "Lösch"), ("Lösch hat heute angerufen.", "Lösch"), ("Herr Lösch das ist wichtig.", "Lösch"), ("Schreib Anna Huber eine Mail.", "Huber"),
                       ("Lies den Brief von Lukas Maier.", "Maier")):
        assert any(name in p for p in people(text)), text


def test_a_short_german_question_is_read_as_german(detector):
    people = lambda text: [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"]
    # »was« and »in« are words of both languages; read by the English model these nouns were names
    for word in ("Wissenssammlung", "Dokumentensammlung", "Aufgabenverwaltung", "Grundschuldbestellung", "Risikovorsorge",
                 "Kartentauschliste", "Vertretungsregelung", "Mitschrift", "Kundenmappe"):
        for text in ("Um was geht es in der %s?", "Was steht in der %s?", "Such in meiner %s nach dem Kartentausch."):
            assert people(text % word) == [], text % word
    for text in ("Was steht in der Akte von Wegscheider?", "Was will Anna Wegscheider in der Filiale?", "Was steht in der Mail von Anna Wegscheider?"):
        assert any("Wegscheider" in p for p in people(text)), text
    # English stays English
    for text in ("What was in the letter from John Whitfield?", "John Whitfield was in the office with his team.", "Will Sarah Whitfield come to the meeting?"):
        assert any("Whitfield" in p for p in people(text)), text


def test_german_inside_english_boilerplate_and_greetings(detector):
    title = ("Here is the first message of the conversation:\n\n<message>\nAntworte mit genau einem Satz: Guten Tag, gefolgt "
             "vom vollen Namen der Person. Die Person ist Herr Mag. Lukas Maier.\n</message>\n\nReply with only the title.")
    assert [(f.entity_type, f.text) for f in detector.analyze(title, "full")] == [("PERSON", "Herr Mag. Lukas Maier")]
    assert detector.analyze("Guten Morgen, vielen Dank für die Hilfe. Mit freundlichen Grüßen", "full") == []


# ---- tables -----------------------------------------------------------------------

CUSTOMERS = ("Kundennr;Nachname;Vorname;Kontakt 1;Kontakt 2;Geburtsdatum;IBAN;Ort;Produkt;Notiz\n"
             "1001;Huber;Anna;anna.huber@example.at;+43 664 1234567;14.05.1985;AT61 1904 3002 3457 3201;Gleisdorf;Kaffeemaschine;-\n"
             "1002;Koch;Max;max.koch@example.at;0664 7654321;01.02.1990;AT48 3200 0000 1234 5864;Wien;Toaster;Rückruf an Sabine Gruber vereinbart\n"
             "1003;Schwarzenegger;Eva;eva@example.org;01 5871234;31.12.1979;DE89 3704 0044 0532 0130 00;St. Pölten;Mixer;-\n")


def test_table_columns_are_typed_by_header_and_by_values(real_engine):
    """Bare surnames have no sentence around them: the header says what they are. "Kontakt 1" says
    nothing: the values do. The fast check (a shell command) is enough for both."""
    masked = run(real_engine, "s", CUSTOMERS, "fast")
    lines = masked.split("\n")
    assert lines[0] == CUSTOMERS.split("\n")[0]
    assert lines[1] == ("1001;[[PERSON_1v3]];[[PERSON_1v2]];[[EMAIL_ADDRESS_1]];[[PHONE_NUMBER_1]];[[DATE_OF_BIRTH_1]];"
                        "[[IBAN_CODE_1]];[[LOCATION_1]];Kaffeemaschine;-")
    assert lines[3].startswith("1003;[[PERSON_3v3]];[[PERSON_3v2]];") and lines[3].endswith(";[[LOCATION_3]];Mixer;-")
    assert real_engine.deanonymize("s", [masked]) == [CUSTOMERS]
    typed = real_engine.store.events(kind="anonymize", limit=1)[0]["data"]["tables"][0]["typed"]
    assert [(column["type"], column["by"]) for column in typed] == [
        ("PERSON", "header"), ("EMAIL_ADDRESS", "values"), ("PHONE_NUMBER", "values"), ("DATE_OF_BIRTH", "values"),
        ("IBAN_CODE", "values"), ("LOCATION", "header")]
    # Other spellings of a row's person and number are the same value afterwards.
    later = run(real_engine, "s", "Bitte Anna Huber unter 0043 664 123 45 67 anrufen, danach Frau Schwarzenegger.", "vault")
    assert later == "Bitte [[PERSON_1]] unter [[PHONE_NUMBER_1v2]] anrufen, danach Frau [[PERSON_3v3]]."


def test_a_note_in_a_table_is_read_like_text_when_names_are_looked_for(real_engine):
    # since 1.10.2 the first name tells it in fast mode too
    assert "Sabine Gruber" not in run(real_engine, "fast", CUSTOMERS, "fast")
    masked = run(real_engine, "full", CUSTOMERS, "full")
    assert "Sabine" not in masked and ";Toaster;Rückruf an [[PERSON_" in masked


def test_tables_without_personal_columns_and_headers_that_do_not_fit(real_engine):
    products = "Name;Preis;Lager\nKaffeemaschine Deluxe;10;A\nToaster Classic;20;B\nMixer Pro;5;A\nWasserkocher Mini;7;C\nStabmixer Plus;9;B\n"
    assert run(real_engine, "s", products) == products
    packages = json.dumps([{"name": "eslint", "version": "9.1.0", "author": "openjs"}, {"name": "vite", "version": "5.0.2", "author": "vitejs"}])
    assert run(real_engine, "s", packages, "fast") == packages
    numbers = "Telefon;Kunde;Datum\n12;K-1001;01.02.2026\n17;K-1002;02.02.2026\n23;K-1003;03.02.2026\n"
    assert run(real_engine, "s", numbers) == numbers


def test_names_without_a_telling_header_are_found_by_their_values(real_engine):
    text = "Betreff;Stunden;Team\nSabine Gruber;10;A\nLukas Maier;20;B\nPetra Novak;5;A\nGeorg Steiner;7;C\nAnna Berger;9;B\nThomas Wagner;3;A\n"
    assert run(real_engine, "s", text).count("[[PERSON_") == 6
    # no language model, no header: since 1.10.2 the known first names say these are people
    assert run(real_engine, "t", text, "fast").count("[[PERSON_") == 6


def test_markdown_table_with_titles_companies_and_numbers(real_engine):
    text = ("| Kunde | UID | Steuernummer | SVNR | Firma |\n|---|---|---|---|---|\n"
            "| Herr Mag. Lukas Maier | ATU12345678 | 12 345/6789 | 1237 010180 | AlpenTech Ges.m.b.H. |\n"
            "| Frau Dr. Anna Berger | ATU87654321 | 98 765/4321 | 1238 010180 | Huber & Söhne KG |\n")
    masked = run(real_engine, "s", text)
    assert masked.split("\n")[2] == "| Herr Mag. [[PERSON_1]] | [[AT_DE_UID_1]] | [[AT_DE_TAX_ID_1]] | [[AT_SVNR_1]] | [[ORGANIZATION_1]] |"
    assert real_engine.deanonymize("s", [masked]) == [text]
    assert run(real_engine, "s", "L. Maier von Alpentech GmbH", "vault") == "[[PERSON_1v2]] von [[ORGANIZATION_1v2]] GmbH"


def test_json_rows_are_columns_and_the_document_keeps_its_shape(real_engine):
    rows = [{"id": 1, "name": "Anna Huber", "geburtsdatum": "1985-05-14", "telefon": "+43 664 1234567", "aktiv": True,
             "notiz": "zahlt von IBAN AT61 1904 3002 3457 3201"},
            {"id": 2, "name": "Peter Maier", "geburtsdatum": "1990-02-01", "telefon": "0664 7654321", "aktiv": False, "notiz": ""}]
    whole = real_engine.anonymize("s", [{"text": json.dumps(rows, ensure_ascii=False), "mode": "fast", "format": "json"}], False)["texts"][0]
    assert json.loads(whole) == [
        {"id": 1, "name": "[[PERSON_1]]", "geburtsdatum": "[[DATE_OF_BIRTH_1]]", "telefon": "[[PHONE_NUMBER_1]]", "aktiv": True,
         "notiz": "zahlt von IBAN [[IBAN_CODE_1]]"},
        {"id": 2, "name": "[[PERSON_2]]", "geburtsdatum": "[[DATE_OF_BIRTH_2]]", "telefon": "[[PHONE_NUMBER_2]]", "aktiv": False, "notiz": ""}]
    pretty = json.dumps(rows, ensure_ascii=False, indent=2)
    masked = run(real_engine, "s", pretty, "fast")                     # the same data as the text of a file
    assert json.loads(masked) == json.loads(whole) and real_engine.deanonymize("s", [masked]) == [pretty]


def test_a_column_is_reviewed_as_one_item_with_real_detection(real_engine):
    first = real_engine.anonymize("s", [{"text": "Wer von der Liste wohnt in Gleisdorf? Frag Herrn Mag. Lukas Maier.", "mode": "full", "source": "Eingabe"},
                                        {"text": CUSTOMERS, "mode": "full", "source": "Werkzeug read · kunden.csv"}], True)
    items = real_engine.pending_reviews("s")[0]["items"]
    columns = {item["text"]: item for item in items if "column" in item}
    assert set(columns) == {"Vorname + Nachname", "Kontakt 1", "Kontakt 2", "Geburtsdatum", "IBAN", "Ort"}
    assert columns["Vorname + Nachname"]["column"] == {"headers": ["Vorname", "Nachname"], "format": "csv", "rows": 3, "count": 3,
                                                        "samples": ["Anna Huber", "Max Koch", "Eva Schwarzenegger"]}
    assert "Lukas Maier" in {item["text"] for item in items if "column" not in item}
    decisions = {columns["Ort"]["index"]: "false_positive", columns["Geburtsdatum"]["index"]: "once"}
    real_engine.resolve_review(first["review"]["id"], decisions, "confirmed")
    masked = run(real_engine, "s", CUSTOMERS)
    assert ";[[DATE_OF_BIRTH_2]];[[IBAN_CODE_2]];Wien;Toaster;" in masked.split("\n")[2]
    towns = {d["text"]: (d["scope_id"], d["decision"]) for d in real_engine.decisions() if d["entity_type"] == "LOCATION"}
    # The column is a false positive for this chat; "Gleisdorf" was also asked about on its own (the prompt
    # names it) and stayed on "mask and remember": the single value has the last word. (Graz, a large city,
    # is no finding since 1.7.6.)
    assert towns == {"Gleisdorf": ("GLOBAL", "confirmed")}
    assert [(r["scope_id"], r["decision"]) for r in real_engine.column_rules() if r["label"] == "Ort"] == [("s", "false_positive")]
    assert masked.split("\n")[1].endswith(";[[DATE_OF_BIRTH_1]];[[IBAN_CODE_1]];[[LOCATION_1]];Kaffeemaschine;-")


# ---- pieces: a text searched once is not searched again, whole or in part -----------------

def numbered(lines, first=1):
    return f"Read file /p/akte.txt, lines {first}-{first + len(lines) - 1}\n" + "".join(f"{first + n}: {line}\n" for n, line in enumerate(lines))


def test_a_text_is_cut_into_the_same_pieces_wherever_it_begins():
    from pii_vault.detect import PIECE_LIMIT, pieces, read_pieces, unnumbered
    import random
    rnd = random.Random(3)
    lines = [" ".join(rnd.choice(["der", "Bericht", "über", "die", "Planung", "und", "Termine", "im", "Projekt"]) for _ in range(rnd.randint(3, 40))) + f" {n}"
             for n in range(900)]
    whole = pieces("\n".join(lines))
    assert len(whole) > 10 and max(map(len, whole)) <= PIECE_LIMIT + 300
    assert "".join(piece.split("\n")[0] for piece in whole[:1]) == lines[0]
    for first in (1, 137, 400):
        part = pieces(unnumbered(numbered(lines[first - 1:first + 299], first)))
        same = sum(1 for piece in part if piece in set(whole))
        assert same >= len(part) - 3, (first, same, len(part))
    # A changed line costs the pieces around it, not the rest.
    changed = list(lines)
    changed[450] = "eine ganz andere Zeile"
    after = pieces("\n".join(changed))
    assert sum(1 for piece in after if piece not in set(whole)) <= 2
    # A whole file as `read` gives it: what the tool writes in front is a piece of its own, and
    # a line break more or less at the end changes nothing. Every piece of the file is the same.
    assert read_pieces(numbered(lines)) == ["Read file /p/akte.txt, lines 1-900"] + whole
    assert read_pieces("\n".join(lines) + "\n\n") == whole
    assert read_pieces("Read file /p/notiz.txt, lines 1-2\n1: Anna Huber kommt.\n2: ") == \
        ["Read file /p/notiz.txt, lines 1-2"] + read_pieces("Anna Huber kommt.\n")
    assert read_pieces("Die Liste:\n\n\n\n1: Anna\n2: Peter") == pieces("Die Liste:\n\n\n\nAnna\nPeter"), "no header that far up"
    assert unnumbered("1: Anna\n2: Peter\n7: Eva\nPLZ 1070\n12 Stück") == "Anna\nPeter\n7: Eva\nPLZ 1070\n12 Stück"
    assert unnumbered("   1\tAnna\n   2\tPeter\n00003| Eva\n00004| Otto") == "Anna\nPeter\nEva\nOtto"


def test_what_was_searched_once_is_not_searched_again(detector, tmp_path):
    from pii_vault.vault import Detections
    known = Detections(str(tmp_path / "vault.db"))
    first_names = ["Sabine", "Lukas", "Petra", "Georg", "Maria", "Stefan", "Julia", "Thomas", "Anna", "Markus"]
    surnames = ["Gruber", "Steiner", "Pichler", "Wagner", "Moser", "Novak"]
    lines = [f"Absatz {n}: Der Termin mit Frau Dr. {first_names[n % 10]} {surnames[n // 10]} von der Alpen Bau GmbH ist am Montag, Tel. +43 664 55501{n:02d}. " +
             "Dazu kommt gewöhnlicher Text über die Planung und die nächsten Schritte im Projekt. " * 3 for n in range(60)]
    text = "\n".join(lines)
    stats = {}
    first = detector.analyze(text, "full", known=known, stats=stats)
    assert stats["pieces"] > 5 and stats["pieces_known"] == 0
    assert len({f.text for f in first if f.entity_type == "PERSON"}) >= 55 and len([f for f in first if f.entity_type == "PHONE_NUMBER"]) == 60

    class Never:
        def __enter__(self):
            raise AssertionError("a known piece was searched again")

        def __exit__(self, *_):
            pass

    key = lambda found: sorted((f.entity_type, f.text) for f in found)
    assert key(detector.analyze(text, "full", Never(), known=known)) == key(first)
    # After a restart, and as a part of the file the way `read` gives it: only its ends are new …
    known = Detections(str(tmp_path / "vault.db"))
    stats = {}
    part = detector.analyze(numbered(lines[10:50], 11), "full", known=known, stats=stats)
    # … and the line the tool writes in front, which is a piece of its own.
    assert stats["pieces_known"] >= stats["pieces"] - 3 and stats["pieces"] > 4, stats
    assert key(part) == key(detector.analyze("\n".join(lines[10:50]), "full")), "the same findings as a search of its own"
    # Too long to search for names at once: by the patterns only, except for what is known.
    stats = {}
    fresh = "\n".join(line.replace("Termin", "Abschluss") for line in lines)
    reduced = detector.analyze(fresh, "full", known=known, full_limit=1000, stats=stats)
    assert stats["reduced"] and "+43 664 5550107" in {f.text for f in reduced}
    stats = {}
    assert key(detector.analyze(text, "full", known=known, full_limit=1000, stats=stats)) == key(first) and not stats["reduced"]
    assert known.purge(30) == 0 and known.count() > 5
    known.db.execute("UPDATE detections SET used_day = used_day - 40")
    assert known.purge(30) > 5 and known.count() == 0


def test_worker_processes_find_what_one_process_finds(detector, monkeypatch):
    from pii_vault.detect import Detector
    from pii_vault.workers import Workers
    # the worker processes read the switched-off types from the environment, like the service
    monkeypatch.setenv("PII_VAULT_OFF_ENTITIES", "")
    monkeypatch.setenv("PII_VAULT_COLUMN_ONLY_ENTITIES", "")
    workers = Workers(2, 2)
    try:
        remote = Detector(workers=workers)
        assert workers.slots == 4 and remote.nlp_engine is None, "the main process loads no model"
        text = "\n".join(f"Absatz {n}: Zuständig ist Frau Dr. Sabine Gruber von der Alpen Bau GmbH in Wien, Tel. +43 664 55501{n:02d}. "
                         "Dazu kommt gewöhnlicher Text über die Planung. " * 4 for n in range(40))
        key = lambda found: sorted((f.entity_type, f.text, round(f.score, 2)) for f in found)
        assert key(remote.analyze(text, "full")) == key(detector.analyze(text, "full"))
        assert key(remote.analyze(text, "fast")) == key(detector.analyze(text, "fast"))
        # The tables of a text are analysed there too, with the same result as here: the columns,
        # every value with its key and its other spellings, and where the cells stand.
        from pii_vault import structured
        table = "Kundennr;Nachname;Vorname;E-Mail;Telefon\n" + "".join(
            f"{n};Brandstetter{n};Elfriede;e{n}@example.at;+43 664 55502{n:02d}\n" for n in range(60))
        here = structured.analyze(table, detector, "fast", False)
        there = workers.structure(table, "fast", False)
        assert there == here and len(here.groups) == 3
        assert all(record.aliases is not None for group in here.groups for record in group.records if record.searchable and not record.bound)
        assert workers.structure("Nur ein Satz ohne Tabelle.", "fast", False) is None
        # Several texts at once, and a worker that died is started again.
        import threading
        out = {}
        threads = [threading.Thread(target=lambda n=n: out.__setitem__(n, key(remote.analyze(text + f"\nNachtrag {n}", "full")))) for n in range(6)]
        [t.start() for t in threads]; [t.join() for t in threads]
        assert len(out) == 6 and all(any("Sabine Gruber" in f[1] for f in found) and len(found) > 40 for found in out.values())
        # A worker dies in the middle of work: what it had is handed to another, and it is replaced.
        late = {}
        threads = [threading.Thread(target=lambda n=n: late.__setitem__(n, key(remote.analyze(text + f"\nSpäter {n}", "full")))) for n in range(4)]
        [t.start() for t in threads]
        workers.processes[0].terminate()
        [t.join() for t in threads]
        assert len(late) == 4 and all(len(found) > 40 for found in late.values())
        assert key(remote.analyze("Brief an Herrn Mag. Lukas Maier in Graz.", "full")) == key(detector.analyze("Brief an Herrn Mag. Lukas Maier in Graz.", "full"))
        import time
        for _ in range(100):
            if all(process.is_alive() for process in workers.processes):
                break
            time.sleep(0.1)
        assert all(process.is_alive() for process in workers.processes)
    finally:
        workers.close()


def test_a_name_is_found_however_it_is_spelled():
    """Somebody who types everything in lower case, or carelessly, still names people."""
    from pii_vault.detect import Detector

    detector = Detector()

    def people(text):
        return [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"]

    for name in ("alexander klinsky", "aleXander kLINsky", "ALEXANDER KLINSKY", "ALexander KLinsky",
                 "Alexander klinsky", "Alexander Klinsky"):
        text = f"suche in web nach {name}, it leiter aus wien und gib mir eine zusammenfassung seines lebenslaufes"
        assert people(text) == [name], name
    assert people("termin mit herrn klinsky am montag verschieben") == ["klinsky"]
    assert people("bitte frau HUBER anrufen") == ["HUBER"]


def test_lower_case_words_and_code_are_no_people():
    from pii_vault.detect import Detector

    detector = Detector()
    for text in ("fasse die datei zusammen und liste alle fehler auf",
                 "bitte den dienst neu starten und danach das protokoll prüfen",
                 "erkläre mir den unterschied zwischen python und javascript",
                 "const getUserName = loadConfig(HTTP_PORT); // TODO README",
                 "elif isinstance(mask, tuple): return markitdown(detections)"):
        assert [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"] == [], text


def test_decimal_fractions_and_dates_with_an_hour_are_no_phone_numbers():
    """Seen in a chat: colour values of a PDF and the dates of a file listing were asked about as phone numbers."""
    from pii_vault.detect import Detector

    detector = Detector()

    def phones(text):
        return [f.text for f in detector.analyze(text, "fast") if f.entity_type == "PHONE_NUMBER"]

    assert phones("[('November', 237.4, 'Helvetica', (0.352941, 0.392157, 0.447059))]") == []
    assert phones("('x', 62.4, (0.117647, 0.152941, 0.207843)) und 3.1415926535") == []
    assert phones("d-r---        05/05/2025     11:48                Users\nd-----        05.05.2025     12:31    inetpub") == []
    assert phones("Tel: +43 681 10582877, 0664 1234567, +1.8777228662, 01/5550103, (01) 891 59-0") == [
        "+43 681 10582877", "0664 1234567", "+1.8777228662", "01/5550103", "(01) 891 59-0"]


def test_the_subject_of_a_degree_is_no_person():
    """Seen in a chat: "Mag. Handelswissenschaften, WU Wien" was asked about as a person."""
    from pii_vault.detect import Detector

    detector = Detector()

    def people(text):
        return [f.text for f in detector.analyze(text, "fast") if f.entity_type == "PERSON"]

    assert people("Mag. Handelswissenschaften, WU Wien (1999-2004).") == []
    assert people("Dr. Rechtswissenschaften, Mag. Betriebswirtschaft, Dipl.-Ing. Informatik, Dr. Philosophie") == []
    assert people("Herr Mag. Lukas Maier und Frau Dr. Sophie Wirth, Prof. Albrecht") == ["Herr Mag. Lukas Maier", "Frau Dr. Sophie Wirth", "Prof. Albrecht"]


def test_abbreviations_and_compounds_are_no_organisations_people_or_places():
    """Seen in a chat about an IT security policy: ISMS, DORA, CISO … were asked about one by one."""
    from pii_vault.detect import Detector, _plausible

    for word in ("ARL", "BMD", "ZAK", "ELBA", "SWIFT", "DSGVO", "DORA", "ISMS", "CISO", "ITRMP"):
        assert not _plausible("ORGANIZATION", word), word
        assert not _plausible("LOCATION", word), word
    assert not _plausible("PERSON", "IT-Security-Audits")
    assert not _plausible("LOCATION", "E-Mail-Verteiler")
    assert not _plausible("ORGANIZATION", "IT-Security-Audits")
    assert _plausible("ORGANIZATION", "Wiener Privatbank") and _plausible("ORGANIZATION", "OMV AG")
    assert _plausible("ORGANIZATION", "T-Mobile") and _plausible("ORGANIZATION", "Hypo-Alpe-Adria")
    assert _plausible("PERSON", "Hans-Peter Müller") and _plausible("PERSON", "HUBER")
    assert _plausible("LOCATION", "Baden-Württemberg") and _plausible("LOCATION", "Wien")
    detector = Detector()
    found = [(f.entity_type, f.text) for f in detector.analyze(
        "Das ISMS folgt DORA und der DSGVO; der CISO berichtet. Abschnitt 20.2.1.2 regelt IT-Security-Audits, "
        "und die OMV AG sowie Frau Dr. Sabine Gruber aus Wien sind informiert.", "full")]
    # Wien is a place everybody knows: readable since 1.7.6 (orte.py)
    assert ("ORGANIZATION", "OMV AG") in found and ("LOCATION", "Wien") not in found
    assert any(kind == "PERSON" and "Sabine Gruber" in text for kind, text in found)
    assert not [item for item in found if item[0] == "IP_ADDRESS" or item[1] in ("ISMS", "DORA", "DSGVO", "CISO", "IT-Security-Audits")], found


def test_a_lower_case_name_is_found_also_when_the_model_mislabels_its_words():
    """Seen in a chat: "mag. gernot purgstaller" went to the model unmasked and without a question.
    The model called it a person, but made of an adjective and a noun."""
    from pii_vault.detect import Detector

    detector = Detector()

    def people(text):
        return [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"]

    assert people("suche im web nach mag. gernot purgstaller, bankmanager aus wien und erstelle eine zusammenfassung seines lebenslaufes") == ["gernot purgstaller"]
    assert people("suche im web nach gernot purgstaller, bankmanager aus wien") == ["gernot purgstaller"]
    assert people("anruf von sabine oberhuber wegen rechnung") == ["sabine oberhuber"]
    assert people("frag bitte hermine zauner") == ["hermine zauner"]
    assert people("suche nach GERNOT PURGSTALLER bitte") == ["GERNOT PURGSTALLER"]
    for text in ("wir müssen glaube ich schreiben von dateien auf gewisse verzeichnisse einschränken",
                 "mach bitte ein pdf", "erstelle eine tabelle mit umsatz je kunde und monat",
                 "Das bleibt dort und gilt weiter. Danach geschah nichts."):
        assert people(text) == [], text


def test_bank_letter_customer_number_adviser_and_greeting(real_engine):
    # made up: the letter of the translations' acceptance (abnahme/uebersetzungen)
    text = ("zu Ihrem Kontokorrentkredit (Kundennummer KD-4711-0815) bestätigen wir den neuen Sollzins. "
            "Rückfragen bitte an Ihren Berater Max Beispiel oder an die Ansprechpartnerin: Eva Huber.\n\n"
            "Mit freundlichen Grüßen\nIhre Musterbank Nord AG")
    masked = run(real_engine, "s", text)
    assert "KD-4711-0815" not in masked and "[[CUSTOMER_ID_1]]" in masked
    assert "Max Beispiel" not in masked and "Eva Huber" not in masked
    assert "Ihren Berater [[PERSON_" in masked                      # the role stays readable
    assert "Mit freundlichen Grüßen" in masked                      # a greeting is no organisation
    assert real_engine.deanonymize("s", [masked]) == [text]
    # the shape alone is no customer number: a product code without such a word stays
    assert run(real_engine, "t", "Bitte Modell AB-1234-56 bestellen.") == "Bitte Modell AB-1234-56 bestellen."


# made up: the standing-order letter of the translations' acceptance (abnahme/uebersetzungen,
# Dauerauftrag.pdf); a PDF gives its text line by line
STANDING_ORDER = ("Musterbank Nord AG\nBeispielallee 1 · 20095 Hamburg · BIC MUSTDEHHXXX\n"
                  "Frau Erika Musterfrau\nBeispielweg 12\n20095 Hamburg\nHamburg, 15.02.2027\n"
                  "Bestätigung Ihres Dauerauftrags\nSehr geehrte Frau Musterfrau,\n"
                  "wir bestätigen Ihnen die Einrichtung eines Dauerauftrags über EUR 450,00 monatlich\n"
                  "zugunsten der IBAN DE02 1203 0000 0000 2020 51, erstmals am 01.03.2027.\n"
                  "Mit freundlichen Grüßen\nIhre Musterbank Nord AG\n")


def test_a_finding_never_reaches_over_a_line_break(detector):
    def found(text, mode="full"):
        return sorted((f.entity_type, f.text) for f in detector.analyze(text, mode))
    for mode in ("full", "fast"):
        # the closing formula and the line after it: the company alone, without "Grüßen" and "Ihre"
        assert found("Mit freundlichen Grüßen\nIhre Musterbank Nord AG", mode) == [("ORGANIZATION", "Musterbank Nord AG")]
        assert found("Grüßen\nIhre Musterbank Nord AG", mode) == [("ORGANIZATION", "Musterbank Nord AG")]
        # the same lines run together (a translation piece, a text box)
        assert found("Mit freundlichen Grüßen Ihre Musterbank Nord AG", mode) == [("ORGANIZATION", "Musterbank Nord AG")]
        # the name line and the street line of an address block are two findings
        block = found("Frau Erika Musterfrau\nBeispielweg 12\n20095 Hamburg", mode)
        assert ("STREET_ADDRESS", "Beispielweg 12") in block and ("STREET_ADDRESS", "20095 Hamburg") in block
        assert [t for e, t in block if e == "PERSON"] == ["Frau Erika Musterfrau"]
        flat = found("Frau Erika Musterfrau Beispielweg 12 20095 Hamburg", mode)
        assert [t for e, t in flat if e == "PERSON"] == ["Frau Erika Musterfrau"] and ("STREET_ADDRESS", "Beispielweg 12") in flat
        assert ("STREET_ADDRESS", "Beispielweg 12") in found("Erika Musterfrau\nBeispielweg 12\n20095 Hamburg", mode)
        # the title alone on a line of an address block, the name on the next one
        assert ("PERSON", "Max Mustermann") in found("Herrn\nMax Mustermann\nHauptstraße 5\n1010 Wien", mode)
        # a company with its legal form in a sentence or alone
        assert found("Der Vertrag mit der Musterbank Nord AG läuft.", mode) == [("ORGANIZATION", "Musterbank Nord AG")]
        assert found("Musterbank Nord AG", mode) == [("ORGANIZATION", "Musterbank Nord AG")]
    for f in detector.analyze(STANDING_ORDER, "full"):
        assert "\n" not in f.text, f
        if f.entity_type in ("PERSON", "ORGANIZATION", "LOCATION"):
            assert not any(w in f.text.split() for w in ("Grüßen", "Ihre", "Ihr", "Mit", "Sehr", "geehrte", "Beispielweg")), f


def test_the_lines_of_a_letter_stay_where_they_are(real_engine):
    masked = run(real_engine, "s", STANDING_ORDER)
    lines = masked.split("\n")
    assert len(lines) == len(STANDING_ORDER.split("\n"))
    assert "Mit freundlichen Grüßen" in lines and "Ihre [[ORGANIZATION_1]]" in lines
    assert "Bestätigung Ihres Dauerauftrags" in lines
    assert lines[2].startswith("Frau [[PERSON_") and lines[3].startswith("[[STREET_ADDRESS_") and lines[4].startswith("[[STREET_ADDRESS_")
    for value in ("Musterfrau", "Beispielweg 12", "20095 Hamburg", "Musterbank Nord AG", "DE02 1203", "MUSTDEHHXXX"):
        assert value not in masked, value
    assert real_engine.deanonymize("s", [masked]) == [STANDING_ORDER]


def test_a_name_wrapped_inside_a_sentence_stays_one_finding(detector, real_engine):
    def people(text):
        return [f.text for f in detector.analyze(text, "full") if f.entity_type == "PERSON"]
    assert people("Gestern habe ich mit Markus\nWeber über das Angebot gesprochen.") == ["Markus Weber"]
    assert people("Mehrwortige Werte passen auch über Zeilenumbrüche hinweg (`Markus\\n  Weber` in einem "
                  "XML-Dokument).") == ["Markus Weber"]
    assert people("Der Vertrag liegt bei Frau Anna\nHuber in der Ablage.") == ["Frau Anna Huber"]
    assert people("Sehr geehrter Herr Univ.-Prof.\nDr. med. Lukas Maier, wir danken Ihnen.") == [
        "Herr Univ.-Prof. Dr. med. Lukas Maier"]
    assert people("Die Unterlagen hat Stadl-\nbauer geschickt.") == ["Stadlbauer"]
    # a title wrapped in front of a placeholder is no name ("Herr Univ")
    assert people("`Sehr geehrter Herr Univ.-Prof. Dr. med. Lukas Maier` → `Sehr geehrter Herr Univ.-Prof.\n"
                  "  Dr. med. [[PERSON_1]]`. Das Modell behält Anrede und Grammatik.") == [
        "Herr Univ.-Prof. Dr. med. Lukas Maier"]
    # masked whole across the break; the wrapped name comes back in its usual spelling (engine)
    for text in ("Gestern habe ich mit Markus\nWeber über das Angebot gesprochen.",
                 "Sehr geehrter Herr Univ.-Prof.\nDr. med. Lukas Maier, wir danken Ihnen."):
        masked = run(real_engine, "w", text)
        assert "Markus" not in masked and "Weber" not in masked and "Lukas" not in masked and "Maier" not in masked
        assert real_engine.deanonymize("w", [masked])[0].split() == text.split()


def test_lines_of_documentation_raise_no_new_findings(detector):
    # from docs/ and README.md: a heading, a button, a word in quotes
    texts = ["## Schritte in dieser Reihenfolge\n\nNach jedem Schritt: in `wiki/` `npm run test` laufen lassen.",
             "- **Vorlage „Wissen je Chat“:** Knopf in `drawChatBar` (`setup/ui/app.js:954`), Fenster in\n"
             "  `setup/ui/wissen.js:796–916`, Route `POST /api/wissen/chat`.",
             "the window says it was decided elsewhere, and speaks of „Auftrag“; the PII service masks customer numbers",
             "| `Mariahilfer Straße 42 / 3`, `Mariahilfer\nStraße 42/3` | ja | Zeilenumbrüche zählen nicht. |"]
    found = {(f.entity_type, f.text) for text in texts for f in detector.analyze(text, "full")}
    for wrong in [("ORGANIZATION", "dieser Reihenfolge"), ("ORGANIZATION", "Knopf"), ("PERSON", "Auftrag"),
                  ("ORGANIZATION", "Nach"), ("STREET_ADDRESS", "Straße 42/3")]:
        assert wrong not in found, wrong
    assert ("STREET_ADDRESS", "Mariahilfer\nStraße 42/3") in found or ("STREET_ADDRESS", "Mariahilfer Straße 42 / 3") in found


def test_dates_decimals_and_reference_numbers_are_no_phone_numbers(detector):
    # The false alarms of the M4 (10.12.2026, 67 rated »Fehlalarm«): ISO date with an hour, decimal
    # numbers, a bare run of digits without a word for a phone in front.
    phones = lambda text: [f.text for f in detector.analyze(text, "full") if f.entity_type == "PHONE_NUMBER"]
    for text in ("Zuletzt 2026-12-10 16 Uhr geändert", "Koordinaten 48.2081743, 16.3738189", "Wert 12.345678901 im Feld",
                 "Faktor (0.117647 und 123.456789012", "Belegnummer 012345678 vom Konto", "ID 066412345 im System"):
        assert phones(text) == [], text
    # a shell command's table (10.12.2026): decimal tail and next number, two numbers side by side
    for text in ("| 0035429 | DB | 1237525.35 | 1237525.35 9535429 | 0 | 343105 | 8589 |",
                 "| 739608.36 | 739608.36 9535429 | 0 |", "Summe 35 9535429 im Bericht", "Stand 12 3456789,50 EUR"):
        assert phones(text) == [], text
    # what people write as a phone number stays one
    for text, number in (("Rufen Sie an: 0664 1234567", "0664 1234567"), ("Tel. 06641234567", "06641234567"),
                         ("Telefon +43 664 1234567", "+43 664 1234567"), ("Fax: 01 5550103", "01 5550103"),
                         ("Mobil 0676-555-0102", "0676-555-0102"), ("Hotline 0800.123456", "0800.123456"),
                         ("Bitte unter 0664 1234567 melden", "0664 1234567"),
                         ("Sie erreichen mich unter +49 30 1234567.", "+49 30 1234567")):
        assert phones(text) == [number], text


def test_isin_is_found_with_its_check_digit_and_its_label_is_no_company(detector):
    found = lambda text: [(f.entity_type, f.text) for f in detector.analyze(text, "full")]
    assert found("Fonds ISIN AT0000A0E9W5 kaufen") == [("ISIN", "AT0000A0E9W5")]
    assert found("ISIN DE0005140008 im Depot") == [("ISIN", "DE0005140008")]
    assert found("WKN 514000, ISIN IE00B4L5Y983") == [("ISIN", "IE00B4L5Y983")]
    assert ("ISIN", "US0378331005") in found("Aktie US0378331005")
    # wrong check digit, or a word in capitals: no ISIN
    assert found("Fonds ISIN AT0000A0E9W4 kaufen") == []
    assert [f for f in detector.analyze("Projekt ABCDEFGHIJK5 läuft", "full") if f.entity_type == "ISIN"] == []


def test_times_and_dates_of_a_calendar_are_no_places_people_or_companies(detector, real_engine):
    # Beta 122 on both test machines: in a calendar answer of brain-mail the start of »Workshop
    # Kofler« became [[LOCATION_2]] – spaCy reads »22T10:30:00+01:00«, the rest of an ISO time cut
    # at the hyphens, as a place. Times, dates and spans stay readable; the names next to them do not.
    events = [{"beginn": "2026-06-22T10:30:00+01:00", "ende": "2026-06-22T11:30:00+01:00",
               "betreff": "Workshop Kofler [ABN-MK]", "ort": "Raum Kranich"},
              {"beginn": "2026-11-23T16:30:00+01:00", "ende": "2026-11-23T17:30:00+01:00",
               "betreff": "Teamrunde Aigner [ABN-MK]", "ort": "Filiale Seebrück"},
              {"beginn": "2027-02-24T13:30:00+01:00", "ende": "2027-02-24T14:30:00+01:00",
               "betreff": "Workshop Innerhofer [ABN-MK]", "ort": "Online"},
              {"beginn": "2026-09-29T14:00:00+01:00", "ende": "2026-09-29T15:00:00+01:00",
               "betreff": "Kundentermin Pichler", "ort": "Linz"}]
    text = json.dumps(events, ensure_ascii=False, indent=1)
    lines = [text, "\n".join(f"{n}: {line}" for n, line in enumerate(text.split("\n"), 1)),
             "- 14:00–15:30 Workshop Kofler (Raum Kranich)\n- 16:00 – 16:30 Rahmenvertrag Kranich Leasing",
             "Workshop Kofler, Dienstag 15.12., 14:00–15:30, Besprechungsraum Seebrück",
             "Am Dienstag um 14 Uhr Workshop Kofler in Salzburg, danach 15.30 Uhr Kundengespräch Pichler in Linz.",
             "| Beginn | Ende | Betreff | Ort |\n|---|---|---|---|\n| 14:00 | 15:30 | Workshop Kofler | Graz |",
             "Meeting with Anna Smith 14:00-15:30 in Vienna, then a 4 pm call with the Berlin office (T16:00Z).",
             "Termin am 2026-12-15 von 09:00 bis 10:30 Uhr, Dauer 1:30 h, ganztags am 16.12.2026."]
    for text in lines:
        for f in detector.analyze(text, "full"):
            assert not re.search(r"\d[:.]\d{2}|\d{4}-\d|\d{1,2}\.\d{1,2}\.", f.text), (f, text)
            assert re.search(r"[^\W\d_]{2,}", f.text), (f, text)
    found = {(f.entity_type, f.text) for text in lines for f in detector.analyze(text, "full")}
    # Linz, Salzburg, Vienna: large cities everybody knows stay readable since 1.7.6 (orte.py)
    for place in ("Linz", "Salzburg", "Vienna"):
        assert ("LOCATION", place) not in found, place
    # masked end to end: every time of the JSON stays as it was, and so does the city
    masked = run(real_engine, "kalender", json.dumps(events, ensure_ascii=False, indent=1))
    for event in events:
        assert event["beginn"] in masked and event["ende"] in masked
    assert "Linz" in masked


def test_without_times_keeps_the_name_and_drops_the_time():
    from pii_vault.detect import without_times
    for text, rest in (("22T10:30:00+01:00", ""), ("T14:00Z", ""), ("2026-12-15T14:00", ""), ("Kofler 14:00", "Kofler"),
                       ("14:00–15:30 Kofler", "Kofler"), ("14:00 – 15:30 Linz", "Linz"), ("Linz 15.12.2026", "Linz"),
                       ("um 14 Uhr Salzburg", "Salzburg"), ("Wien (14:00)", "Wien"), ("Vienna 4 pm", "Vienna"),
                       ("14.30 Uhr Graz", "Graz"), ("Raum 2", "Raum 2"), ("Kofler", "Kofler")):
        assert without_times(text) == rest, text


def test_a_surname_behind_a_meeting_word_or_a_subject_is_a_person_alone(detector):
    # 1.7.5: in invented subjects of the load data (»Kundentermin Bergmayr [ABN-MK]«) the model missed
    # about half of the surnames and took others for a company or a place, the subject included
    # (»Kundentermin Kranawetter« as one company). The surname alone is the person now.
    found = lambda text: [(f.entity_type, f.text) for f in detector.analyze(text, "full")]
    for text, name in (("Kundentermin Bergmayr [ABN-MK]", "Bergmayr"), ("Workshop Kofler", "Kofler"),
                       ("Teamrunde Wimmer [ABN-MK]", "Wimmer"), ("Kreditantrag Tschernutter", "Tschernutter"),
                       ("| 14:00 | Beratung Baufinanzierung Pichler | Raum Kranich |", "Pichler"),
                       ('"betreff": "Mittagspause Gruber [ABN-MK]",', "Gruber")):
        assert found(text) == [("PERSON", name)], text
    # rooms, places, products, test teams and English terms stay what they are
    for text in ("Raum Kranich", "Filiale Seebrück", "SQL Server", "Code Mode", "Abnahme Kreditbuch",
                 "„Kontoführung Girokonto“", "Abweichungen Wiki-Plugin", "Termin Freitag", "Telefonat Vorstand"):
        assert [f for f in found(text) if f[0] == "PERSON"] == [], text
    assert ("PERSON", "Kranich") not in found("Kundentermin Kranich Leasing")



def test_places_everybody_knows_stay_readable_small_places_and_addresses_do_not(detector):
    # 1.7.6, the owner (13.12.2026): »Ägypten« and »Kreta« in mails were masked as places. A
    # country, a state, an island or a large city names nobody; a village next to a name may.
    found = lambda text: [(f.entity_type, f.text) for f in detector.analyze(text, "full")]
    assert found("Wir fliegen im Mai nach Kreta und danach nach Ägypten.") == []
    assert found("Urlaub auf Mallorca, Flug ab Linz") == []
    assert ("LOCATION", "Unterweißenbach") in found("Herr Gruber aus Unterweißenbach hat angerufen.")
    assert ("LOCATION", "Vöcklabruck") in found("Die Filiale in Vöcklabruck schließt.")
    assert ("STREET_ADDRESS", "1010 Wien") in found("Musterstraße 12, 1010 Wien")
    from pii_vault.orte import well_known
    assert well_known("Aegypten") and well_known("ST. PÖLTEN") and well_known("Gran Canaria")
    assert not well_known("Unterweißenbach") and not well_known("Wien Favoriten")


def test_a_mail_address_in_angle_brackets_is_found_and_masked(detector, real_engine):
    # 1.7.6: every mail names its sender »Name <address>«; the rule that takes HTML tags out
    # before the search took »<martina.hofbauer@kanzlei-hofbauer.at>« for a tag, and the address
    # – the name in it – reached the model unmasked (brain-mail results, found 13.12.2026).
    found = lambda text: [(f.entity_type, f.text) for f in detector.analyze(text, "full")]
    for text in ("Martina Hofbauer <martina.hofbauer@kanzlei-hofbauer.at>", "<g.purgstaller@gmx.at>",
                 '"von": "Gernot Purgstaller <g.purgstaller@gmx.at>",', "Von: Anna Huber &lt;anna.huber@firma.at&gt;",
                 "<mailto:anna.huber@firma.at>"):
        assert any(kind == "EMAIL_ADDRESS" for kind, _ in found(text)), text
    for mode in ("full", "fast"):
        assert ("EMAIL_ADDRESS", "g.purgstaller@gmx.at") in [(f.entity_type, f.text) for f in detector.analyze("X <g.purgstaller@gmx.at>", mode)]
    masked = run(real_engine, "mail", '{"von": "Martina Hofbauer <martina.hofbauer@kanzlei-hofbauer.at>", "an": ["<g.purgstaller@gmx.at>"]}')
    assert "hofbauer" not in masked.lower() and "purgstaller" not in masked and "<[[EMAIL_ADDRESS_" in masked
    # a tag stays a tag
    assert found("<b>fett</b> <a href='x'>Link</a>") == []


def test_text_in_angle_brackets_is_searched_and_only_real_tags_go(detector):
    # 1.7.6: before, everything between »<« and »>« that began with a letter was taken out unseen.
    found = lambda text: {(f.entity_type, f.text) for f in detector.analyze(text, "full")}
    assert {("PERSON", "Anna Huber"), ("PHONE_NUMBER", "0664 1234567")} <= found("Kontakt <Anna Huber, Tel. 0664 1234567>")
    assert any(kind == "PERSON" and "Ferdinand Kogler" in text for kind, text in found("Bitte an <Herrn Ferdinand Kogler> weiterleiten."))
    assert ("IBAN_CODE", "AT61 1904 3002 3457 3201") in found("IBAN <AT61 1904 3002 3457 3201>")
    # attributes' values of a real tag are searched, the tag itself is not
    assert ("EMAIL_ADDRESS", "anna.huber@firma.at") in found('<a href="mailto:anna.huber@firma.at">Anna Huber</a>')
    assert ("PERSON", "Ferdinand Kogler") in found('<input name="kunde" value="Ferdinand Kogler">')
    assert {("PERSON", "Ferdinand Kogler"), ("IBAN_CODE", "AT61 1904 3002 3457 3201")} <= found(
        "<kunde><name>Ferdinand Kogler</name><iban>AT61 1904 3002 3457 3201</iban></kunde>")


def test_a_code_with_digits_and_mixed_case_is_no_company(detector):
    # 1.7.6: »a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw« (an id from a mail) was asked about as an organisation
    found = [(f.entity_type, f.text) for f in detector.analyze("Ihre Bestellung a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw bei Anthropic Ireland", "full")]
    assert not any("aUNsb3" in text for _, text in found)
    from pii_vault.detect import _plausible
    assert _plausible("ORGANIZATION", "Raiffeisen Landesbank") and _plausible("PERSON", "Anna Huber")


def test_a_code_with_digits_and_mixed_case_is_no_company(detector):
    # 1.7.6: »a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw« (an id from a mail) was asked about as an organisation
    found = [(f.entity_type, f.text) for f in detector.analyze("Ihre Bestellung a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw bei Anthropic Ireland", "full")]
    assert not any("aUNsb3" in text for _, text in found)
    from pii_vault.detect import _plausible
    assert _plausible("ORGANIZATION", "Raiffeisen Landesbank") and _plausible("PERSON", "Anna Huber")


def test_values_as_programs_encode_them_are_found_and_masked(real_engine):
    # 1.7.6: JSON with \u codes, a Markdown link and a web address hid the name from the search
    import json
    for text, secret in ((json.dumps({"kunde": "Ferdinand Kögler"}), ["Ferdinand", "K\\u00f6gler"]),
                         ("Siehe [Ferdinand Kogler](mailto:ferdinand.kogler@gmx.at).", ["Ferdinand", "Kogler", "ferdinand.kogler"]),
                         ("https://crm.example.at/suche?name=Ferdinand%20Kogler&ort=Gleisdorf", ["Ferdinand", "Kogler", "Gleisdorf"]),
                         ("https://crm.example.at/suche?q=Ferdinand+K%C3%B6gler", ["Ferdinand", "K%C3%B6gler"])):
        masked = run(real_engine, "enc", text)
        assert not [word for word in secret if word in masked], masked
    harmless = "Fortschritt 100%25 erreicht, siehe [Kapitel 3](#kapitel-3)"
    assert run(real_engine, "enc2", harmless) == harmless


def test_a_mail_header_word_stays_and_a_name_next_to_an_address_is_kept(detector, real_engine):
    # 1.7.7: »Von: Martina Hofbauer« was masked with »Von:«; and where spaCy read name and
    # address as one name, the address pattern won and the name was not masked at all
    found = lambda text: [(f.entity_type, f.text) for f in detector.analyze(text, "full")]
    for text in ("Von: Martina Hofbauer <martina.hofbauer@kanzlei-hofbauer.at>, Urlaub auf Kreta",
                 "Martina Hofbauer martina.hofbauer@kanzlei-hofbauer.at"):
        assert {("PERSON", "Martina Hofbauer"), ("EMAIL_ADDRESS", "martina.hofbauer@kanzlei-hofbauer.at")} <= set(found(text)), text
    assert ("PERSON", "Anna Huber") in found("From: Anna Huber")
    assert {("PERSON", "Ferdinand Kogler"), ("PERSON", "Eva Huber")} <= set(found("An: Ferdinand Kogler, Cc: Eva Huber"))
    assert ("PERSON", "Ursula von der Leyen") in found("Ein Brief von Ursula von der Leyen")
    assert run(real_engine, "hdr", "Von: Martina Hofbauer").startswith("Von: [[PERSON_")


def test_a_name_before_a_colon_is_a_name_a_label_is_not(detector):
    # 1.8.1: every finding directly before »:« was taken for a label – »Mail von Ferdinand Kogler:
    # …« and the speakers of a chat export or minutes (»Anna Huber: Hallo«) went unmasked
    found = lambda text: {(f.entity_type, f.text) for f in detector.analyze(text, "full")}
    assert ("PERSON", "Ferdinand Kogler") in found("Mail von Ferdinand Kogler: bitte zurückrufen.")
    assert {("PERSON", "Anna Huber"), ("PERSON", "Max Gruber")} <= found("Anna Huber: Hallo zusammen\nMax Gruber: Passt.")
    for label in ("Log timestamp: 2026-11-29", "Key: abc", "Gemerkte Entscheidungen: eine Tabelle"):
        assert not any(kind == "PERSON" for kind, _ in found(label)), label


def test_file_names_on_web_pages_are_no_mail_address(real_engine):
    # a chat of web searches (1.9.1): retina images and bundles look like addresses
    text = ('<img src="/static/wappen@2x.png"> <img srcset="logo@3x.webp 3x"> '
            '<script src="/js/app@1.2.3.js"></script> Kontakt: anna.berger@example-bank.at')
    masked = run(real_engine, "s", text, "full")
    assert "wappen@2x.png" in masked and "logo@3x.webp" in masked and "app@1.2.3.js" in masked
    assert "anna.berger@example-bank.at" not in masked and "[[EMAIL_ADDRESS_1]]" in masked


def test_a_span_of_dates_is_no_phone_number(real_engine):
    # the PII dialog of a chat (1.10.1): »09. – 06.01.2027« was masked as a phone number
    text = "Urlaub 09. – 06.01.2027 und 02.01.–06.01.2027, erreichbar unter +43 2732 23555."
    masked = run(real_engine, "s", text, "full")
    assert "09. – 06.01.2027" in masked and "02.01.–06.01.2027" in masked
    assert "2732 23555" not in masked


def test_a_mail_address_written_with_at_in_words_is_found_and_masked(detector, real_engine):
    # 1.10.2: »anna.huber[at]firma.at«, »anna.huber <at> firma.at« … stayed readable (operator 17.12.2026)
    found = lambda text, mode="full": [(f.entity_type, f.text) for f in detector.analyze(text, mode)]
    for text in ("anna.huber[at]firma.at", "anna.huber <at> firma.at", "anna.huber(at)firma.at", "anna.huber {at} firma.at",
                 "anna.huber [ät] firma.at", "anna.huber[@]firma.at", "anna.huber -at- firma.at", "anna.huber (AT) firma (DOT) at",
                 "anna.huber[at]firma[dot]co[dot]at", "anna.huber at firma dot at", "anna.huber&lt;at&gt;firma.at"):
        for mode in ("full", "fast"):
            hits = [value for kind, value in found("Schreiben Sie an " + text + " bitte.", mode) if kind == "EMAIL_ADDRESS"]
            assert hits and "huber" in hits[0] and hits[0].rstrip().endswith("at"), (text, mode, found("Schreiben Sie an " + text + " bitte.", mode))
    masked = run(real_engine, "mail", "Kontakt: anna.huber <at> firma.at und g.purgstaller[at]gmx[dot]at")
    assert "huber" not in masked and "purgstaller" not in masked and masked.count("[[EMAIL_ADDRESS_") == 2
    # plain words stay
    for text in ("Wir treffen uns at home.", "Termin am 3. at Wien", "Preis (at cost) 3.5", "look at this.example"):
        assert not [1 for kind, _ in found(text) if kind == "EMAIL_ADDRESS"], text


def test_a_name_with_its_first_name_cut_to_an_initial_is_found(detector, real_engine):
    # 1.10.2: »A. Klinsky« and »Klinsky A.« stayed readable (operator 17.12.2026)
    persons = lambda text: [value for kind, value in [(f.entity_type, f.text) for f in detector.analyze(text, "full")] if kind == "PERSON"]
    for text, name in (("Bitte an A. Klinsky weiterleiten.", "Klinsky"), ("Gezeichnet: Klinsky A.", "Klinsky"),
                       ("Teilnehmer: Huber, M. und H.-P. Gruber", "Gruber"), ("Rückfrage bei A.Klinsky", "Klinsky"),
                       ("Mit freundlichen Grüßen\nA. Klinsky", "Klinsky")):
        assert any(name in value for value in persons(text)), (text, persons(text))
    assert any("Huber" in value for value in persons("Teilnehmer: Huber, M. und H.-P. Gruber"))
    masked = run(real_engine, "init", "Bitte an A. Klinsky und Klinsky A. senden.")
    assert "Klinsky" not in masked
    # headings, parts and nouns stay
    for text in ("A. Einleitung\nB. Sachverhalt", "Siehe Anlage A. und Variante B. dazu.", "Gruppe C. ist fertig.",
                 "1. Ziel\nA. Zusammenfassung", "Teil B. Bewertung", "etwa z. B. Kundenname", "o. Ä. Weder", "d. h. Prüfsumme"):
        assert persons(text) == [], (text, persons(text))


def test_a_name_next_to_a_known_first_name_is_found_also_by_patterns(detector):
    # 1.10.2: »Klinsky Alex« was not found; »Alex Klinsky« only by NER (operator 17.12.2026)
    persons = lambda text, mode: [f.text for f in detector.analyze(text, mode) if f.entity_type == "PERSON"]
    for mode in ("full", "fast"):
        for text, name in (("Klinsky Alex", "Klinsky Alex"), ("Klinsky, Alex", "Klinsky, Alex"),
                           ("Bitte an Alex Klinsky weiterleiten.", "Alex Klinsky"), ("Ernst Huber kommt", "Ernst Huber"),
                           ("Kollegin Anna Huber kommt", "Anna Huber"), ("Anna Maria Huber", "Anna Maria Huber")):
            assert name in persons(text, mode), (text, mode, persons(text, mode))
    for text in ("Der Bericht Anna", "Ernst nehmen wir das", "Frank und frei", "Roman lesen", "Stimme Thorsten",
                 "Am Montag Anna"):
        assert persons(text, "fast") == [], (text, persons(text, "fast"))
    assert persons("Hallo Alex, wie geht's?", "full") == ["Alex"]


def test_a_person_takes_the_first_names_in_front_of_it(detector, real_engine):
    # 1.11.2: »Hans Peter Wimmer« was found as »Peter Wimmer«, »Hans« went to the model
    persons = lambda text, mode: [f.text for f in detector.analyze(text, mode) if f.entity_type == "PERSON"]
    for mode in ("full", "fast"):
        for text, name in (
                ("Rueckruf an Hans Peter Wimmer, Telefon (0662) 123456: finde die Notiz dazu.", "Hans Peter Wimmer"),
                ("Rückruf erbeten: Hans Peter Wimmer, (0662) 123456, ab 14 Uhr", "Hans Peter Wimmer"),
                ("Maria Theresia Huber kommt morgen.", "Maria Theresia Huber"),
                ("Bitte Karl-Heinz Gruber anrufen.", "Karl-Heinz Gruber"),
                ("Anna-Lena Berger schreibt.", "Anna-Lena Berger"),
                ("Bitte Hans Peter Wimmer anrufen.", "Hans Peter Wimmer"),
                ("Rückruf an Peter Wimmer", "Peter Wimmer"),
                ("Termin Peter Wimmer", "Peter Wimmer"),
                ("Im August Peter Wimmer anrufen", "Peter Wimmer"),
                ("Hans, Peter Wimmer", "Peter Wimmer"),
                ("Hans\nPeter Wimmer", "Peter Wimmer")):
            assert name in persons(text, mode), (text, mode, persons(text, mode))
            assert not any(len(p) > len(name) and p.endswith(name) for p in persons(text, mode)), (text, mode)
    assert persons("Herr Hans Peter Wimmer ruft an", "full") == ["Herr Hans Peter Wimmer"]   # title stays as before
    masked = run(real_engine, "hpw", "Rueckruf an Hans Peter Wimmer, Telefon (0662) 123456: finde die Notiz dazu.")
    assert "Hans" not in masked and "Wimmer" not in masked and "123456" not in masked, masked


def test_a_known_person_is_masked_under_the_short_and_long_forms_of_the_first_name(real_engine):
    # 1.10.2: »Alexander Klinsky« known – »Alex Klinsky«, »Klinsky Alex« stay readable no more
    run(real_engine, "kurz", "Bitte an Alexander Klinsky weiterleiten.")
    for text in ("Alex Klinsky hat angerufen", "Klinsky, Alex", "Sascha Klinsky"):
        masked = run(real_engine, "kurz", text)
        assert "Klinsky" not in masked and "Alex " not in masked and "Sascha" not in masked, masked
