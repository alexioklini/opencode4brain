import threading
import time

import pytest

from pii_vault.engine import Engine, Finding
from pii_vault.vault import SessionVault, Store

PEOPLE = {"Lukas Maier": "PERSON", "AT61 1904 3002 3457 3201": "IBAN_CODE", "+43 (0) 664 123 45 67": "PHONE_NUMBER",
          "LoggerFactory": "ORGANIZATION", "lukas.maier@example.at": "EMAIL_ADDRESS"}


def anon(engine, session, text, mode="full", interactive=False, source=""):
    return engine.anonymize(session, [{"text": text, "mode": mode, "source": source}], interactive)


def one(engine, session, text, mode="full"):
    return anon(engine, session, text, mode)["texts"][0]


# ---- the vault itself ---------------------------------------------------------

def test_every_spelling_has_its_own_token_and_turns_back_exactly():
    vault = SessionVault(Store(), "s")
    vault.register("Herr Mag. Lukas Maier", "PERSON")
    masked = vault.replace("Lukas Maier, L. Maier und MAIER; auch lukas maier.")
    assert masked == "[[PERSON_1]], [[PERSON_1v2]] und [[PERSON_1v3]]; auch [[PERSON_1v4]]."
    assert vault.restore(masked) == "Lukas Maier, L. Maier und MAIER; auch lukas maier."


def test_name_parts_do_not_match_ordinary_words():
    vault = SessionVault(Store(), "s")
    vault.register("Klein Wolf", "PERSON")
    text = "ein klein wenig; der wolf heult; max_value = max(a, b)"
    assert vault.replace(text) == text
    assert vault.replace("Herr Wolf kam.") == "Herr [[PERSON_1v2]] kam."


def test_tokens_are_never_masked_again():
    vault = SessionVault(Store(), "s")
    vault.register("PERSON", "ORGANIZATION")
    assert vault.replace("[[PERSON_1]] bei PERSON") == "[[PERSON_1]] bei [[ORGANIZATION_1]]"


def test_values_match_across_line_breaks_and_json_escapes():
    vault = SessionVault(Store(), "s")
    vault.register("Markus Weber", "PERSON")
    vault.register("AT61 1904 3002 3457 3201", "IBAN_CODE")
    xml = "<Invoice><Customer>Markus\n  Weber</Customer><IBAN>AT61\n1904 3002 3457 3201</IBAN></Invoice>"
    assert vault.replace(xml) == "<Invoice><Customer>[[PERSON_1]]</Customer><IBAN>[[IBAN_CODE_1]]</IBAN></Invoice>"
    assert vault.replace('{"n": "Markus\\nWeber", "iban": "AT611904300234573201"}') == \
        '{"n": "[[PERSON_1]]", "iban": "[[IBAN_CODE_1v2]]"}'


def test_a_value_hyphenated_at_a_line_end_is_masked_whole():
    for spot_search in (True, False):
        vault = SessionVault(Store(), "s")
        vault.spot_search = spot_search
        vault.register("Hildegard Stadlbauer", "PERSON")
        vault.register("Ferdinand Kranzlmüller", "PERSON")
        vault.register("Lederergasse 9", "STREET_ADDRESS")
        # As a PDF gives it, and as `read` gives it with a line number in front of every line.
        plain = "Frau Mag. Hildegard Stadl-\nbauer und Herr Kranzl-  \n  müller, Lederer-\ngasse 9. Die Haus-\nverwaltung bleibt."
        assert vault.replace(plain) == "Frau Mag. [[PERSON_1]] und Herr [[PERSON_2v2]], [[STREET_ADDRESS_1]]. Die Haus-\nverwaltung bleibt."
        read = "3: Frau Mag. Hildegard Stadl-\n4: bauer und Herr Kranzl-\n5: müller, Lederer-\n6: gasse 9. Die Haus-\n7: verwaltung bleibt."
        masked = vault.replace(read)
        assert masked == "3: Frau Mag. [[PERSON_1]] und Herr [[PERSON_2v2]], [[STREET_ADDRESS_1]]. Die Haus-\n7: verwaltung bleibt."
        assert vault.replace('{"t": "Hildegard Stadl-\\nbauer kommt"}') == '{"t": "[[PERSON_1]] kommt"}'
        assert vault.restore(masked) == "3: Frau Mag. Hildegard Stadlbauer und Herr Kranzlmüller, Lederergasse 9. Die Haus-\n7: verwaltung bleibt."
        # The first half alone is not the value, and a hyphen in front of a capital is no hyphenation.
        assert vault.replace("Stadl-\nmeier und Stadl-\nBauer") == "Stadl-\nmeier und Stadl-\nBauer"
        assert len(vault.entities[("PERSON", 1)].surfaces) == 1, "no spelling with a break in it is learned"


def test_a_masked_text_is_void_when_a_value_is_learned_that_stands_in_it_hyphenated():
    vault = SessionVault(Store(), "s")
    vault.register("Anna Huber", "PERSON")
    text = "Es unterschreibt Herr Wimmer-\nbauer."
    mark = len(vault.log)
    assert vault.replace(text) == text
    vault.register("Gottlieb Wimmerbauer", "PERSON")
    assert not vault.untouched(mark, text)
    assert vault.replace(text) == "Es unterschreibt Herr [[PERSON_2v2]]."


def test_phone_spellings_are_one_number():
    vault = SessionVault(Store(), "s")
    vault.register("+43 (0) 664 123 45 67", "PHONE_NUMBER")
    text = "Alt: 0043-664/1234567 oder +43 -0664 123-45-67 bzw. 0664 1234567."
    masked = vault.replace(text)
    assert "664" not in masked and masked.count("[[PHONE_NUMBER_1") == 3
    assert vault.restore(masked) == text
    assert len([e for e in vault.entities.values() if e.entity_type == "PHONE_NUMBER"]) == 1


def test_phone_in_brackets_keeps_its_placeholder():
    # Handtest 06.12.2026: "Petra Steiner (0662 123456)" read back from a file became
    # "[[PHONE_NUMBER_1v2]])" – the bracket of the sentence went into the value, the model
    # wrote "([[PHONE_NUMBER_1]])" again and again and never saw it come back.
    vault = SessionVault(Store(), "s")
    vault.register("0662 123456", "PHONE_NUMBER")
    text = "Ansprechpartner ist Petra Steiner (0662 123456), Sachbearbeiter ist A. Klinsky."
    masked = vault.replace(text)
    assert "([[PHONE_NUMBER_1]])" in masked and vault.restore(masked) == text
    # A detector that hands over the bracket does not make it a spelling either.
    assert vault.register("(0662 123456", "PHONE_NUMBER").surfaces == ["0662 123456"]
    # The area code in brackets is a spelling of its own, and masked (it was not before).
    pair = "Tel. (0662) 123456 oder (0662)123456 oder (0)662 123456"
    masked = vault.replace(pair)
    assert "662" not in masked and vault.restore(masked) == pair
    assert len([e for e in vault.entities.values() if e.entity_type == "PHONE_NUMBER"]) == 1


def test_people_are_linked_by_sound_and_typo_but_not_across_first_names():
    vault = SessionVault(Store(), "s")
    first = vault.register("Lukas Maier", "PERSON")
    assert vault.register("L. Mayer", "PERSON") is first
    assert vault.register("Lukas Meier", "PERSON") is first
    assert vault.register("Anna Mayer", "PERSON") is not first
    arnold = vault.register("Christoph Schwarzenegger", "PERSON")
    assert vault.register("Christoph Schwarzeneger", "PERSON") is arnold
    assert vault.register("Christoph Bergmann", "PERSON") is not arnold


def test_organisations_are_linked_without_their_legal_form():
    vault = SessionVault(Store(), "s")
    acme = vault.register("AlpenTech Ges.m.b.H.", "ORGANIZATION")
    assert vault.register("Alpentech GmbH", "ORGANIZATION") is acme
    masked = vault.replace("Kurzform: Alpentech GmbH bzw. Alpentech; ALPENTECH AG")
    assert "lpen" not in masked.lower().replace("alpentech ag", "")
    assert vault.register("Alpenbau GmbH", "ORGANIZATION") is not acme


def test_street_abbreviation_is_the_same_address():
    vault = SessionVault(Store(), "s")
    vault.register("Mariahilfer Straße 42/3", "STREET_ADDRESS")
    assert vault.replace("Lieferung an Mariahilfer Str. 42/3.") == "Lieferung an [[STREET_ADDRESS_1v2]]."
    assert vault.replace("Mariahilferstrasse 42/3") == "[[STREET_ADDRESS_1v3]]"


def test_every_spelling_of_an_address_is_masked_and_turns_back():
    vault = SessionVault(Store(), "s")
    street = vault.register("Mariahilfer Straße 42/3", "STREET_ADDRESS")
    town = vault.register("A-1070 Wien", "STREET_ADDRESS")
    for spelling in ("Mariahilfer-Straße 42/3", "Mariahilfer Straße 42 / 3", "mariahilferstr. 42/3", "MARIAHILFER STRASSE 42/3",
                     "Mariahilfer\nStraße 42/3", "Mariahilfer Str 42/3"):
        masked = vault.replace("an " + spelling + ", dann")
        assert masked.startswith("an [[STREET_ADDRESS_1") and masked.endswith("]], dann"), (spelling, masked)
        assert vault.restore(masked) == "an " + " ".join(spelling.split()) + ", dann"
        assert vault.register(spelling, "STREET_ADDRESS") is street
    for spelling in ("1070 Wien", "A 1070 Wien", "a-1070 wien", "A - 1070 Wien"):
        assert vault.replace(spelling).startswith("[[STREET_ADDRESS_2"), spelling
        assert vault.register(spelling, "STREET_ADDRESS") is town
    # Door, stair and floor belong to the building: masked with it, each spelling turns back exactly.
    for spelling in ("Mariahilfer Straße 42", "Mariahilfer Straße 42/3-5", "Mariahilfer Str. 42, Stg. 2, Top 3",
                     "Mariahilfer Straße 42 Tür 7", "Mariahilfer Straße 42/31"):
        masked = vault.replace("an " + spelling + ". Dann")
        assert masked.startswith("an [[STREET_ADDRESS_1") and masked.endswith("]]. Dann"), (spelling, masked)
        assert vault.restore(masked) == "an " + spelling + ". Dann"
        assert vault.register(spelling, "STREET_ADDRESS") is street
    # An abbreviated street name is the known address when its letters fit the name.
    for spelling in ("Mhf. Str. 42/3", "Mariah. Straße 42", "Mariahilf.-Str. 42"):
        assert vault.replace(spelling).startswith("[[STREET_ADDRESS_1"), spelling
    for other in ("Mozart. Str. 42", "Xy. Str. 42", "M. Str. 42"):
        assert "[[" not in vault.replace(other), other
    # Another house number or another town is another address.
    for other in ("Mariahilfer Straße 44", "Mariahilfer Straße 142/3", "Mariahilfer Straße 421",
                  "Neubaugasse 42/3", "1070 Wiener Neustadt", "11070 Wien", "2070 Wien"):
        assert "[[" not in vault.replace(other), other
    lane = vault.register("Stiftgasse 5", "STREET_ADDRESS")
    assert vault.replace("Stiftg. 5 und Stift-Gasse 5") == "[[STREET_ADDRESS_3v2]] und [[STREET_ADDRESS_3v3]]"
    assert vault.register("Stiftg. 5", "STREET_ADDRESS") is lane
    again = SessionVault(vault.store, "s")
    assert again.replace("Mariahilfer-Straße 42 / 3") .startswith("[[STREET_ADDRESS_1")


def test_vault_survives_a_restart():
    store = Store()
    vault = SessionVault(store, "s")
    vault.register("Lukas Maier", "PERSON")
    masked = vault.replace("Lukas Maier und L. Maier")
    again = SessionVault(store, "s")
    assert again.restore(masked) == "Lukas Maier und L. Maier"
    assert again.replace("Maier") == "[[PERSON_1v3]]"
    assert SessionVault(store, "other").replace("Lukas Maier") == "Lukas Maier"


# ---- detection modes, decisions, caches ---------------------------------------

def test_modes_full_detects_fast_only_patterns_vault_only_known(make_engine):
    engine = make_engine(PEOPLE, fast={"IBAN_CODE"})
    text = "Lukas Maier, IBAN AT61 1904 3002 3457 3201"
    assert one(engine, "a", text, "vault") == text
    assert one(engine, "a", text, "fast") == "Lukas Maier, IBAN [[IBAN_CODE_1]]"
    assert one(engine, "a", text, "full") == "[[PERSON_1]], IBAN [[IBAN_CODE_1]]"
    assert one(engine, "a", "Maier schrieb", "vault") == "[[PERSON_1v2]] schrieb"


def test_a_value_found_later_is_masked_in_earlier_texts_of_the_same_request(make_engine):
    engine = make_engine(PEOPLE)
    result = engine.anonymize("s", [{"text": "Notiz zu Maier", "mode": "vault"},
                                    {"text": "Lukas Maier ruft an", "mode": "full"}], False)
    assert result["texts"] == ["Notiz zu [[PERSON_1v2]]", "[[PERSON_1]] ruft an"]


def test_roundtrip_through_a_tool_call(make_engine):
    engine = make_engine(PEOPLE)
    prompt = one(engine, "s", "Suche Rechnung von Lukas Maier (IBAN AT61 1904 3002 3457 3201)")
    assert prompt == "Suche Rechnung von [[PERSON_1]] (IBAN [[IBAN_CODE_1]])"
    args = engine.deanonymize("s", ["[[PERSON_1]]", "[[IBAN_CODE_1]]", "[[PERSON_9]] bleibt"])
    assert args == ["Lukas Maier", "AT61 1904 3002 3457 3201", "[[PERSON_9]] bleibt"]
    assert engine.tokens("s") == {"[[PERSON_1]]": "Lukas Maier", "[[IBAN_CODE_1]]": "AT61 1904 3002 3457 3201"}


def test_unattended_requests_mask_everything_and_leave_it_open(make_engine):
    engine = make_engine(PEOPLE)
    assert one(engine, "s", "Lukas Maier nutzt LoggerFactory") == "[[PERSON_1]] nutzt [[ORGANIZATION_1]]"
    ratings = {f["text"]: f["rating"] for f in engine.findings("s")["findings"]}
    assert ratings == {"Lukas Maier": "open", "LoggerFactory": "open"}
    assert engine.findings("s")["open"] == 2


def test_review_decisions_are_applied_and_remembered(make_engine):
    engine = make_engine(PEOPLE)
    text = "Lukas Maier nutzt LoggerFactory, Mail lukas.maier@example.at"
    first = anon(engine, "s", text, interactive=True, source="Eingabe")
    assert first["review"]["count"] == 3
    review = engine.pending_reviews("s")[0]
    by_text = {item["text"]: item for item in review["items"]}
    assert by_text["Lukas Maier"]["source"] == "Eingabe" and by_text["Lukas Maier"]["masked"] is False
    engine.resolve_review(review["id"], {by_text["LoggerFactory"]["index"]: "false_positive",
                                         by_text["lukas.maier@example.at"]["index"]: "once"}, "confirmed")
    assert engine.wait_review(review["id"], 1) == "resolved"
    assert one(engine, "s", text) == "[[PERSON_1]] nutzt LoggerFactory, Mail [[EMAIL_ADDRESS_1]]"
    # Another chat: the person and the false positive are remembered, the "once" value is asked again.
    second = anon(engine, "t", text, interactive=True)
    assert [item["text"] for item in engine.pending_reviews("t")[0]["items"]] == ["lukas.maier@example.at"]
    assert second["texts"][0] == "[[PERSON_1]] nutzt LoggerFactory, Mail lukas.maier@example.at"
    ratings = {f["text"]: f["rating"] for f in engine.findings("s")["findings"]}
    assert ratings == {"Lukas Maier": "confirmed", "lukas.maier@example.at": "once"}


def test_a_decision_covers_other_spellings(make_engine):
    engine = make_engine({"Herr Mag. Lukas Maier": "PERSON", "lukas maier": "PERSON"})
    engine.decide("GLOBAL", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "false_positive"}])
    result = anon(engine, "s", "Herr Mag. Lukas Maier, klein: lukas maier", interactive=True)
    assert result["review"] is None and "[[" not in result["texts"][0]


def test_review_without_reviewer_ends_unattended_and_masks(make_engine):
    engine = make_engine(PEOPLE, grace=0.1)
    first = anon(engine, "s", "Lukas Maier", interactive=True)
    assert first["texts"] == ["Lukas Maier"]            # nothing is sent on in this state: the plugin waits
    assert engine.wait_review(first["review"]["id"], 2) == "unattended"
    assert one(engine, "s", "Lukas Maier") == "[[PERSON_1]]"
    # The next request asks about the value that was masked meanwhile.
    later = anon(engine, "s", "Lukas Maier", interactive=True)
    item = engine.pending_reviews("s")[0]["items"][0]
    assert later["texts"] == ["[[PERSON_1]]"] and item["masked"] is True and item["text"] == "Lukas Maier"


def test_a_review_taken_by_a_screen_waits_for_the_decision_without_being_asked_again(make_engine):
    engine = make_engine(PEOPLE, grace=0.1)
    review_id = anon(engine, "s", "Lukas Maier", interactive=True)["review"]["id"]
    taken = engine.attend_review(review_id)
    assert [item["text"] for item in taken["items"]] == ["Lukas Maier"]
    time.sleep(0.3)                                    # well past the grace period, and nobody polls
    assert engine.wait_review(review_id, 0.1) == "waiting"
    engine.resolve_review(review_id, {}, "confirmed")
    assert engine.wait_review(review_id, 0.1) == "resolved"
    assert engine.attend_review(review_id) is None and engine.attend_review("unknown") is None


def test_wait_is_released_by_resolve(make_engine):
    engine = make_engine(PEOPLE, grace=5)
    review_id = anon(engine, "s", "Lukas Maier", interactive=True)["review"]["id"]
    assert engine.wait_review(review_id, 0.1) == "waiting"
    result = {}
    waiter = threading.Thread(target=lambda: result.update(status=engine.wait_review(review_id, 5)))
    waiter.start()
    time.sleep(0.1)
    engine.resolve_review(review_id, {}, "once")
    waiter.join(2)
    assert result == {"status": "resolved"}
    assert engine.resolve_review(review_id, {}, "once") == {"status": "not_found"}


def test_rating_can_be_changed_and_old_tokens_still_turn_back(make_engine):
    engine = make_engine(PEOPLE)
    masked = one(engine, "s", "Lukas Maier nutzt LoggerFactory")
    engine.decide("s", [{"entity_type": "ORGANIZATION", "text": "LoggerFactory", "decision": "false_positive"}])
    assert one(engine, "s", "Lukas Maier nutzt LoggerFactory") == "[[PERSON_1]] nutzt LoggerFactory"
    assert engine.deanonymize("s", [masked]) == ["Lukas Maier nutzt LoggerFactory"]
    assert [f["masked"] for f in engine.findings("s")["findings"] if f["text"] == "LoggerFactory"] == [False]
    engine.decide("s", [{"entity_type": "ORGANIZATION", "text": "LoggerFactory", "decision": "confirmed"}])
    assert one(engine, "s", "LoggerFactory") == "[[ORGANIZATION_1]]"
    engine.decide("s", [{"entity_type": "ORGANIZATION", "text": "LoggerFactory", "decision": "reset"}])
    assert engine.decisions() == []


def test_false_positive_reaches_other_chats(make_engine):
    engine = make_engine(PEOPLE)
    assert one(engine, "a", "LoggerFactory") == "[[ORGANIZATION_1]]"
    assert one(engine, "b", "LoggerFactory") == "[[ORGANIZATION_1]]"
    engine.decide("a", [{"entity_type": "ORGANIZATION", "text": "LoggerFactory", "decision": "false_positive"}])
    assert one(engine, "b", "LoggerFactory", "vault") == "LoggerFactory"


def test_repeated_texts_come_from_the_cache_until_something_changes(make_engine):
    engine = make_engine(PEOPLE)
    text = "Lukas Maier nutzt LoggerFactory"
    one(engine, "s", text)
    calls, misses = engine.detector.calls, engine.masked.misses
    for _ in range(3):
        assert one(engine, "s", text) == "[[PERSON_1]] nutzt [[ORGANIZATION_1]]"
    assert engine.detector.calls == calls and engine.masked.misses == misses
    engine.decide("s", [{"entity_type": "ORGANIZATION", "text": "LoggerFactory", "decision": "false_positive"}])
    assert one(engine, "s", text) == "[[PERSON_1]] nutzt LoggerFactory"


def test_sessions_are_separate_and_can_be_deleted(make_engine):
    engine = make_engine(PEOPLE)
    one(engine, "a", "Lukas Maier")
    assert one(engine, "b", "Maier", "vault") == "Maier"
    assert engine.stats()["sessions"] == 1 and engine.stats()["entities_by_type"] == {"PERSON": 1}
    assert engine.export("a")["entities"][0]["spellings"] == {"[[PERSON_1]]": "Lukas Maier"}
    engine.delete_session("a")
    assert engine.deanonymize("a", ["[[PERSON_1]]"]) == ["[[PERSON_1]]"]
    assert engine.purge(0) == 0


# ---- confidentiality markings ---------------------------------------------------------

def test_confidentiality_markings_are_whole_words_in_any_spelling():
    from pii_vault import normalize as nz
    pattern = nz.confidential_pattern(nz.CONFIDENTIAL_MARKERS)
    for text in ("STRENG VERTRAULICH — Projekt Nordstern", "streng\nvertraulich", "streng-vertraulich", "Streng  geheim",
                 "STRICTLY CONFIDENTIAL", "Top Secret", "Vermerk: Streng vertraulich."):
        assert nz.confidential_hit(text, pattern), text
    for text in ("top secretary", "strictly confidentiality", "unstreng-vertraulich", "TopSecretService",
                 "ob streng vertrauliche Daten enthalten sind", "vertraulich"):
        assert nz.confidential_hit(text, pattern) is None, text
    hit = nz.confidential_hit("Seite 1\nSTRENG\nVERTRAULICH\nÜbernahmeplan Nordstern", pattern)
    assert hit == {"marker": "STRENG VERTRAULICH", "context": "Seite 1 STRENG VERTRAULICH Übernahmeplan Nordstern"}
    assert nz.confidential_pattern(()) is None and nz.confidential_hit("Top Secret", None) is None


def test_a_marked_request_is_not_processed_and_says_where_the_marking_is(make_engine):
    engine = make_engine(PEOPLE)
    items = [{"text": "System: streng vertraulich behandeln", "mode": "vault", "source": ""},
             {"text": "Fasse die Datei für Lukas Maier zusammen", "mode": "full", "source": "Eingabe"},
             {"text": "Vermerk: STRENG VERTRAULICH\nÜbernahmeplan", "mode": "full", "source": "Werkzeug read"},
             {"text": "noch einmal streng vertraulich", "mode": "full", "source": "Werkzeug read"},
             {"text": "ok, streng vertraulich", "mode": "vault", "source": "Werkzeug edit"}]
    result = engine.anonymize("s", items, True)
    assert result["texts"] == [] and result["review"] is None
    assert result["confidential"] == [{"marker": "STRENG VERTRAULICH", "context": "Vermerk: STRENG VERTRAULICH Übernahmeplan",
                                       "source": "Werkzeug read"}]
    assert engine.findings("s")["findings"] == [] and engine.pending_reviews("s") == []
    # The caller can ask for masking anyway (the check is its decision), and unmarked requests are untouched by it.
    assert engine.anonymize("s", items, False, confidential=False)["texts"][1] == "Fasse die Datei für [[PERSON_1]] zusammen"
    assert engine.anonymize("s", items[:2], False)["confidential"] == []


def test_markings_can_be_changed_or_switched_off(make_engine):
    custom = make_engine({}, confidential_markers=("nur für den Vorstand",))
    assert custom.anonymize("s", [{"text": "NUR FÜR DEN VORSTAND", "mode": "full", "source": "Eingabe"}], False)["confidential"]
    assert custom.anonymize("s", [{"text": "streng vertraulich", "mode": "full", "source": "Eingabe"}], False)["confidential"] == []
    off = make_engine({}, confidential_markers=())
    assert off.anonymize("s", [{"text": "streng vertraulich", "mode": "full", "source": "Eingabe"}], False)["confidential"] == []


def test_a_name_part_stays_case_bound_after_it_was_seen():
    vault = SessionVault(Store(), "s")
    vault.register("Herr Mag. Lukas Müller", "PERSON")
    assert vault.replace("Müller und Lukas kamen, auch MÜLLER.") == "[[PERSON_1v2]] und [[PERSON_1v3]] kamen, auch [[PERSON_1v4]]."
    # Seen as a spelling now, but the lower-case words are still ordinary words.
    assert vault.replace("der müller mahlt, lukas") == "der müller mahlt, lukas"
    assert vault.replace("lukas müller, LUKAS MÜLLER") == "[[PERSON_1v5]], [[PERSON_1v6]]"
    again = SessionVault(vault.store, "s")
    assert again.replace("der müller mahlt") == "der müller mahlt" and again.replace("Müller") == "[[PERSON_1v2]]"


def test_a_chat_nobody_reviews_stops_waiting_long_and_a_screen_brings_the_wait_back(make_engine):
    engine = make_engine(PEOPLE, grace=0.6, grace_unattended=0.05)

    def unattended_wait(text):
        review_id = anon(engine, "s", text, interactive=True)["review"]["id"]
        started = time.perf_counter()
        assert engine.wait_review(review_id, 5) == "unattended"
        anon(engine, "s", text)                       # what the plugin does next: mask without asking
        return time.perf_counter() - started

    assert unattended_wait("Lukas Maier") >= 0.6      # the first review waits the full grace period
    for _ in range(3):                                # every later request of this headless chat: almost none
        assert unattended_wait("Lukas Maier nutzt LoggerFactory") < 0.4
    assert unattended_wait("Lukas Maier", ) < 0.4
    # Another chat is not affected.
    other = anon(engine, "t", "Lukas Maier", interactive=True)["review"]["id"]
    started = time.perf_counter()
    assert engine.wait_review(other, 5) == "unattended" and time.perf_counter() - started >= 0.6
    # A screen shows up for the first chat: it takes the review within the short wait, and the chat is attended again.
    review_id = anon(engine, "s", "Lukas Maier", interactive=True)["review"]["id"]
    assert engine.attend_review(review_id) is not None
    time.sleep(0.2)
    assert engine.wait_review(review_id, 0.1) == "waiting"
    engine.resolve_review(review_id, {}, "once")
    engine.decide("s", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "reset"}])
    again = anon(engine, "s", "Lukas Maier", interactive=True)["review"]["id"]
    started = time.perf_counter()
    assert engine.wait_review(again, 5) == "unattended" and time.perf_counter() - started >= 0.6
    closed = [e for e in engine.store.events("s", "review_closed")]
    assert closed[0]["data"]["waited_short"] is False and any(e["data"]["waited_short"] for e in closed)


# ---- masking where a value can begin gives what one pattern over the whole text gives ---------

VALUES = [
    ("Herr Mag. Lukas Müller", "PERSON"), ("Anna Maier", "PERSON"), ("Jean-Pierre de la Fontaine", "PERSON"),
    ("Sabine Groß", "PERSON"), ("Özlem Ägir", "PERSON"), ("AlpenTech Ges.m.b.H.", "ORGANIZATION"),
    ("Die Presse AG", "ORGANIZATION"), ("Wien", "LOCATION"), ("St. Pölten", "LOCATION"),
    ("+43 664 1234567", "PHONE_NUMBER"), ("01 5550103", "PHONE_NUMBER"), ("0676 5550102", "PHONE_NUMBER"),
    ("AT61 1904 3002 3457 3201", "IBAN_CODE"), ("ATU12345678", "AT_DE_UID"), ("FN 123456a", "AT_DE_COMPANY_REG"),
    ("lukas.mueller@example.org", "EMAIL_ADDRESS"), ("Mariahilfer Straße 42/3", "STREET_ADDRESS"),
    ("Äußere Hauptstraße 7", "STREET_ADDRESS"), ("A-1070 Wien", "STREET_ADDRESS"), ("Stiftgasse 5", "STREET_ADDRESS"),
    ("sk-live-abc123DEF456ghi789", "API_KEY"), ("(Muster) & Co", "ORGANIZATION"),
]
SPELLINGS = [
    "Lukas Müller", "LUKAS MÜLLER", "lukas müller", "Lukas Mueller", "Müller", "müller", "MUELLER", "L. Müller", "L.Müller",
    "Müller, Lukas", "Lukas\nMüller", "Lukas\\nMüller", "Lukas  \t Müller", "Dr. Müller", "Müllers", "Müller-Huber", "Lukas",
    "Anna Maier", "Mayer", "A. Meier", "MAIER", "Maierhof", "Jean-Pierre de la Fontaine", "de la Fontaine", "Fontaine",
    "Sabine Gross", "GROSS", "Groß", "Özlem Ägir", "Oezlem Aegir", "ÖZLEM", "AlpenTech GmbH", "ALPENTECH", "alpentech",
    "AlpenTech Ges.m.b.H.", "Die Presse", "die presse ag", "Die", "Wien", "WIEN", "Wiener", "St. Poelten", "St.\nPölten",
    "+43 (0) 664 123 45 67", "0043-664/1234567", "0664 1234567", "06641234567", "+436641234567", "(0)664 1234567",
    "1 0664 1234567", "x0664 1234567", "0664 12345678", "01/555 01 03", "+43 1 5550103", "0676-555-0102", "+43+436641234567",
    "AT611904300234573201", "at61 1904 3002 3457 3201", "AT61-1904-3002-3457-3201", "AT61 1904 3002 3457 32019", "ATU 12345678",
    "atu12345678", "FN123456a", "fn 123456 a", "Lukas.Mueller@Example.org", "Mariahilfer Str. 42/3", "Mariahilferstraße 42",
    "mariahilfer strasse 42 / 3", "Mhf. Str. 42, Stg. 2, Top 3", "Mariahilfer Straße 44", "Mariahilfer-Straße 42/3-5",
    "Äussere Hauptstr. 7", "aeußere hauptstraße 7", "Aeussere Hauptstrasse 7 Tür 3", "1070 Wien", "A 1070 Wien", "a-1070 wien",
    "CH-1070 Wien", "Stiftg. 5", "Stiftgasse 5/12", "sk-live-abc123DEF456ghi789", "SK-LIVE-ABC123DEF456GHI789", "(Muster) & Co",
    "(muster) & co", "[[PERSON_1]]", "[[PERSON_1v2]]", "[[PHONE_NUMBER_9]]", "[[Lukas Müller]]", "[[", "]]",
]
NOISE = ["der", "und", "Rechnung", "42", "7", "1070", "(", ")", ",", ".", ":", "/", "-", "\n", "\t", "\\n", '"', "x", "_", "+", "0", "A",
         "Kontakt", "Tel.", "IBAN", "Straße", "max_value", "é", "ß", "Ä"]


def filled_vault():
    vault = SessionVault(Store(":memory:"), "s")
    for text, entity_type in VALUES:
        assert vault.register(text, entity_type) is not None, text
    return vault


def test_the_places_a_value_can_begin_at_give_the_same_masking_as_one_pattern_over_the_text():
    import random
    rnd = random.Random(20261129)
    quick, slow = filled_vault(), filled_vault()
    slow.spot_search = False
    glue = ["", " ", " ", "  ", "\n", ", ", "/", "-", "x", "9", '"', "(", "\\n"]
    for round_ in range(1500):
        parts = []
        for _ in range(rnd.randint(1, 14)):
            parts.append(rnd.choice(SPELLINGS) if rnd.random() < 0.6 else rnd.choice(NOISE))
            parts.append(rnd.choice(glue))
        text = "".join(parts)
        if rnd.random() < 0.15:
            text = text.upper() if rnd.random() < 0.5 else text.lower()
        assert quick.replace(text) == slow.replace(text), repr(text)
        assert quick.tokens() == slow.tokens(), repr(text)
    assert len(quick.tokens()) > len(VALUES) * 2, "the texts taught new spellings"


def test_a_text_with_letters_whose_lower_case_is_another_matter_is_masked_the_slow_way_and_right():
    vault = filled_vault()
    for text in ("Kontakt: Lukas Müller, İstanbul", "ſtraße und Anna Maier", "µ-Wert für WIEN", "Ελληνικά Lukas Müller", "名前 Anna Maier"):
        assert vault._spots(text, vault._candidates(text)) is None, text
        masked = vault.replace(text)
        assert "Müller" not in masked and "Maier" not in masked and "WIEN" not in masked, masked
    assert vault._spots("Brief an Lukas Müller", vault._candidates("Brief an Lukas Müller")) is not None


# ---- detection runs beside the lock ------------------------------------------------------

class SlowDetector:
    """Takes its time over long texts, piece by piece, and counts how many searches run at once."""
    takes_gate = True

    def __init__(self):
        import threading
        self.lock = threading.Lock()
        self.calls, self.now, self.most = [], 0, 0

    def analyze(self, text, mode, gate):
        import time
        with self.lock:
            self.calls.append(text)
        for _ in range(6 if len(text) > 100 else 1):
            with gate:
                with self.lock:
                    self.now += 1
                    self.most = max(self.most, self.now)
                time.sleep(0.1 if len(text) > 100 else 0)
                with self.lock:
                    self.now -= 1
        return [Finding("PERSON", "Lukas Maier", 0.9, "")] if "Lukas Maier" in text else []


def test_a_long_text_does_not_hold_other_chats_and_the_same_text_is_searched_once():
    import threading
    import time
    detector = SlowDetector()
    engine = Engine(Store(":memory:"), detector, grace=0.2, detect_threads=2)
    long_text = "Ein langer Bericht über Lukas Maier. " * 20
    results, took = {}, {}

    def ask(name, session, text):
        started = time.perf_counter()
        results[name] = engine.anonymize(session, [{"text": text, "mode": "full", "source": "Eingabe"}], False)["texts"][0]
        took[name] = time.perf_counter() - started

    threads = [threading.Thread(target=ask, args=(f"long{n}", f"chat{n}", long_text)) for n in range(3)]
    threads += [threading.Thread(target=ask, args=(f"other{n}", f"chat{n + 3}", long_text + str(n))) for n in range(3)]
    for thread in threads:
        thread.start()
    time.sleep(0.05)
    ask("short", "kurz", "Hallo Lukas Maier")
    for thread in threads:
        thread.join()
    # Four long texts of 0.6 s each on two threads: the short one gets a turn between two pieces.
    assert took["short"] < 0.45 and max(took.values()) > 1.0, took
    assert results["short"] == "Hallo [[PERSON_1]]" and all("Lukas Maier" not in text for text in results.values())
    assert detector.calls.count(long_text) == 1, "three chats sent the same text at once: searched once"
    assert detector.most == 2, "never more searches at once than threads are allowed for it"
    assert engine.running == {}


def test_a_search_that_fails_is_not_remembered_and_does_not_block_the_next():
    class Failing:
        calls = 0

        def analyze(self, text, mode):
            Failing.calls += 1
            if Failing.calls == 1:
                raise RuntimeError("kaputt")
            return []

    engine = Engine(Store(":memory:"), Failing(), grace=0.2)
    item = [{"text": "irgendein Text", "mode": "full", "source": "Eingabe"}]
    with pytest.raises(RuntimeError):
        engine.anonymize("s", item, False)
    assert engine.anonymize("s", item, False)["texts"] == ["irgendein Text"] and engine.running == {}


# ---- a history is not gone through again --------------------------------------------------

def test_the_findings_of_a_text_are_taken_in_once_and_asked_about_until_decided(make_engine, monkeypatch):
    engine = make_engine({"Lukas Maier": "PERSON", "Anna Huber": "PERSON"})
    history = [{"text": "Brief an Lukas Maier", "mode": "full", "source": "Eingabe"}]
    assert engine.anonymize("s", history, False)["texts"] == ["Brief an [[PERSON_1]]"]
    vault = engine.vault("s")
    seen = []
    find = vault.find
    monkeypatch.setattr(vault, "find", lambda surface, entity_type: (seen.append(surface), find(surface, entity_type))[1])
    assert engine.anonymize("s", history, False)["texts"] == ["Brief an [[PERSON_1]]"] and seen == []
    history.append({"text": "und an Anna Huber", "mode": "full", "source": "Eingabe"})
    assert engine.anonymize("s", history, False)["texts"][1] == "und an [[PERSON_2]]" and set(seen) == {"Anna Huber"}
    # Asked for the first time: both were masked without a decision and are put to the user,
    # with every request, until there is a decision.
    for _ in range(2):
        review = engine.anonymize("s", history, True)["review"]
        assert review["count"] == 2
    engine.resolve_review(review["id"], {1: "false_positive"}, "confirmed")
    del seen[:]
    result = engine.anonymize("s", history, True)
    assert result["review"] is None and result["texts"] == ["Brief an Lukas Maier", "und an [[PERSON_2]]"]
    assert set(seen) == {"Anna Huber"}, "a decision was taken: the texts are gone through once more"
    del seen[:]
    assert engine.anonymize("s", history, True)["review"] is None and seen == []


# ---- who a new name is compared with is looked up ------------------------------------------

def test_looking_persons_and_firms_up_links_names_as_going_through_all_of_them_did():
    import random
    from rapidfuzz import fuzz
    from pii_vault import normalize as nz

    def person_scan(vault, surface):   # the rule as it was written before the index
        initial, first, last = nz.name_parts(surface)
        if len(last) < 4:
            return None
        phonetic = nz.phonetic_code(last)
        hits = []
        for key, profile in vault.persons.items():
            if not profile["last"]:
                continue
            if initial and profile["initial"] and initial != profile["initial"]:
                continue
            if first and profile["first"] and len(first) > 1 and len(profile["first"]) > 1 and fuzz.ratio(first, profile["first"]) < 80:
                continue
            alike = fuzz.ratio(nz.sound_spelling(last), nz.sound_spelling(profile["last"]))
            if (profile["phonetic"].split(":")[0] == phonetic.split(":")[0] and alike >= 80) or fuzz.ratio(last, profile["last"]) >= 85:
                hits.append(key)
        return hits[0] if len(hits) == 1 or (hits and first) else None

    def org_scan(vault, surface):
        core = nz.org_core(surface)
        if len(core) < 4:
            return None
        best, best_score = None, 0.0
        for key, known in vault.orgs.items():
            if known == core:
                return key
            score = fuzz.ratio(core, known)
            if score >= 90 and score > best_score:
                best, best_score = key, score
        return best

    rnd = random.Random(11)
    first = ["Lukas", "Lucas", "Luka", "Anna", "Anne", "Hanna", "Stefan", "Stephan", "Steffen", "Maria", "Marie", "L.", "A.", "", "Jörg", "Joerg", "Georg"]
    last = ["Maier", "Mayer", "Meier", "Meyer", "Mayr", "Maurer", "Schmidt", "Schmitt", "Schmid", "Schmied", "Müller", "Mueller", "Muller",
            "Möller", "Hofmann", "Hoffmann", "Hofman", "Christensen", "Kristensen", "Schwarzenegger", "Schwarzeneger", "Wagner", "Wegner",
            "Huber", "Hueber", "Hubert", "Steiner", "Stainer", "Achleitner", "Aichleitner", "Koch", "Kock", "Li", "Weiß", "Weiss", "Weis"]
    firms = ["AlpenTech GmbH", "Alpentec AG", "AlpenTechnik GmbH", "Alpen Tech", "Donau Bau GmbH", "Donaubau KG", "Donau Baugesellschaft",
             "Mustermann & Söhne OG", "Mustermann und Sohn", "ACME Ges.m.b.H.", "ACNE GmbH", "Kreditschutz AG", "Kreditschutzverband"]
    vault = SessionVault(Store(":memory:"), "s")
    for _ in range(900):
        if rnd.random() < 0.75:
            name = (rnd.choice(first) + " " + rnd.choice(last)).strip()
            if rnd.random() < 0.15:
                name = name[:-1] if rnd.random() < 0.5 else name + rnd.choice("nrs")
            assert vault._match_person(nz.collapse_space(name)) == person_scan(vault, nz.collapse_space(name)), name
            vault.register(name, "PERSON")
        else:
            firm = rnd.choice(firms)
            if rnd.random() < 0.3:
                firm = firm.replace("e", "", 1) if rnd.random() < 0.5 else firm.upper()
            assert vault._match_org(nz.collapse_space(firm)) == org_scan(vault, nz.collapse_space(firm)), firm
            vault.register(firm, "ORGANIZATION")
    assert len(vault.persons) > 40 and len(vault.orgs) > 8


# ---- the caches have a size, and chats that are idle are let go ----------------------------

def test_a_cache_is_bounded_by_what_its_entries_weigh():
    from pii_vault.vault import Cache
    cache = Cache(max_entries=100, max_weight=1000, weigh=len)
    for n in range(10):
        cache.put(n, "x" * 300)
    assert list(cache.entries) == [7, 8, 9] and cache.weight == 900
    assert cache.get(7) and cache.get(0) is None
    cache.put(10, "y" * 300)
    assert list(cache.entries) == [9, 7, 10], "what was used least recently went"
    cache.put(7, "z" * 50)
    assert cache.weight == 650, "an entry that is replaced weighs what it weighs now"
    cache.put(11, "w" * 5000)
    assert list(cache.entries) == [11], "an entry larger than the cache is kept alone, and is the next to go"
    cache.put(12, "v")
    assert list(cache.entries) == [12] and cache.weight == 1
    counted = Cache(max_entries=2)
    for n in range(5):
        counted.put(n, n + 1)
    assert list(counted.entries) == [3, 4]
    cache.clear()
    assert not cache.entries and cache.weight == 0


def test_chats_that_are_idle_leave_the_memory_and_come_back_whole(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON", "Anna Huber": "PERSON"}, max_chats=3, cache_mb=8)
    for n in range(6):
        assert engine.anonymize(f"chat{n}", [{"text": f"Brief {n} an Lukas Maier", "mode": "full", "source": "Eingabe"}], False)["texts"] == [
            f"Brief {n} an [[PERSON_1]]"]
    assert list(engine.vaults) == ["chat3", "chat4", "chat5"]
    # A chat with an open review is not let go.
    review = engine.anonymize("chat3", [{"text": "Brief an Anna Huber", "mode": "full", "source": "Eingabe"}], True)["review"]
    for n in range(6, 10):
        engine.anonymize(f"chat{n}", [{"text": "Hallo", "mode": "vault", "source": ""}], False)
    assert "chat3" in engine.vaults and len(engine.vaults) == 3
    engine.resolve_review(review["id"], {}, "once")
    # Back from the database: the same placeholders, and they turn back.
    again = engine.anonymize("chat0", [{"text": "Brief 0 an Lukas Maier", "mode": "full", "source": "Eingabe"},
                                       {"text": "und an Anna Huber", "mode": "full", "source": "Eingabe"}], False)["texts"]
    assert again == ["Brief 0 an [[PERSON_1]]", "und an [[PERSON_2]]"]
    assert engine.deanonymize("chat3", ["[[PERSON_1]] und [[PERSON_2]]"]) == ["Lukas Maier und Anna Huber"]
    stats = engine.stats()["cache"]
    assert stats["budget_mb"] == 8 and stats["max_chats"] == 3 and stats["used_mb"]["masked"] < 8 * 0.55 + 0.01


# ---- every finding is noted, with how it was settled ------------------------------------------

def noted(engine, session_id):
    return dict(((etype, how), count) for etype, how, count in engine.store.db.execute(
        "SELECT entity_type, how, COUNT(*) FROM findings WHERE session_id=? GROUP BY entity_type, how", (session_id,)))


def test_findings_are_noted_with_how_they_were_settled(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON", "Anna Huber": "PERSON", "Wien": "LOCATION"})
    text = [{"text": "Lukas Maier und Anna Huber in Wien, Lukas Maier", "mode": "full", "source": "Eingabe"}]
    review = engine.anonymize("a", text, True)["review"]
    assert noted(engine, "a") == {("PERSON", "open"): 2, ("LOCATION", "open"): 1}
    by_text = {item["text"]: item["index"] for item in engine.pending_reviews("a")[0]["items"]}
    engine.resolve_review(review["id"], {by_text["Wien"]: "false_positive", by_text["Anna Huber"]: "once"}, "confirmed")
    assert noted(engine, "a") == {("PERSON", "user"): 2, ("LOCATION", "fp_user"): 1}
    # The same texts again: what was decided in this chat stays decided in this chat.
    assert engine.anonymize("a", text, False)["texts"] == ["[[PERSON_1]] und [[PERSON_2]] in Wien, [[PERSON_1]]"]
    assert noted(engine, "a") == {("PERSON", "user"): 2, ("LOCATION", "fp_user"): 1}
    assert engine.vault("a").placements == 3
    # Another chat follows the remembered decisions; "once" held for the first chat only.
    engine.anonymize("b", text, False)
    assert noted(engine, "b") == {("PERSON", "known"): 1, ("PERSON", "auto"): 1, ("LOCATION", "fp_known"): 1}
    # Read from the database again, nothing is counted twice.
    engine.vaults.clear()
    engine.anonymize("b", text, False)
    assert noted(engine, "b") == {("PERSON", "known"): 1, ("PERSON", "auto"): 1, ("LOCATION", "fp_known"): 1}
    assert {f["how"] for f in engine.findings("b")["findings"]} == {"known", "auto"}
    engine.delete_session("a")
    assert noted(engine, "a") == {} and noted(engine, "b") != {}


def test_findings_carry_the_order_they_came_up_in(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON", "Anna Huber": "PERSON", "Wien": "LOCATION"})
    engine.anonymize("a", [{"text": "Anna Huber", "mode": "full", "source": "Eingabe"}], False)
    engine.anonymize("a", [{"text": "Wien", "mode": "full", "source": "Eingabe"}], False)
    engine.anonymize("a", [{"text": "Lukas Maier", "mode": "full", "source": "Eingabe"}], False)
    # A page is sorted by rating and type; `order` still says which came up first in the chat.
    page = engine.findings("a", limit=10)["findings"]
    assert [f["text"] for f in page] != ["Anna Huber", "Wien", "Lukas Maier"]
    assert {f["text"]: f["order"] for f in page} == {"Anna Huber": 1, "Wien": 2, "Lukas Maier": 3}


def test_a_question_nobody_answered_becomes_a_masking_without_decision(make_engine):
    engine = make_engine({"Lukas Maier": "PERSON"})
    text = [{"text": "Brief an Lukas Maier", "mode": "full", "source": "Eingabe"}]
    engine.anonymize("s", text, True)
    assert noted(engine, "s") == {("PERSON", "open"): 1} and engine.vault("s").placements == 0
    engine.anonymize("s", text, False)
    assert noted(engine, "s") == {("PERSON", "auto"): 1} and engine.vault("s").placements == 1
    # Taking a decision back leaves the value as nobody's decision; a false positive that holds no value is found anew.
    engine.decide("s", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "false_positive"}])
    assert noted(engine, "s") == {("PERSON", "fp_user"): 1}
    engine.decide("s", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "reset"}])
    assert noted(engine, "s") == {("PERSON", "auto"): 1}


def test_values_from_before_findings_were_noted_count_as_findings(tmp_path):
    path = str(tmp_path / "vault.db")
    store = Store(path)
    store.db.execute("INSERT INTO entities (session_id, entity_type, idx, norm_key, status, origin) VALUES "
                     "('old', 'PERSON', 1, 'a', 'active', 'auto'), ('old', 'PERSON', 2, 'b', 'active', 'confirmed'), "
                     "('old', 'PERSON', 3, 'c', 'released', 'auto')")
    store.db.execute("DELETE FROM findings")
    store.db.commit()
    store.db.close()
    again = Store(path)
    assert dict(again.db.execute("SELECT norm_key, how FROM findings WHERE session_id='old'")) == {
        "a": "auto", "b": "known", "c": "fp_known"}


def test_what_was_remembered_under_older_rules_is_read_again(tmp_path):
    import sqlite3

    from pii_vault import vault as v
    from pii_vault.detect import Finding

    cls = next(c for c in vars(v).values() if isinstance(c, type) and hasattr(c, "put_many") and hasattr(c, "purge"))
    path = str(tmp_path / "d.db")
    store = cls(path)
    store.put_many("full", [("abc", [Finding("PERSON", "Anna Huber", 0.85, "")])])
    assert store.count() == 1
    store.db.close()
    assert cls(path).count() == 1                      # same rules: kept
    db = sqlite3.connect(path)
    db.execute("UPDATE detection_rules SET version = version - 1")
    db.commit()
    db.close()
    assert cls(path).count() == 0                      # older rules: thrown away


def test_the_usual_spelling_of_a_name_becomes_the_main_one():
    """Seen in a chat: the user typed "stefan selden", the model copied the token into a PDF,
    and the name stood there in lower case although every source wrote it properly."""
    vault = SessionVault(Store(), "s")
    vault.register("stefan selden", "PERSON")
    assert vault.replace("suche nach stefan selden") == "suche nach [[PERSON_1]]"
    masked = vault.replace("Mag. Stefan Selden war Vorstand. stefan selden, STEFAN SELDEN.")
    assert masked == "Mag. [[PERSON_1]] war Vorstand. [[PERSON_1v2]], [[PERSON_1v3]]."
    assert vault.restore("NAME = '[[PERSON_1]]'") == "NAME = 'Stefan Selden'"
    assert vault.restore(masked) == "Mag. Stefan Selden war Vorstand. stefan selden, STEFAN SELDEN."
    assert vault.replace("suche nach stefan selden") == "suche nach [[PERSON_1v2]]", "the typed spelling keeps a token of its own"
    again = SessionVault(vault.store, "s")
    assert again.restore("[[PERSON_1]] / [[PERSON_1v2]]") == "Stefan Selden / stefan selden", "kept across a restart"

    capitals = SessionVault(Store(), "c")
    capitals.register("WIENER PRIVATBANK SE", "ORGANIZATION")
    capitals.replace("Die Wiener Privatbank SE berichtet.")
    assert capitals.restore("[[ORGANIZATION_1]]") == "Wiener Privatbank SE"

    usual = SessionVault(Store(), "u")
    usual.register("Lukas Maier", "PERSON")
    usual.replace("lukas maier und LUKAS MAIER")
    assert usual.restore("[[PERSON_1]]") == "Lukas Maier", "a usual spelling is never pushed aside"
    odd = SessionVault(Store(), "o")
    odd.register("aleXander kLINsky", "PERSON")
    odd.replace("alexander klinsky")
    assert odd.restore("[[PERSON_1]]") == "aleXander kLINsky", "one odd spelling does not replace another"
    odd.replace("Alexander Klinsky")
    assert odd.restore("[[PERSON_1]]") == "Alexander Klinsky"


def test_a_chat_in_use_is_not_purged_and_a_deleted_one_is_searched_in_full_once(real_engine):
    # 1.8.1: the purge went by the last value found – a chat in use for 30 days without a new
    # value lost its values, and a name standing only in the model's replies or a summary
    # (checked for known values only) then reached the model in clear.
    engine = real_engine
    reply = "Herr Ferdinand Kogler bittet um Rückruf."
    first = engine.anonymize("chat", [{"text": "Mail von Ferdinand Kogler: bitte zurückrufen.", "mode": "full"},
                                      {"text": reply, "mode": "vault"}], False)["texts"]
    assert "Kogler" not in first[1]
    db = engine.store.db
    # values and findings 40 days old, but the chat sent a request today: it stays
    db.execute("UPDATE entities SET created_at=datetime('now','-40 days') WHERE session_id='chat'")
    db.execute("UPDATE findings SET created_at=datetime('now','-40 days') WHERE session_id='chat'")
    engine.store.commit()
    assert engine.purge(30) == 0
    # no request for 40 days: purged
    db.execute("UPDATE session_seen SET last_used=datetime('now','-40 days') WHERE session_id='chat'")
    engine.store.commit()
    assert engine.purge(30) == 1
    # the chat goes on with only the model's reply (as after a summary): searched in full once
    again = engine.anonymize("chat", [{"text": reply, "mode": "vault"}], False)["texts"][0]
    assert "Kogler" not in again
    # the mark is gone with that request; known values hold as before
    assert engine.store.db.execute("SELECT COUNT(*) FROM session_forgotten WHERE session_id='chat'").fetchone()[0] == 0
    assert "Kogler" not in engine.anonymize("chat", [{"text": reply, "mode": "vault"}], False)["texts"][0]
    # a chat never deleted: a reply is checked for known values only, as before
    assert "Gruber" in engine.anonymize("other", [{"text": "Frau Eva Gruber ruft an.", "mode": "vault"}], False)["texts"][0]


def test_noting_a_request_leaves_no_write_open_for_other_connections(tmp_path):
    # 1.8.1: the second request of a chat on the same day left a write transaction open, and the
    # detections' own connection got »database is locked« on every request after it.
    import sqlite3
    path = str(tmp_path / "vault.db")
    engine = Engine(Store(path), object(), grace=0.2)
    other = sqlite3.connect(path, timeout=0)
    for _ in range(3):
        engine._seen("ses_a")
        assert not engine.store.db.in_transaction
        other.execute("CREATE TABLE IF NOT EXISTS probe (x)")
        other.execute("INSERT INTO probe VALUES (1)")
        other.commit()
    engine.delete_session("ses_a")
    assert engine._seen("ses_a") is True
    assert not engine.store.db.in_transaction
    assert engine._seen("ses_a") is False
    assert not engine.store.db.in_transaction
