"""Detection with Microsoft Presidio: German first, English second, plus DACH patterns.

`full` runs spaCy NER and every pattern; `fast` runs the patterns only (no NLP), which is
what high-volume tool output gets. Both look at a cleaned copy of the text (see
normalize.detection_view), never at offsets of the original.
"""
from __future__ import annotations

import ipaddress
import bisect
import contextlib
import hashlib
import os
import re

import phonenumbers
from presidio_analyzer import EntityRecognizer, Pattern, PatternRecognizer, RecognizerResult
from presidio_analyzer.nlp_engine import NlpEngineProvider
from presidio_analyzer.predefined_recognizers import (
    CreditCardRecognizer, EmailRecognizer, IbanRecognizer, IpRecognizer, PhoneRecognizer, UrlRecognizer,
)

from . import normalize as nz
from .orte import well_known
from .engine import Finding

NER_ENTITIES = ["PERSON", "ORGANIZATION", "LOCATION"]
PATTERN_ENTITIES = [
    "EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE", "BIC_CODE", "CREDIT_CARD", "AT_SVNR", "AT_DE_UID",
    "AT_DE_COMPANY_REG", "AT_DE_TAX_ID", "PASSPORT_ID", "DATE_OF_BIRTH", "STREET_ADDRESS", "API_KEY",
    "DB_URI", "PERSON", "ORGANIZATION", "CUSTOMER_ID", "ISIN",
]
# A mode ending like this ("full:columns") searches the sample of a table's columns: types found only
# as a column (normalize.column_only, by default the organisations) are found there, not in free text.
COLUMNS = ":columns"
# URLs are rarely personal and flood every web page and log: off unless switched on (in the web GUI,
# or as a starting value PII_VAULT_EXTRA_ENTITIES=URL; normalize.OPTIONAL_TYPES).
OPTIONAL_ENTITIES = ["URL", "IP_ADDRESS"]

# A weak pattern counts only next to one of these words (looked for in the text before the match).
CONTEXT = {
    "AT_SVNR": ["svnr", "sv-nr", "sv nr", "sozialversicherung", "versicherungsnummer", "e-card", "ecard"],
    "AT_DE_UID": ["uid", "ust", "umsatzsteuer", "vat", "steuer"],
    "AT_DE_TAX_ID": ["steuernummer", "steuernr", "st.nr", "st.-nr", "stnr", "steuer-id", "steuerid", "idnr",
                     "identifikationsnummer", "finanzamt", "tin", "tax id", "tax number"],
    "BIC_CODE": ["bic", "swift", "bank", "iban", "konto", "überweisung", "ueberweisung"],
    "PASSPORT_ID": ["reisepass", "passnummer", "pass-nr", "passnr", "personalausweis", "ausweisnummer", "ausweis-nr",
                    "passport", "id card", "identity card"],
    "DATE_OF_BIRTH": ["geb.", "geb ", "geboren", "geburtsdatum", "geburtstag", "dob", "birth", "born", "*"],
    # KD-4711-0815, VN-2027-118: the shape alone is weak (a product code looks the same)
    "CUSTOMER_ID": ["kundennummer", "kunden-nr", "kundennr", "kd-nr", "kdnr", "vertragsnummer", "vertrags-nr", "vertragsnr",
                    "kreditnummer", "darlehensnummer", "mandatsreferenz", "aktenzeichen", "versicherungsschein", "policennummer",
                    "customer number", "customer id", "contract number", "client number", "account number"],
    "STREET_ADDRESS": ["adresse", "anschrift", "wohnhaft", "wohnort", "straße", "strasse", "str.", "gasse", "platz",
                       "weg ", "plz", "address", "lieferadresse", "rechnungsadresse"],
}
# A phone number written as one run of digits counts only after one of these words (Detector._callable).
PHONE_WORDS = ("tel", "phone", "mobil", "handy", "fax", "rufnummer", "anruf", "ruf an", "rufen sie", "erreichbar",
               "hotline", "durchwahl", "call", "kontakt", "whatsapp", "sms", "festnetz", "nummer:")
PHONE_WINDOW = 40
CONTEXT_BOOST = 0.35
CONTEXT_WINDOW = {"DATE_OF_BIRTH": 24}
DEFAULT_WINDOW = 70
# Presidio compiles patterns case-insensitively by default; names and codes need the case.
FLAGS = re.DOTALL | re.MULTILINE
GERMAN_WORDS = frozenset("der die das und ist nicht ein eine einen mit von für auf den dem des im zu sich auch wird wurde "
                         "sind bei oder aber wie wir sie ich bitte nach über unter dass kann an aus am zum zur hat".split())
ENGLISH_WORDS = frozenset("the and is are not a an with of for on to in it this that was were be been by or but as we you "
                          "please at from has have will can which their your our".split())
# Words of both languages say nothing about which one it is: with »was« and »in« counted as English, »Was
# steht in der Kundenmappe?« went to the English model, which takes long German nouns for names (12 of 25,
# 2026-12-26). More words of a short German question, only for this decision.
BOTH_LANGUAGES = frozenset("in was will an am".split())
GERMAN_QUESTION_WORDS = frozenset("um es geht steht gibt wer wo wann warum wieso welche welcher welches welchen was in ob du er ihr mir mich "
                                  "mein meine meiner meinem meinen dein deine deiner unser unsere unserer unserem ihre ihrer ihrem diese dieser "
                                  "dieses diesem diesen einer einem eines haben habe sein war waren wurden soll sollen muss müssen noch nur".split()) - BOTH_LANGUAGES
GREETINGS = frozenset(["guten tag", "guten morgen", "guten abend", "grüß gott", "gruess gott", "hallo zusammen", "servus",
                       "liebe grüße", "viele grüße", "beste grüße", "schöne grüße", "mit freundlichen grüßen",
                       "freundliche grüße", "best regards", "kind regards", "good morning", "thank you", "vielen dank"])
# a word of a greeting the model takes for a name ("Mit freundlichen Grüßen" → ORGANIZATION "Grüßen")
GREETING_WORDS = frozenset(["grüßen", "grüße", "gruß", "grüssen", "grüsse", "gruss", "regards", "wishes"])
# Words of a salutation or a closing in front of a name or a company ("Mit freundlichen Grüßen /
# Ihre Musterbank Nord AG", "Sehr geehrte Frau …"): never part of the finding (since 1.6.2).
LEAD_WORDS = GREETING_WORDS | frozenset(
    "mit freundlichen freundliche freundlichem besten beste liebe lieben viele vielen herzliche herzlichen schöne "
    "schönen sehr geehrte geehrter geehrten hochachtungsvoll ihre ihr ihren ihrem ihres ihrer euer eure "
    "hallo hi hey servus moin lieber "
    "dear yours your sincerely kind with".split())
# What is found as a name, a company, a place or an address does not reach over a line break that
# ends a unit of its own: an address line, a greeting or closing line, a line ending with a comma,
# a title alone, a company with its legal form, a heading or a list item (since 1.6.2). A name
# wrapped inside a sentence stays one finding.
LINE_BOUND = frozenset(["PERSON", "ORGANIZATION", "LOCATION", "STREET_ADDRESS", "CUSTOMER_ID"])
LABEL_WORDS = frozenset("iban bic uid svnr key log api url id pdf json xml sql http https todo ok fn hrb plz tel fax "
                        "mail email e-mail betreff subject re aw wg "
                        "bash grep read glob edit write shell zsh python node npm git github docker linux windows macos "
                        "markdown json yaml html css javascript typescript sqlite fastapi opencode claude gpt".split())
LABELS = {"PER": "PERSON", "PERSON": "PERSON", "LOC": "LOCATION", "GPE": "LOCATION", "ORG": "ORGANIZATION"}
LEGAL_FORM = (r"(?:Ges\.?\s?m\.?\s?b\.?\s?H\.?|GmbH|GesmbH|AG|KG|OG|OHG|KGaA|SE|e\.\s?U\.|e\.\s?V\.|GbR|UG|Ltd\.?|Limited|Inc\.?|"
              r"Corp\.?|LLC|PLC|S\.A\.|B\.V\.)(?:\s?&\s?Co\.?\s?(?:KG|OG|OHG|KGaA))?")

STREET_END = (r"(?:straße|strasse|str\.|gasse|weg|platz|allee|ring|gürtel|guertel|kai|damm|zeile|promenade|steig|"
              r"ufer|markt|hof|lände|laende|chaussee)")
# "Beispielweg 12": a street with its house number, not the next word of a name.
STREET_WORD = r"[A-Za-zÄÖÜäöüß\-]*(?i:" + STREET_END + r")\s+\d"
NOT_A_STREET = r"(?!" + STREET_WORD + r")"
NOT_A_NAME = (r"(?!(?:Sie|Ihr|Ihre|Ihnen|Wir|Ich|Bitte|Danke|Und|Oder|Der|Die|Das|Hat|Ist|War|Wird|Mit|Von|Aus|Bei|Zu|"
              r"Am|Im|In|An|Auf|Für|Nach|Vor|Unter|The|And|Has|Is|Was|Will|Please)\b)")
# "Mag. Handelswissenschaften", "Dr. Betriebswirtschaft": the subject of a degree, not a name.
NOT_A_SUBJECT = (r"(?![A-Za-zÄÖÜäöüß]*(?i:wissenschaft(?:en)?|wirtschaft|informatik|technik|lehre|kunde|pädagogik|"
                 r"logie|nomie|philosophie|medizin|pharmazie|architektur|wesen|studium)\b)")
# One word of a name (since 1.11.1 with every Latin letter and combining marks: »Schubertová«, »Đorđević«).
NAME_UP = "[" + nz.UPPER + "][" + nz.MARKS + "]*"
NAME_LOW = "[" + nz.LOWER + nz.MARKS + "]"
NAME_PART = NAME_UP + NAME_LOW + "+(?:-" + NAME_UP + NAME_LOW + "+)?"
NAME_WORD = NOT_A_NAME + NOT_A_SUBJECT + NOT_A_STREET + NAME_PART
TITLE_WORD = (r"(?:Herrn?|Frau|Hr\.|Fr\.|Mr\.?|Mrs\.?|Ms\.?|Dr\.|DDr\.|Prof\.|Univ\.-Prof\.|Mag\.a?|MMag\.|Ing\.|DI|"
              r"Dipl\.-Ing\.|Dipl\.-Kfm\.|PD|Doz\.)")
TITLE_TAIL = r"(?:\s+(?:" + TITLE_WORD + r"|med\.|iur\.|phil\.|techn\.|rer\.|nat\.|soc\.|oec\.|pol\.|\(FH\)|h\.\s?c\.))*"
# House number with what belongs to it: "42/3", "42 / 3-5", "42, Stg. 2, Top 3".
HOUSE_NUMBER = (r"\s+\d{1,4}[a-zA-Z]?(?:\s?[/\-]\s?\d{1,4}[a-zA-Z]?){0,3}"
                r"(?:[,/]?\s*(?:Stg\.?|Stiege|Top|Tür|Stock|OG)\s*\d{1,3}[a-zA-Z]?){0,3}(?!\d)")


class ValidatedPhoneRecognizer(PatternRecognizer):
    """AT/DE/CH numbers in every spelling; dates and arbitrary digit runs are rejected."""

    def __init__(self, default_region: str = "AT"):
        self.default_region = default_region
        super().__init__(supported_entity="PHONE_NUMBER", name="DachPhoneRecognizer", supported_language="de", patterns=[
            Pattern("INTERNATIONAL",
                    r"(?<![\w+])(?:\+|00)(?:43|49|41|39|44|1|33|31|32|420|421|36|386|385)[\s\-/.]*(?:\(\s*0\s*\)[\s\-/.]*)?"
                    r"[1-9]\d{0,4}(?:[\s\-/.]*\d){5,10}(?!\d)", 0.75),
            Pattern("NATIONAL", r"(?<![\w+.,/\-])(?:\(0[1-9]\d{0,4}\)|0[1-9]\d{0,4})(?:[\s\-/]*\d){5,10}(?!\d|\.\d)", 0.5),
        ], global_regex_flags=FLAGS)

    def validate_result(self, pattern_text: str):
        if re.fullmatch(r"\d{1,2}[./]\d{1,2}[./]\d{2,4}", pattern_text.strip()):
            return False
        e164, _ = nz.canonical_phone(pattern_text, self.default_region)
        try:
            parsed = phonenumbers.parse(e164, None)
        except phonenumbers.NumberParseException:
            return False
        # None keeps the pattern score; False drops the match.
        return None if phonenumbers.is_valid_number(parsed) else False


def isin_valid(code: str) -> bool:
    """ISO 6166: letters as 10..35, then the Luhn check over the digits gives the last one."""
    code = code.upper()
    if not re.fullmatch(r"[A-Z]{2}[A-Z0-9]{9}\d", code):
        return False
    digits = "".join(str(int(char, 36)) for char in code[:-1])
    total = 0
    for i, char in enumerate(reversed(digits)):
        n = int(char) * (2 if i % 2 == 0 else 1)
        total += n - 9 if n > 9 else n
    return (10 - total % 10) % 10 == int(code[-1])


class IsinRecognizer(PatternRecognizer):
    """International securities number (AT0000A0E9W5): two letters, nine letters or digits, a check
    digit. Only with the right check digit; a word in capitals with a digit at the end is no ISIN."""

    def __init__(self):
        super().__init__(supported_entity="ISIN", name="IsinRecognizer", supported_language="de", patterns=[
            Pattern("ISIN", r"(?<![A-Za-z0-9])[A-Z]{2}(?=[A-Z]*\d)[A-Z0-9]{9}\d(?![A-Za-z0-9])", 0.6)],
            global_regex_flags=FLAGS)

    def validate_result(self, pattern_text: str):
        return None if isin_valid(pattern_text.strip()) else False


class SvnrRecognizer(PatternRecognizer):
    """Austrian social security number: ten digits with a check digit at the fourth place."""

    def __init__(self):
        super().__init__(supported_entity="AT_SVNR", name="AtSvnrRecognizer", supported_language="de", patterns=[
            Pattern("AT_SVNR", r"(?<!\d)\d{4}[\s\-]?(?:0[1-9]|[12]\d|3[01])(?:0[1-9]|1[0-5])\d{2}(?!\d)", 0.3)],
            global_regex_flags=FLAGS)

    def validate_result(self, pattern_text: str):
        d = [int(c) for c in re.sub(r"\D", "", pattern_text)]
        if len(d) != 10:
            return False
        check = sum(w * n for w, n in zip((3, 7, 9, 0, 5, 8, 4, 2, 1, 6), d)) % 11
        return None if check == d[3] else False


class RolePersonRecognizer(EntityRecognizer):
    """»Ihr Berater Max Beispiel«, »Ansprechpartnerin: Eva Huber«: the name after a role in a letter.
    Only the name is the finding; two or three capitalised words."""

    ROLES = (r"(?:Kunden)?(?:[Bb]erater|[Bb]etreuer)(?:in)?|Ansprechpartner(?:in)?|Sachbearbeiter(?:in)?|Vermittler(?:in)?|"
             r"Filialleiter(?:in)?|Vertreter(?:in)?|[Aa]dvisor|[Cc]ontact person|[Rr]elationship manager")

    def __init__(self):
        super().__init__(supported_entities=["PERSON"], name="RolePersonRecognizer", supported_language="de")
        self.pattern = re.compile(r"\b(?:" + self.ROLES + r")\s*:?[ \t]+(" + NAME_WORD + r"(?:[ \t]+" + NAME_WORD + r"){1,2})")

    def load(self):
        pass

    def analyze(self, text, entities, nlp_artifacts=None):
        return [RecognizerResult("PERSON", m.start(1), m.end(1), 0.7, recognition_metadata={"ner": False})
                for m in self.pattern.finditer(text)]


class InitialPersonRecognizer(EntityRecognizer):
    """»A. Klinsky«, »H.-P. Müller«, »Klinsky A.«, »Klinsky, A.«: a name with its first name cut to an
    initial (since 1.10.2). Not a heading (»A. Einleitung«), not a part, variant or annex (»Anlage A.«,
    »die Variante B.«), not a common noun (»-ung«, »-heit« …)."""

    INITIAL = NAME_UP + r"\.(?:\s?-?\s?" + NAME_UP + r"\.)?"
    NOUN_END = re.compile(r"(?:ung|heit|keit|schaft|tion|ität|nis|tum|ment|ismus|ik|ei|ur|enz|anz|age|ie)$")
    NOT_AFTER = frozenset(
        "der die das den dem des ein eine einen einem eines punkt teil anlage anhang beilage variante option gruppe typ "
        "klasse abschnitt kapitel stufe kategorie fall spalte zeile seite version modell raum haus block stiege tür tor "
        "gebäude halle ebene phase szenario liste tabelle abbildung bild vitamin note sektor bereich programm produkt "
        "serie format team plan schritt ziffer absatz artikel paragraph buchstabe lit position pos objekt los".split())
    HEADINGS = frozenset(
        "einleitung sachverhalt allgemeines allgemeine zusammenfassung ergebnis ergebnisse anhang anlage anlagen "
        "begründung antrag anträge hintergrund ausgangslage problemstellung fazit übersicht ziel ziele inhalt "
        "vorbemerkung vorbemerkungen gegenstand rechtliche beschreibung grundlagen sonstiges schluss empfehlung "
        "maßnahmen massnahmen bewertung analyse kosten risiken termine zeitplan".split())

    def __init__(self):
        super().__init__(supported_entities=["PERSON"], name="InitialPersonRecognizer", supported_language="de")
        self.first = re.compile(r"(?<![\w.\-])(" + self.INITIAL + r"[ \t]?(" + NAME_WORD + r"))(?![\w\-])")
        self.last = re.compile(r"(?<![\w.\-])((" + NAME_WORD + r"),?[ \t]" + self.INITIAL + r")(?![\w])")

    def load(self):
        pass

    def _word_ok(self, word: str) -> bool:
        low = word.lower()
        return not (self.NOUN_END.search(low) or low in self.HEADINGS or low in self.NOT_AFTER
                    or low in GERMAN_WORDS or low in GREETING_WORDS or low in LABEL_WORDS)

    def analyze(self, text, entities, nlp_artifacts=None):
        out = []
        for m in self.first.finditer(text):
            if not self._word_ok(m.group(2)):
                continue
            # »z. B. Name«, »o. Ä. Weder«, »u. a. Huber«: the end of an abbreviation, not an initial
            if re.search(r"(?<![^\W\d_])[a-zäöüß]\.[ \t]?$", text[max(0, m.start() - 4):m.start()]):
                continue
            line_start = text.rfind("\n", 0, m.start()) + 1
            if not text[line_start:m.start()].strip() and re.match(r"[ \t]*(?:\n|$)", text[m.end():]) is None \
                    and len(m.group(1).split(".")[0]) == 1 and text[m.end():m.end() + 1] == ":":
                continue  # »A. Klinsky:« would be fine; »A. Sachverhalt:« caught by HEADINGS
            out.append(RecognizerResult("PERSON", m.start(1), m.end(1), 0.6, recognition_metadata={"ner": False}))
        for m in self.last.finditer(text):
            if not self._word_ok(m.group(2)):
                continue
            before = re.findall(r"[\wäöüßÄÖÜ]+", text[max(0, m.start() - 30):m.start()])
            if before and before[-1].lower() in self.NOT_AFTER:
                continue
            end = m.end(1)
            out.append(RecognizerResult("PERSON", m.start(1), end, 0.55, recognition_metadata={"ner": False}))
        return out


class FirstNamePersonRecognizer(EntityRecognizer):
    """»Alex Klinsky«, »Klinsky Alex«, »Klinsky, Alex«: a capitalised word next to a known first
    name (vornamen.py) is a person – also where only patterns search (since 1.10.2). Not a role or a
    thing in front of a first name (»Kollegin Anna«, »Bericht Anna«), not a greeting, a weekday or a
    month; a first name that is also a word (»Ernst«, »Rosa«) only in front of a name."""

    WORD = re.compile(NAME_PART)
    NOT_SURNAME = frozenset(
        "kollege kollegin chef chefin kunde kundin mitarbeiter mitarbeiterin herr frau herrn team gruppe projekt "
        "bericht termin meeting besprechung abteilung leiter leiterin bereich firma partner partnerin vertrag konto "
        "montag dienstag mittwoch donnerstag freitag samstag sonntag januar jänner februar feber märz april mai juni "
        "juli august september oktober november dezember heute morgen gestern frage antwort mail anruf brief "
        "sankt st onkel tante opa oma papa mama vater mutter sohn tochter bruder schwester schwager schwägerin "
        "cousin cousine neffe nichte enkel enkelin freund freundin nachbar nachbarin lehrer lehrerin doktor "
        "liebe lieber hallo servus grüß gruß danke bitte stimme sprecher sprecherin modell version agent assistent "
        "assistentin benutzer benutzerin nutzer nutzerin konto profil".split())

    def __init__(self):
        super().__init__(supported_entities=["PERSON"], name="FirstNamePersonRecognizer", supported_language="de")
        from . import vornamen
        self.v = vornamen
        self.ok = InitialPersonRecognizer()._word_ok
        self.not_a_name = re.compile(NOT_A_NAME + NOT_A_SUBJECT + NOT_A_STREET + r"\w")

    def load(self):
        pass

    def _name_word(self, text, m) -> bool:
        word = m.group(0)
        return (self.ok(word) and word.lower() not in self.NOT_SURNAME and word.lower() not in LEAD_WORDS
                and self.not_a_name.match(text, m.start()) is not None)

    def analyze(self, text, entities, nlp_artifacts=None):
        out, words = [], list(self.WORD.finditer(text))
        used = set()
        for i in range(len(words) - 1):
            a, b = words[i], words[i + 1]
            gap = text[a.end():b.start()]
            if not re.fullmatch(r"[ \t]+|,[ \t]*", gap) or (a.start() > 0 and text[a.start() - 1] in "-./@_"):
                continue
            first_a, first_b = self.v.is_first_name(a.group(0)), self.v.is_first_name(b.group(0))
            # »Alex Klinsky« (also »Anna Maria Huber«: the last name word goes along)
            if first_a and gap.strip() == "" and self._name_word(text, b) and i not in used:
                if a.group(0).lower() in self.v.AMBIGUOUS and not (self._name_word(text, b) and not first_b):
                    continue
                end = b.end()
                if i + 2 < len(words) and re.fullmatch(r"[ \t]+", text[b.end():words[i + 2].start()]) \
                        and self._name_word(text, words[i + 2]):
                    end = words[i + 2].end()
                    used.add(i + 1)
                out.append(RecognizerResult("PERSON", a.start(), end, 0.6, recognition_metadata={"ner": False}))
                used.update({i, i + 1})
                continue
            # »Klinsky Alex«, »Klinsky, Alex«: only when no name word follows (»Kollegin Anna Huber«)
            if (first_b and not first_a and i not in used and b.group(0).lower() not in self.v.AMBIGUOUS
                    and self._name_word(text, a)):
                nxt = words[i + 2] if i + 2 < len(words) else None
                if nxt and re.fullmatch(r"[ \t]+", text[b.end():nxt.start()]) and self._name_word(text, nxt):
                    continue
                out.append(RecognizerResult("PERSON", a.start(), b.end(), 0.55, recognition_metadata={"ner": False}))
                used.update({i, i + 1})
        return out


# »Hans Peter Wimmer«: the language model and the first-name pattern may find only »Peter Wimmer«
# (»Hans« is also a word, and a first name in front of a first name made no match). A person takes
# the first names right in front of it (since 1.11.2): »Maria Theresia Huber«, »Karl-Heinz Gruber«.
# Only over blanks (no punctuation, no line end), only first names (vornamen.py, a double name with a
# hyphen when both parts are), never a role, a month or a greeting (»Termin«, »Herr«, »August«), a
# first name that is also a word (»Hans«, »Ernst«) only in front of a first and a last name.
FIRST_NAME_BEFORE_RE = re.compile(r"(?<![\w\-./@_])(" + NAME_PART + r")[ \t]+$")
NAME_START_RE = re.compile(NAME_PART + r"(?=[ \t]|$)")


def with_first_names(chunk: str, start: int, end: int) -> int:
    """Where a person's finding chunk[start:end] begins with the first names in front of it."""
    from . import vornamen
    lead = NAME_START_RE.match(chunk, start, end)
    if lead is None or not _not_a_first_name_word(lead.group(0)):
        return start  # a title, a role or no name word at the start: as it was
    words = len(chunk[start:end].split())
    for _ in range(3):
        m = FIRST_NAME_BEFORE_RE.search(chunk, max(0, start - 40), start)
        if m is None:
            break
        word = m.group(1)
        if not vornamen.is_first_name(word) or not all(_not_a_first_name_word(p) for p in word.split("-")):
            break
        if word.lower() in vornamen.AMBIGUOUS and words < 2:
            break
        start, words = m.start(1), words + 1
    return start


def _not_a_first_name_word(word: str) -> bool:
    low = word.lower()
    return (low not in FirstNamePersonRecognizer.NOT_SURNAME and low not in LEAD_WORDS
            and low not in GREETING_WORDS and re.match(NOT_A_NAME + r"\w", word) is not None)


# A mail address written so that programs miss it: »anna.huber[at]firma.at«, »anna.huber <at> firma
# [dot] at«, »anna (ät) firma.at«, »anna -at- firma.at«, »anna at firma dot at« (since 1.10.2).
_AT = r"(?i:at|ät|@)"
_DOTW = r"(?i:dot|punkt)"
_BR = lambda w: (r"(?:\[\s*" + w + r"\s*\]|\(\s*" + w + r"\s*\)|<\s*" + w + r"\s*>|\{\s*" + w + r"\s*\}|&lt;\s*" + w +
                 r"\s*&gt;)")
_DOT_SEP = r"(?:\s*" + _BR(_DOTW) + r"\s*|\.)"
_LOCAL = r"(?<![\w.+\-])[A-Za-z0-9][\w.+\-]*(?<!\.)"
_DOMAIN = r"[A-Za-z0-9][\w\-]*(?:" + _DOT_SEP + r"[A-Za-z0-9][\w\-]*)*" + _DOT_SEP + r"[A-Za-z]{2,}(?![\w\-])"
OBFUSCATED_MAIL = [
    ("AT_IN_BRACKETS", _LOCAL + r"\s*(?:" + _BR(_AT) + r"|-" + _AT + r"-)\s*" + _DOMAIN, 0.85),
    ("AT_DOT_WORDS", _LOCAL + r"\s+(?i:at)\s+[A-Za-z0-9][\w\-]*(?:\s+" + _DOTW + r"\s+[A-Za-z0-9][\w\-]*)+(?![\w\-])", 0.6),
]


class AssignedSecretRecognizer(EntityRecognizer):
    """password=…, api_key: "…", token=… : only the value is the finding."""

    PATTERN = re.compile(
        r"(?i)(?<![A-Za-z])(?:pass(?:word|wort|wd)?|pwd|secret|api[_\-]?key|access[_\-]?key|auth[_\-]?token|client[_\-]?secret|"
        r"private[_\-]?key|token)(?![A-Za-z])[\"']?\s*[=:]\s*([\"']?)([^\s\"'<>,;]{8,})")

    def __init__(self):
        super().__init__(supported_entities=["API_KEY"], name="AssignedSecretRecognizer", supported_language="de")

    def load(self):
        pass

    def analyze(self, text, entities, nlp_artifacts=None):
        results = []
        for match in self.PATTERN.finditer(text):
            value = match.group(2)
            # Unquoted and shaped like code (os.environ[, settings.token, getenv(): a reference, not a secret.
            if not match.group(1) and re.fullmatch(r"[A-Za-z_]\w*(?:\.\w+)*[\[(]?.*", value) and not re.search(r"\d", value):
                continue
            # Placeholders and references are not secrets.
            if re.fullmatch(r"[$<{(\[%].*|.*[\])}>%]|null|none|true|false|undefined|example|changeme|\*+|x+", value, re.I):
                continue
            if not (re.search(r"\d", value) or re.search(r"[^\w]", value) or len(value) >= 16):
                continue
            results.append(RecognizerResult("API_KEY", match.start(2), match.end(2), 0.6))
        return results


def pattern_recognizers() -> list[EntityRecognizer]:
    def simple(entity, name, patterns):
        return PatternRecognizer(supported_entity=entity, name=name, supported_language="de",
                                 patterns=[Pattern(n, r, s) for n, r, s in patterns], global_regex_flags=FLAGS)
    return [
        ValidatedPhoneRecognizer(),
        IsinRecognizer(),
        SvnrRecognizer(),
        AssignedSecretRecognizer(),
        RolePersonRecognizer(),
        InitialPersonRecognizer(),
        FirstNamePersonRecognizer(),
        simple("EMAIL_ADDRESS", "ObfuscatedEmailRecognizer", OBFUSCATED_MAIL),
        simple("CUSTOMER_ID", "CustomerIdRecognizer", [
            ("BANK_PREFIX", r"\b(?:KD|KDNR|KNR|KTO|VN|VTR|DL|KR|MR)[\-\s]?\d{3,}(?:[\-/]\d{2,})*\b", 0.6),
            ("LETTERS_DIGITS", r"\b[A-Z]{1,4}-\d{3,}(?:-\d{2,})+\b", 0.25)]),
        simple("PERSON", "TitledPersonRecognizer", [
            ("SALUTATION_NAME", r"\b" + TITLE_WORD + TITLE_TAIL + r"\s+" + NAME_WORD +
             r"(?:\s+(?:von|van|de|zu|zur|vom)(?=\s+" + NAME_UP + r"))?(?:\s+" + NAME_WORD + r"){0,2}", 0.7)]),
        simple("ORGANIZATION", "LegalFormRecognizer", [
            ("NAME_LEGAL_FORM", r"\b[A-ZÄÖÜ][\w\-.]*(?:\s+(?:&|und|[A-ZÄÖÜ0-9][\w\-.]*)){0,3}\s+" + LEGAL_FORM + r"(?![\w])", 0.8)]),
        simple("STREET_ADDRESS", "DachAddressRecognizer", [
            ("STREET_ONE_WORD", r"\b[A-ZÄÖÜ][A-Za-zäöüßÄÖÜ\-]*" + STREET_END + HOUSE_NUMBER, 0.65),
            ("STREET_TWO_WORDS", r"\b[A-ZÄÖÜ][a-zäöüß\-]+(?:er|ner)?\s+(?:[A-ZÄÖÜ][a-zäöüß\-]+\s+)?(?:Straße|Strasse|Str\.|Gasse|"
             r"Weg|Platz|Allee|Ring|Gürtel|Kai|Damm|Zeile|Markt)" + HOUSE_NUMBER, 0.65),
            ("PLZ_CITY_COUNTRY", r"\b(?:A|D|CH)\s?-\s?\d{4,5}\s+[A-ZÄÖÜ][a-zäöüß]+(?:[\s\-][A-ZÄÖÜ][a-zäöüß]+)?", 0.6),
            ("PLZ_CITY", r"(?<![\d./\-])\d{4,5}\s+[A-ZÄÖÜ][a-zäöüß]{2,}(?:\s+(?:am|an\s+der|im|bei|ob\s+der)\s+[A-ZÄÖÜ][a-zäöüß]+)?", 0.3),
        ]),
        simple("AT_DE_UID", "UidRecognizer", [
            ("AT_UID", r"\bATU\s?\d{8}\b", 0.9), ("DE_UID", r"\bDE\s?\d{9}\b", 0.5)]),
        simple("AT_DE_COMPANY_REG", "CompanyRegisterRecognizer", [
            ("AT_FN", r"\bFN\s?\d{4,6}\s?[a-zA-Z]\b", 0.85),
            ("DE_HR", r"\b(?:HRB|HRA)\s?\d{3,7}(?:\s?[A-Z])?\b", 0.85)]),
        simple("AT_DE_TAX_ID", "TaxIdRecognizer", [
            ("AT_STNR", r"(?<![\d/])\d{2}[\s\-]?\d{3}\s?/\s?\d{4}(?![\d/])", 0.5),
            ("DE_STNR", r"(?<![\d/])\d{2,3}\s?/\s?\d{3}\s?/\s?\d{4,5}(?![\d/])", 0.6),
            ("DE_IDNR", r"(?<![\d.,])[1-9]\d{10}(?!\d|[.,]\d)", 0.15)]),
        simple("BIC_CODE", "BicRecognizer", [
            ("BIC", r"\b[A-Z]{4}(?:AT|DE|CH|LI|LU|US|GB|FR|IT|NL|ES|BE)[A-Z0-9]{2}(?:[A-Z0-9]{3})?\b", 0.3)]),
        simple("PASSPORT_ID", "PassportRecognizer", [
            ("AT_PASS", r"\b[A-Z]\s?\d{7}\b", 0.3),
            ("DE_PASS", r"\b[CFGHJKLMNPRTVWXYZ][CFGHJKLMNPRTVWXYZ0-9]{8}\b", 0.15)]),
        simple("DATE_OF_BIRTH", "BirthDateRecognizer", [
            ("DOB_EU", r"(?<![\d.])(?:0?[1-9]|[12]\d|3[01])\.\s?(?:0?[1-9]|1[0-2])\.\s?(?:19|20)\d{2}(?!\d|\.\d)", 0.15),
            ("DOB_ISO", r"(?<![\d\-])(?:19|20)\d{2}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])(?![\d\-T:])", 0.15)]),
        simple("API_KEY", "KnownKeyRecognizer", [
            ("OPENAI_ANTHROPIC", r"\bsk-(?:proj-|ant-|or-)?[A-Za-z0-9_\-]{20,}", 0.95),
            ("GITHUB_TOKEN", r"\b(?:ghp|gho|ghu|ghs|ghr|github_pat)_[A-Za-z0-9_]{20,}", 0.95),
            ("AWS_KEY", r"\b(?:AKIA|ASIA)[0-9A-Z]{16}\b", 0.95),
            ("SLACK_TOKEN", r"\bxox[abprs]-[A-Za-z0-9\-]{10,}", 0.95),
            ("JWT", r"\beyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{5,}", 0.9),
            ("BEARER", r"(?<=[Bb]earer\s)[A-Za-z0-9._\-]{20,}", 0.8),
            ("PRIVATE_KEY", r"-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]{20,}?-----END [A-Z ]*PRIVATE KEY-----", 0.95)]),
        simple("DB_URI", "DbUriRecognizer", [
            ("DB_CONN", r"\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqps?|mssql|sqlserver)://"
             r"[^\s:@/\"']+:[^\s@\"']+@[^\s\"'<>)]+", 0.95)]),
        EmailRecognizer(supported_language="de"),
        IbanRecognizer(supported_language="de"),
        CreditCardRecognizer(supported_language="de"),
        IpRecognizer(supported_language="de"),
        UrlRecognizer(supported_language="de"),
        PhoneRecognizer(supported_language="de", supported_regions=("AT", "DE", "CH", "IT", "GB", "US")),
    ]


def _public_ip(text: str) -> bool:
    try:
        ip = ipaddress.ip_address(text.strip())
    except ValueError:
        return False
    return not (ip.is_private or ip.is_loopback or ip.is_link_local or ip.is_unspecified or ip.is_multicast or ip.is_reserved)


# A word that is neither lower case nor capitalised: "kLINsky", "HUBER", "ALexander".
ODD_WORD_RE = re.compile(r"(?<![^\W\d_])(?![a-zäöüß]+(?![^\W\d_]))(?![A-ZÄÖÜ][a-zäöüß]*(?![^\W\d_]))[^\W\d_]{3,}(?![^\W\d_])")


ADDRESS_WORDS = r"(?:herrn?|frau|dr|prof|mag|ing|dipl|mr|mrs|ms|miss)\.?"
# »Schreib mir …«, »Lies den Bericht«, »Lösch das«: a short command at the start of a sentence, which the
# German model takes for a surname (10 of 62 commands, 2026-12-25). Some are surnames as well (Lösch,
# Mach, Such), so only a word of this list alone, at the start, and in front of a word that follows a
# command: »Lösch hat angerufen«, »Frau Lösch« and »Mach, die Leiterin« stay names.
COMMAND_WORDS = {"schreib", "mach", "zeig", "such", "lies", "prüf", "lösch", "kürz", "füg", "verfass", "gib", "nenn", "sag", "hol", "bau",
                 "fass", "erklär", "erstell", "ergänz", "übersetz", "kopier", "formulier", "sortier", "analysier", "beschreib", "stell",
                 "trag", "bring", "speicher", "verschieb", "vergleich", "rechne", "ordne", "schick", "schau", "nimm", "lass", "öffne"}
COMMAND_START_RE = re.compile(r"(?:^|[.!?\n»„\"])[ \t]*$")   # not behind a colon or a list mark: »Kontakt: Lösch«
COMMAND_NEXT_RE = re.compile(
    r"[ \t]+(?:(?:mir|uns|ihm|ihnen|mich|es|das|dies|den|dem|die|der|ein|eine|einen|einem|einer|alle|alles|allen|bitte|direkt|kurz|nur|jetzt|"
    r"nochmal|noch|mal|zuerst|dazu|daraus|dafür|damit|diese[nmrs]?|mein(?:e[nmrs]?)?|unser(?:e[nmrs]?)?|jede[nmrs]?)(?!\w))")
# »Such in den Unterlagen«, but »Lösch in der Filiale« may be a person: only behind words that are hardly ever one
COMMAND_PLACE_WORDS = {"schreib", "such", "lies", "schau", "füg", "trag"}
COMMAND_PLACE_RE = re.compile(
    r"[ \t]+(?:(?:in|im|aus|auf|nach|zu|für|an|von|mit|bei|über|unter)[ \t]+(?:der|den|dem|die|das|allen|alle|diese[nmrs]?|meine[nmrs]?|einer?|eine[nm]))(?!\w)")

ADDRESS_WORD_RE = re.compile(r"(?i)" + ADDRESS_WORDS)
ADDRESSED_RE = re.compile(r"(?i)(?<![^\W\d_])" + ADDRESS_WORDS + r"[ \t]+$")


# A word that is a date, a time or both: 14:00, 14.30, 14:00–15:30, 22T10:30:00+01:00 (what is left of
# "2026-06-22T10:30:00+01:00" after the tokenizer cut it at the hyphens), 2026-12-15, 15.12.2026,
# T14:00Z, 14h30. The German model takes such a word for a place (beta 122 on both test machines:
# the start of a calendar entry became [[LOCATION_2]]). Bare numbers ("Raum 2") are no such word.
CLOCK = r"\d{1,2}[:.h]\d{2}(?:[:.]\d{2}(?:[.,]\d+)?)?(?:Z|[+\-]\d{2}:?\d{2})?"
TIME_WORD = (r"(?:(?:(?:\d{4}-\d{1,2}-)?\d{1,2})?T)?" + CLOCK + r"(?:[–—\-]" + CLOCK + r")?"
             r"|\d{4}-\d{1,2}(?:-\d{1,2})?|\d{1,2}\.\d{1,2}\.(?:\d{2,4})?")
TIME_EDGE_RE = re.compile(r"^[(\[]?(?:" + TIME_WORD + r")(?:[ \t]*(?:Uhr|h))?[)\],;:]?(?=\s|$|[–—\-])"
                          r"|(?:^|(?<=\s)|(?<=[–—\-]))[(\[]?(?:" + TIME_WORD + r")(?:[ \t]*(?:Uhr|h))?[)\],;:]?$")
# "14 Uhr", "um 9 Uhr", "4 pm": an hour with the word for it
HOUR_EDGE_RE = re.compile(r"^(?:um[ \t]+)?\d{1,2}[ \t]*(?:Uhr|pm|am|p\.m\.|a\.m\.)(?=\s|$)"
                          r"|(?:^|(?<=\s))(?:um[ \t]+)?\d{1,2}[ \t]*(?:Uhr|pm|am|p\.m\.|a\.m\.)$", re.IGNORECASE)


def without_times(text: str) -> str:
    """A name, company or place as the models found it, without a date or time at either end: what
    remains when the finding was nothing but a time is empty (since 1.7.4)."""
    while True:
        cut = HOUR_EDGE_RE.sub("", TIME_EDGE_RE.sub("", text))
        if cut == text:
            return text
        text = cut.strip(" \t\n,;:–—-")


def _lowered(text: str) -> str:
    """The text in lower case, character for character: every position stays where it was."""
    return "".join(low if len(low) == 1 else char for char, low in ((c, c.lower()) for c in text))


def _plausible(entity_type: str, text: str, lower_name: bool = False) -> bool:
    if entity_type == "IP_ADDRESS":
        return _public_ip(text)
    if entity_type in NER_ENTITIES:
        # NER on German text tags plenty of ordinary nouns and code; keep what looks like a name.
        # Without a capital letter only a person is kept, and only when the model read every word
        # of it as a proper noun (`lower_name`): somebody who types everything in lower case
        # ("suche nach anna huber") still names people.
        if len(text) > 80 or "\n" in text or not (re.search("[" + nz.UPPER + "]", text) or lower_name):
            return False
        if (re.search(r"[{}<>=;|\\/_@#$%^*`~]|\d{3,}", text)
                or re.search(r"[a-z][A-Z]", text) and entity_type == "PERSON" and not lower_name):
            return False
        if entity_type == "PERSON" and re.search(r"\d", text):
            return False
        # a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw (an id of a mail, a token): a word of ten characters and more
        # with digits and both capitals and small letters is a code, never a name, company or place
        # (since 1.7.6; the owner's mail chat, 13.12.2026)
        if any(len(word) >= 10 and re.search(r"\d", word) and re.search(r"[a-z]", word) and re.search(r"[A-Z]", word)
               for word in re.split(r"[\s.]+", text)):
            return False
        # 22T10:30:00+01:00, 14:00Z: a name, a company or a place has a word of two letters or more
        if not re.search(r"[^\W\d_]{2,}", text):
            return False
        # ISMS, DORA, CISO, SWIFT: one word in capitals is an abbreviation, and the model takes
        # nearly every one for an organisation or a place. A company with its legal form
        # ("OMV AG") is still found, by the pattern.
        if entity_type in ("ORGANIZATION", "LOCATION") and re.fullmatch(r"[A-ZÄÖÜ0-9&.\-]{2,8}", text):
            return False
        # IT-Security-Audits, E-Mail-Verteiler: a compound with an abbreviation in front or with
        # several hyphens is a thing, not a person or a place.
        if entity_type in ("PERSON", "LOCATION") and re.search(r"(?:^|\s)[A-ZÄÖÜ]{1,5}-\w|\w-\w+-\w", text):
            return False
        # For an organisation only both together: "T-Mobile" and "Hypo-Alpe-Adria" are companies.
        if entity_type == "ORGANIZATION" and re.search(r"(?:^|\s)[A-ZÄÖÜ]{1,5}-\w+-\w", text):
            return False
        # Fonds ISIN, WKN-Liste: the name of a securities or account number is no company, person or place.
        if entity_type in ("ORGANIZATION", "PERSON", "LOCATION") and re.search(r"(?<![A-Za-z])(?:ISIN|WKN|LEI|IBAN|BIC)(?![A-Za-z])", text):
            return False
        # kunde.txt, example.org, v1.2: a dot inside a word is a file or host name, not a person or place.
        # »A.Klinsky« (an initial with the surname) is a name (since 1.10.2)
        if (re.search(r"\w\.\w", text) and entity_type != "ORGANIZATION"
                and not (entity_type == "PERSON" and re.fullmatch(NAME_UP + r"\.(?:-?" + NAME_UP + r"\.)?" + NAME_UP + "[" + nz.LOWER + nz.MARKS + r"\-]+", text))):
            return False
    if entity_type == "PHONE_NUMBER":
        digits = re.sub(r"\D", "", text)
        if re.fullmatch(r"\d{1,4}[./\-]\d{1,2}[./\-]\d{1,4}", text.strip()) or not 7 <= len(digits) <= 15:
            return False
        # 0.352941, (0.117647: a decimal fraction (a colour value, a measurement), not a number to call.
        if re.fullmatch(r"\(?\d\.\d+\)?", text.strip()):
            return False
        # 05/05/2025 12: a date with the hour of a time behind it, as file listings print it.
        if re.match(r"\d{1,2}[./\-]\d{1,2}[./\-](?:19|20)\d{2}(?!\d)", text.strip()):
            return False
        # 2026-12-10 16: the same in ISO order ("2026-12-10 16 Uhr", logs, tables) – 39 of 67 false
        # alarms on the M4 (10.12.2026) were this; Presidio's own phone recognizer takes it.
        if re.match(r"\(?(?:19|20)\d{2}[./\-]\d{1,2}[./\-]\d{1,2}(?!\d)", text.strip()):
            return False
        # 12.345678901, 16.3738189, (0.117647: a decimal number (a measurement, a coordinate), not a
        # number to call – one dot and at most three digits before it. "0800.123456" stays a number.
        if re.fullmatch(r"\(?\d{1,3}\.\d{4,}\)?", text.strip()):
            return False
    if entity_type == "URL":
        return not re.search(r"localhost|127\.0\.0\.1|example\.(?:com|org|net)", text)
    return True


# The word for a meeting in a subject or calendar line, also in compounds (Kundentermin,
# Mitarbeitergespräch, Teamrunde); a name often follows it (since 1.7.5).
MEETING_WORD_RE = re.compile(r"(?:[A-ZÄÖÜ][a-zäöüß]*(?:termin|gespräch|runde|telefonat|besprechung|treffen|beratung|"
                             r"abstimmung|rückruf|übergabe|einladung|schulung|essen)|Termin|Gespräch|Telefonat|"
                             r"Besprechung|Treffen|Beratung|Abstimmung|Rückruf|Übergabe|Einladung|Workshop|Meeting|"
                             r"Call|Interview|Coaching|Feedback|Onboarding|Jour-?fixe|Review|Sync)")
ADDRESS_ONLY_RE = re.compile(r"(?:Herrn?|Frau|Hr|Fr|Dr|Mag|Prof)\.?")
NO_NAME_WORDS = frozenset("montag dienstag mittwoch donnerstag freitag samstag sonntag januar februar märz april mai "
                          "juni juli august september oktober november dezember jänner feber online intern extern "
                          "team vorstand abteilung kunde kunden bank filiale raum büro projekt".split())

# Words that open a subject with the name of a thing, a room or a place behind them, not a person:
# »Raum Kranich«, »Filiale Seebrück«, »Projekt Kormoran«.
THING_WORDS = frozenset("abnahme raum besprechungsraum sitzungsraum filiale standort büro projekt produkt abteilung team "
                        "ort stadt gemeinde bezirk land straße gasse platz firma konto depot fonds kategorie "
                        "ordner datei version modell system server programm plugin skill".split())
SEGMENT_OPEN = frozenset(['"', "'", "„", "»", "|", ":", "(", "[", "-", "*", "•", "–", ">", "#"])
SEGMENT_CLOSE = frozenset(['"', "'", "“", "«", "|", ",", ";", "(", "[", ")", "–", "-", ".", "!", "?", ":"])

TOPIC_WORD_RE = re.compile(r"[A-ZÄÖÜ][A-Za-zäöüß]*(?:-[A-ZÄÖÜa-zäöüß]+)*")
NAME_TOKEN_RE = re.compile(NAME_UP + NAME_LOW + "{2,}(?:-" + NAME_UP + NAME_LOW + "+)?")
# The ending of a German (or borrowed) noun: »Mittagspause«, »Reisekosten«, »Compliance« open a
# subject even where the model takes them for a name. First names hardly end like this.
NOUN_END_RE = re.compile(r"(?:ung|heit|keit|schaft|tion|sion|ität|nis|tum|ment|ismus|ance|ence|pause|kosten|runde|"
                         r"termin|gespräch|ausschuss|bericht|antrag|plan|vertrag|wechsel|zeit|buchung|wartung|"
                         r"erinnerung|angebot|depot|liste|frage|rechnung|auftrag|meldung|prüfung|sitzung|fixe|buch|konto|bank|knöpfen?|"
                         r"handbuch|karte|vertrag|kredit|daten|status)$")



def _topic_like(text: str) -> bool:
    """A meeting word or a word with the ending of a noun: part of a subject, not of a name."""
    return MEETING_WORD_RE.fullmatch(text) is not None or NOUN_END_RE.search(text.lower()) is not None


def _segment_start(tokens, i) -> bool:
    """The token opens a line, a table cell, a list item or a quoted value."""
    if i == 0:
        return True
    before = tokens[i - 1]
    return before.is_space and "\n" in before.text or before.text in SEGMENT_OPEN or before.text_with_ws.endswith("\n")


def _segment_end(tokens, j) -> bool:
    """Nothing but the end of the line, of the cell or of the value follows."""
    return j >= len(tokens) or "\n" in tokens[j].text or tokens[j].text in SEGMENT_CLOSE or tokens[j - 1].text_with_ws.endswith("\n")


def _name_token(token) -> bool:
    """A word that can be a surname behind a meeting word: capitalised, letters only (a hyphen
    inside allowed), and a proper noun to the model or one it does not know."""
    text = token.text
    return (NAME_TOKEN_RE.fullmatch(text) is not None and not _topic_like(text)
            and text.lower() not in NO_NAME_WORDS and (token.pos_ == "PROPN" or token.is_oov))


LEAD_WORD_RE = re.compile(r"[ \t,;:.!/\-]*([^\W\d_]+)[ \t,;:.!/\-]*")
# the word of a mail header in front of a name, only with its colon (»Von: Anna Huber«; since 1.7.7)
# – »von« without one is a part of the name (»Ursula von der Leyen«)
MAIL_HEADER_RE = re.compile(r"[ \t]*(?:von|an|cc|bcc|absender|empfänger|antwort an|from|to|sender|reply-to)[ \t]*:[ \t]*", re.I)
STREET_TOKEN_RE = re.compile(r"[A-ZÄÖÜ][A-Za-zÄÖÜäöüß\-]*(?i:" + STREET_END + r")")
STREET_TAIL_RE = re.compile(r"(?:^|[ \t]+)" + STREET_TOKEN_RE.pattern + r"[ \t]*$")
HOUSE_NUMBER_AHEAD_RE = re.compile(r"[ \t]+\d")
TITLE_ONLY_RE = re.compile(r"[ \t]*" + TITLE_WORD + TITLE_TAIL + r"[ \t]*")
ADDRESS_LINE_RE = re.compile(r"[ \t]*(?:(?:(?:[A-ZÄÖÜ][\w\-]*[ \t]+){1,2}[\w\-]*|[A-ZÄÖÜ][\w\-]+)(?i:" + STREET_END + r")"
                             r"[ \t]+\d|(?:(?:A|D|CH)[ \t]?-[ \t]?)?\d{4,5}[ \t]+[A-ZÄÖÜ])")
LEGAL_LINE_END_RE = re.compile(r"(?<![^\W\d_])" + LEGAL_FORM + r"[ \t]*[.,;:]?[ \t]*$")
MARKUP_LINE_RE = re.compile(r"[ \t]*(?:#|[-*+>|][ \t]|\d{1,3}[.)][ \t])")


def _separate(chunk: str, at: int) -> bool:
    """Whether the line break at chunk[at] ends a unit of its own (since 1.6.2): what stands after
    it is another line of a letter, not the rest of a name wrapped inside a sentence."""
    first = chunk.rfind("\n", 0, at) + 1
    last = chunk.find("\n", at + 1)
    before, after = chunk[first:at].strip(), chunk[at + 1:last if last >= 0 else len(chunk)].strip()
    if not before or not after or before.endswith(","):
        return True
    words = re.sub(r"[^\w\s]", " ", before.lower()).split()
    if words and (words[-1] in GREETING_WORDS or " ".join(words[-3:]) in GREETINGS or " ".join(words[-2:]) in GREETINGS):
        return True
    return bool(TITLE_ONLY_RE.fullmatch(before) or ADDRESS_LINE_RE.match(after) or LEGAL_LINE_END_RE.search(before)
                or LEGAL_LINE_END_RE.search(after)
                or before.startswith("#") or MARKUP_LINE_RE.match(after))


def _line_part(chunk: str, start: int, end: int, entity_type: str) -> tuple[int, int] | None:
    """Where a name, a company, a place or an address really stands in chunk[start:end] (since 1.6.2).

    A match across a line break that ends a unit (`_separate`) keeps what follows the break (a
    pattern ends with what makes it one: the legal form, the house number, the name after a title
    on the line before); a name wrapped inside a sentence stays whole. Words of a salutation or a
    closing in front go ("Grüßen", "Ihre", "Sehr geehrte"), and so does a street with its house
    number behind a name ("Erika Musterfrau Beispielweg 12"). None: nothing is left."""
    if entity_type not in LINE_BOUND:
        return start, end
    for at in [i for i in range(start, end) if chunk[i] == "\n"]:
        if _separate(chunk, at):
            start = at + 1
    if entity_type != "STREET_ADDRESS":
        while True:
            header = MAIL_HEADER_RE.match(chunk, start, end)
            if header and header.end() < end:
                start = header.end()
                continue
            m = LEAD_WORD_RE.match(chunk, start, end)
            if not m or m.group(1).lower() not in LEAD_WORDS:
                break
            start = m.end()
        tail = STREET_TAIL_RE.search(chunk[start:end])
        if tail and HOUSE_NUMBER_AHEAD_RE.match(chunk, end):
            end = start + tail.start()
    while start < end and chunk[start] in " \t\n,;:":
        start += 1
    while end > start and chunk[end - 1] in " \t\n,;:":
        end -= 1
    return (start, end) if end > start else None


LINE_NUMBER_RE = re.compile(r"[ \t]*(\d{1,7})(?:: |:$|\| ?|\t)")
PIECE_TARGET = 3000    # characters of a piece on average
PIECE_LIMIT = 8000     # and at most, as long as there is a line break to cut at
PIECE_CONTEXT = 200    # of the line after a piece, so that a name across the cut is not lost


# A finding of these types is a run of whole words: a recognizer that stops inside a word
# (spaCy on a rare spelling, a pattern without that letter) leaves no letter behind (since 1.11.1).
WORD_BOUND = frozenset(["PERSON", "ORGANIZATION", "LOCATION"])


def _letter(ch: str) -> bool:
    return ch.isalpha() or nz.is_mark(ch)


def whole_words(chunk: str, start: int, end: int, entity_type: str) -> tuple[int, int]:
    """The span widened to the whole words it cuts: over combining marks for every type (»a«
    + U+0301 is one letter), over letters as well for names. Never across anything else."""
    if end <= start:
        return start, end
    words = entity_type in WORD_BOUND
    while start > 0 and (nz.is_mark(chunk[start]) or (words and _letter(chunk[start]) and _letter(chunk[start - 1]))):
        start -= 1
    while end < len(chunk) and (nz.is_mark(chunk[end]) or (words and _letter(chunk[end - 1]) and _letter(chunk[end]))):
        end += 1
    return start, end


def unnumbered(text: str) -> str:
    """The text without line numbers in front of its lines, as a tool that reads a file sets
    them ("12: …", "00012| …", cat -n). Only where the numbers count up: a part of a file
    then gives the same lines as the file itself."""
    return "\n".join(_unnumbered(text)[0])


def _unnumbered(text: str) -> tuple[list[str], int]:
    """The lines without their numbers, and the index of the first line that carried one (-1: none)."""
    lines = text.split("\n")
    if not re.search(r"^[ \t]*\d", text, re.M):
        return lines, -1
    marks = [LINE_NUMBER_RE.match(line) for line in lines]
    numbers = [int(mark.group(1)) if mark else None for mark in marks]
    first = -1
    for index, number in enumerate(numbers):
        if number is None:
            continue
        if (index > 0 and numbers[index - 1] == number - 1) or (index + 1 < len(numbers) and numbers[index + 1] == number + 1):
            lines[index] = lines[index][marks[index].end():]
            first = index if first < 0 else first
    return lines, first


HEAD_LINES = 3   # a reading tool says in a line or two which file and which lines follow


def read_pieces(text: str) -> list[str]:
    """The pieces of a text as it reaches the service: line numbers taken off, and what a
    reading tool wrote in front of the first numbered line ("Read file …, lines 1-538") as a
    piece of its own. The file's first piece is then the same as when the file came alone."""
    lines, first = _unnumbered(text)
    if 0 < first <= HEAD_LINES:
        head = "\n".join(lines[:first]).rstrip()
        return ([head] if head else []) + pieces("\n".join(lines[first:]))
    return pieces("\n".join(lines))


def pieces(text: str) -> list[str]:
    """The text cut at line breaks into pieces that are searched and remembered one by one.

    Where a piece ends is decided by the line before the cut alone (a check sum of the line,
    longer lines more likely), not by where the text begins: the same lines give the same pieces
    whether they come as a whole file, as a part of it, or after lines before them were changed.
    Each piece carries the start of the next line, so that a name across the cut is seen whole.
    White space at the end of a piece is left out: a file read by a tool ends with one line break
    less or more than the file itself, and is the same piece all the same."""
    out: list[str] = []
    start = position = 0
    lines = text.split("\n")
    for index, line in enumerate(lines):
        end = position + len(line)
        position = end + 1
        if index == len(lines) - 1:
            break
        check = int.from_bytes(hashlib.blake2b(line.encode("utf-8", "surrogatepass"), digest_size=4).digest(), "big")
        if end - start >= PIECE_LIMIT or check % PIECE_TARGET < len(line):
            follows = lines[index + 1][:PIECE_CONTEXT]
            out.append(text[start:end] + ("\n" + follows if follows.strip() else ""))
            start = position
    out.append(text[start:])
    return [piece.rstrip() for piece in out if piece.strip()] or [text]


def _line_spans(span, chunk: str):
    """The parts of a spaCy name, as (span, wrapped) (since 1.6.2).

    Cut at every line break that ends a unit (`_separate`): "Grüßen⏎Ihre Musterbank Nord AG" is a
    closing and a company, "Erika Musterfrau⏎Beispielweg 12" a name and an address line. A part
    cut off this way is kept only as two words or more, each a capitalised proper noun ("dieser
    Reihenfolge⏎Nach" under a heading gives nothing). Words of a salutation or a closing in front
    go ("Grüßen", "Ihre", "Sehr geehrte"), and so does a street with its house number behind
    ("Erika Musterfrau Beispielweg 12"). A person whose name is wrapped inside a sentence
    ("Markus⏎Weber") stays one name: `wrapped`."""
    doc = span.doc
    groups, first = [], span.start
    for i in range(span.start, span.end):
        if "\n" in doc[i].text and _separate(chunk, doc[i].idx + doc[i].text.index("\n")):
            groups.append((first, i))
            first = i + 1
    groups.append((first, span.end))
    cut = len(groups) > 1
    for i, j in groups:
        trimmed = False
        while i < j and (doc[i].is_space or doc[i].text.lower() in LEAD_WORDS):
            trimmed = trimmed or not doc[i].is_space
            i += 1
            while trimmed and i < j and doc[i].is_punct:
                i += 1
        while i < j and doc[j - 1].is_space:
            j -= 1
        while i < j and STREET_TOKEN_RE.fullmatch(doc[j - 1].text) and HOUSE_NUMBER_AHEAD_RE.match(doc.text, doc[j - 1].idx + len(doc[j - 1].text)):
            j -= 1
            trimmed = True
        if i >= j:
            continue
        words = [t for t in doc[i:j] if not t.is_space]
        if cut and not (len(words) >= 2 and all(t.pos_ == "PROPN" and t.text[:1].isupper() for t in words)):
            continue
        part = doc[i:j]
        wrapped = (any("\n" in t.text for t in part) and LABELS.get(span.label_) == "PERSON"
                   and all(t.pos_ == "PROPN" and t.text[:1].isupper() and t.text.isalpha() for t in words))
        yield part, wrapped


class Detector:
    def __init__(self, *, models: dict[str, str] | None = None, threshold: float = 0.45, english_threshold: float = 0.55,
                 chunk_size: int = 8000, overlap: int = 200, extra_entities: list[str] | None = None, workers=None):
        # `workers` (workers.Workers): the pieces are searched in processes of their own, and this
        # object only cuts the text, asks what is known and puts the findings together. It then
        # loads no language model.
        self.workers = workers
        self.threshold = threshold
        self.english_threshold = english_threshold
        self.chunk_size = chunk_size
        self.overlap = overlap
        models = models or {"de": os.environ.get("PII_VAULT_MODEL_DE", "de_core_news_md"),
                            "en": os.environ.get("PII_VAULT_MODEL_EN", "en_core_web_md")}
        # Which of them are looked for is settled per chunk by the types' states (normalize.type_off);
        # `extra_entities` switches optional types on for this process, as PII_VAULT_EXTRA_ENTITIES does.
        if extra_entities:
            nz.apply({e.strip().upper(): "on" for e in extra_entities if e.strip().upper() in OPTIONAL_ENTITIES})
        self.pattern_entities = PATTERN_ENTITIES + OPTIONAL_ENTITIES
        self.languages = list(models)
        self.nlp_engine = None
        if workers is not None:
            return
        self.patterns = pattern_recognizers()
        nlp_engine = NlpEngineProvider(nlp_configuration={
            "nlp_engine_name": "spacy",
            "models": [{"lang_code": lang, "model_name": name} for lang, name in models.items()],
            "ner_model_configuration": {
                "model_to_presidio_entity_mapping": {"PER": "PERSON", "PERSON": "PERSON", "LOC": "LOCATION",
                                                     "GPE": "LOCATION", "ORG": "ORGANIZATION"},
                "labels_to_ignore": ["MISC", "CARDINAL", "DATE", "TIME", "MONEY", "PERCENT", "QUANTITY", "ORDINAL",
                                     "NORP", "FAC", "EVENT", "LAW", "LANGUAGE", "PRODUCT", "WORK_OF_ART"],
                "low_score_entity_names": [], "low_confidence_score_multiplier": 0.4, "default_score": 0.85,
            },
        }).create_engine()
        # Only names and parts of speech are read from a text: sentence structure and base forms
        # cost a third of the time and change no finding.
        for nlp in getattr(nlp_engine, "nlp", {}).values():
            nlp.select_pipes(disable=[name for name in ("parser", "lemmatizer") if name in nlp.pipe_names])
        self.languages = list(models)
        self.nlp_engine = nlp_engine

    # ---- one chunk --------------------------------------------------------------

    def _patterns(self, chunk: str) -> list[RecognizerResult]:
        results = []
        lowered = chunk.lower()
        for recognizer in self.patterns:
            entities = [e for e in recognizer.supported_entities if e in self.pattern_entities and not nz.type_off(e)]
            if not entities:
                continue
            for result in recognizer.analyze(chunk, entities, None) or []:
                words = CONTEXT.get(result.entity_type)
                if words and result.score < self.threshold + 0.2:
                    window = CONTEXT_WINDOW.get(result.entity_type, DEFAULT_WINDOW)
                    before = lowered[max(0, result.start - window):result.start]
                    if any(word in before for word in words):
                        result.score = min(1.0, result.score + CONTEXT_BOOST)
                if result.entity_type == "PHONE_NUMBER" and not self._callable(chunk, result, lowered):
                    continue
                if result.score >= (0.4 if result.entity_type == "PHONE_NUMBER" else self.threshold):
                    results.append(result)
        return results

    @staticmethod
    def _callable(chunk: str, result: RecognizerResult, lowered: str) -> bool:
        """A run of digits alone – no "+", no "00", no space, dash, slash or dot in it, like
        012345678 – is a phone number only with a word for one before it ("Tel. 06641234567"); so is
        a number that starts with neither "+" nor "0", and none starts or ends inside a number.
        Without, it is a document, customer or reference number far more often (5 of the false
        alarms on the M4, 10.12.2026); a number written as people write numbers stays found."""
        text = chunk[result.start:result.end].strip()
        # the tail of a decimal number and the next number ("1237525.35 9535429" in a table a shell
        # command printed, 10.12.2026): a phone number never starts or ends inside a number
        if re.search(r"\d[.,]$", chunk[max(0, result.start - 2):result.start]) or \
                re.match(r"[.,]\d", chunk[result.end:result.end + 2]):
            return False
        before = lowered[max(0, result.start - PHONE_WINDOW):result.start]
        if any(word in before for word in PHONE_WORDS):
            return True
        # Without such a word a number counts only when written as one is dialled here: with "+",
        # "00" or a leading "0" of the area code. "35 9535429" is two numbers side by side.
        if not re.match(r"\(?(?:\+|0)", text):
            return False
        return not re.fullmatch(r"\(?\d+\)?", text)

    def _ner(self, chunk: str) -> list[RecognizerResult]:
        """Names from spaCy, kept only when they are made of proper nouns: the German model
        otherwise tags ordinary nouns, verbs at the start of a sentence and English words."""
        results = []
        # Each stretch of the text has one language, and a model is only run when a stretch in its
        # language is there: German text costs one model, not two.
        stretches = self._stretches(chunk)
        starts = [start for start, _ in stretches]
        present = {lang for _, lang in stretches}
        # A name in unusual spelling ("aleXander kLINsky", "ANNA HUBER") is one the models miss or
        # take for a company. They read it in lower case, so the text is read a second time in
        # lower case, and from that reading only people are taken whose spelling was unusual.
        # Only the lines with such a word are read again; the others are blanked, which keeps every
        # position and costs next to nothing.
        lowered = None
        if ODD_WORD_RE.search(chunk):
            lowered = "\n".join(_lowered(line) if ODD_WORD_RE.search(line) else " " * len(line)
                                for line in chunk.split("\n"))
        for index, lang in enumerate(self.languages):
            if lang not in present:
                continue
            score = 0.85 if index == 0 else 0.8
            doc = self.nlp_engine.process_text(chunk, lang).tokens
            ents = [(ent, False) for ent in doc.ents]
            if lang == "de":
                results += self._after_meeting(doc)
            if lowered is not None:
                ents += [(ent, True) for ent in self.nlp_engine.process_text(lowered, lang).tokens.ents
                         if ODD_WORD_RE.search(chunk[ent.start_char:ent.end_char])]
            for whole, second in ents:
                entity_type = LABELS.get(whole.label_)
                if not entity_type or second and entity_type != "PERSON":
                    continue
                # one line at a time, without the words of a greeting in front (since 1.6.2)
                for ent, wrapped in _line_spans(whole, chunk):
                    # The language of the line around the name decides, not spaCy's sentence: a German
                    # request wrapped in English boilerplate is still German where the name stands.
                    if stretches[bisect.bisect_right(starts, ent.start_char) - 1][1] != lang or ent.text.lower() in GREETINGS:
                        continue
                    tokens = [t for t in ent if not t.is_punct and not t.is_space]
                    # "herrn klinsky", "FRAU huber": in lower case the model takes the form of address
                    # into the name; it is not part of it.
                    start = ent.start_char
                    while len(tokens) > 1 and ADDRESS_WORD_RE.fullmatch(tokens[0].text):
                        tokens = tokens[1:]
                        start = tokens[0].idx
                    # Without capitals the model no longer knows the parts of speech: "gernot purgstaller"
                    # is a person to it, made of an adjective and a noun. Such a name is kept when the
                    # model calls it a person, it is two words or more of letters only, each a proper
                    # noun, noun or adjective, and at least one of them a word the model does not know
                    # (a surname mostly; "bleibt dort und gilt" has none). Words in front that are
                    # none of these ("frag bitte …") go.
                    plain = entity_type == "PERSON" and (second or ent.text == ent.text.lower())
                    loose = False
                    if plain:
                        kept = tokens
                        while len(kept) > 2 and kept[0].pos_ not in ("PROPN", "NOUN", "ADJ"):
                            kept = kept[1:]
                        loose = (len(kept) >= 2 and all(t.pos_ in ("PROPN", "NOUN", "ADJ") for t in kept)
                                 and all(len(t.text) > 2 and t.text.isalpha() for t in kept)
                                 and any(t.is_oov for t in kept)
                                 and not re.search(r"[^\w\s\-'.]", chunk[kept[0].idx:ent.end_char]))
                        if loose:
                            tokens, start = kept, kept[0].idx
                    if (len(tokens) == 1 and lang == "de" and tokens[0].text.lower() in COMMAND_WORDS
                            and COMMAND_START_RE.search(chunk[max(0, start - 8):start]) and (COMMAND_NEXT_RE.match(chunk, ent.end_char)
                                 or tokens[0].text.lower() in COMMAND_PLACE_WORDS and COMMAND_PLACE_RE.match(chunk, ent.end_char))):
                        continue
                    proper = [t for t in tokens if t.pos_ == "PROPN"]
                    if not loose:
                        if not proper or any(t.pos_ in ("VERB", "AUX", "PRON", "ADV", "SCONJ", "CCONJ", "INTJ") for t in tokens):
                            continue
                        if entity_type != "ORGANIZATION" and any(t.pos_ in ("NOUN", "ADJ") for t in tokens):
                            continue
                    if entity_type == "LOCATION" and len(tokens) > 3:
                        continue
                    end = ent.end_char
                    # "Key: …", "Log timestamp: …": a label in front of a value, not a name. A person of
                    # two or more capitalised words is a name all the same (since 1.8.1): »Mail von
                    # Ferdinand Kogler: …«, »Anna Huber: Hallo …« in a chat export or minutes went unmasked.
                    named = (entity_type == "PERSON" and len(tokens) >= 2
                             and all(t.text[:1].isupper() and t.pos_ == "PROPN" and "-" not in t.text
                                     and t.text.lower() not in LABEL_WORDS | GERMAN_WORDS | ENGLISH_WORDS for t in tokens))
                    if (chunk[end:end + 1] == ":" and not named) or ent.text.lower() in LABEL_WORDS:
                        continue
                    if entity_type == "ORGANIZATION":
                        # The tokenizer cuts "Ges.m.b.H." apart; take the legal form back in.
                        tail = re.match(r"(?:\.?\s?(?:[mbHh]\.?){1,3}|[\s,]+" + LEGAL_FORM + r")(?!\w)", chunk[end:end + 24])
                        if tail:
                            end += tail.end()
                    # A person without the usual capitals: every word a proper noun, and either two
                    # words (first and last name) or one behind a form of address. A single such word is
                    # too often an ordinary one ("elif", "tuple", "markitdown").
                    lower_name = loose or (entity_type == "PERSON" and len(proper) == len(tokens)
                                           and all(len(t.text) > 2 and t.text.isalpha() for t in tokens)
                                           and (len(tokens) > 1 or bool(ADDRESSED_RE.search(chunk[max(0, start - 12):start]))))
                    # … and not a piece of code: "elif isinstance(…)", "config.load user".
                    if lower_name and (chunk[ent.end_char:ent.end_char + 1] in tuple("(=[{._")
                                       or chunk[max(0, start - 1):start] in tuple("([{._=")):
                        lower_name = False
                    if second and not lower_name:
                        continue
                    results.append(RecognizerResult(entity_type, start, end, score,
                                                    recognition_metadata={"ner": True, "lower_name": lower_name,
                                                                          "wrapped": wrapped}))
        return results

    def _english(self, word: str) -> bool:
        """An English word ("Server", "Mode", "Secret"): the English model has a vector for it in lower case."""
        model = getattr(self.nlp_engine, "nlp", {}).get("en")
        return model is not None and model.vocab.has_vector(word.lower())

    def _after_meeting(self, doc) -> list[RecognizerResult]:
        """»Workshop Kofler«, »Kundentermin Bergmayr [ABN-MK]«, »Termin mit Frau Haslinger«: the
        surname behind the word for a meeting in a subject or a calendar line (since 1.7.5). Alone the
        model missed half of them and took a tenth for a company or a place (»Kundentermin
        Kranawetter« as one company), the subject next to it included. Kept: one or two capitalised
        words of letters that the model reads as a proper noun or does not know, with no further
        capitalised word behind them (»Kranich Leasing« is a company); between the meeting word and
        the name at most »mit«/»bei«/»für«, a form of address and up to two known nouns of the topic
        (»Beratung Baufinanzierung Pichler«). Weekdays, months and known nouns are no names."""
        out = []
        tokens = list(doc)
        places = {t.i for ent in doc.ents if ent.label_ in ("LOC", "GPE") for t in ent if not t.is_oov}
        persons = {t.i for ent in doc.ents if ent.label_ == "PER" for t in ent}
        for i, tok in enumerate(tokens):
            meeting = MEETING_WORD_RE.fullmatch(tok.text) is not None
            # The first word of a short subject (»Kreditantrag Tschernutter«, a table cell, a line of
            # a list, a value in quotes) leads to a name just as well, when the name ends the subject.
            subject = (not meeting and i + 1 < len(tokens) and _segment_start(tokens, i)
                       and tok.pos_ in ("NOUN", "PROPN", "X") and TOPIC_WORD_RE.fullmatch(tok.text) is not None
                       and tok.text.lower() not in THING_WORDS and not self._english(tok.text)
                       and (not _name_token(tok) or _topic_like(tok.text)))
            if not meeting and not subject:
                continue
            j, topic = i + 1, 0
            if j < len(tokens) and tokens[j].text.lower() in ("mit", "bei", "für", "von"):
                j += 1
            if j < len(tokens) and ADDRESS_ONLY_RE.fullmatch(tokens[j].text):
                j += 1
            while (topic < 2 and j < len(tokens)
                   and (tokens[j].pos_ == "NOUN" and not tokens[j].is_oov or _topic_like(tokens[j].text))
                   and tokens[j].text[:1].isupper() and j + 1 < len(tokens) and tokens[j + 1].text[:1].isupper()):
                j, topic = j + 1, topic + 1
            names = []
            # »Wimmer« is a noun to the model, but a person in its own reading of the line
            while j < len(tokens) and len(names) < 2 and (_name_token(tokens[j]) or tokens[j].i in persons
                                                            and NAME_TOKEN_RE.fullmatch(tokens[j].text)
                                                            and tokens[j].text.lower() not in NO_NAME_WORDS
                                                            and not _topic_like(tokens[j].text)):
                names.append(tokens[j])
                j += 1
            if not names or j < len(tokens) and tokens[j].text[:1].isupper() and tokens[j].is_alpha:
                continue
            # »Termin Linz«: a place the model knows stays the model's place
            if any(t.i in places for t in names):
                continue
            if subject and not _segment_end(tokens, j):
                continue
            # »SQL Server«, »Code Mode«, »Wiki-Plugin«: an English word or a compound with a hyphen is
            # a thing, unless the model itself read the word as part of a person
            if any("-" in t.text or self._english(t.text) and t.i not in persons for t in names):
                continue
            out.append(RecognizerResult("PERSON", names[0].idx, names[-1].idx + len(names[-1].text), 0.7,
                                        recognition_metadata={"ner": False, "after_meeting": True}))
        return out

    def _stretches(self, chunk: str) -> list[tuple[int, str]]:
        """(start, language) of every line; a long line is cut at spaces into stretches of up to 320 characters."""
        out: list[tuple[int, str]] = []
        position = 0
        for line in chunk.split("\n"):
            start, end = position, position + len(line)
            while end - start > 320:
                cut = chunk.rfind(" ", start + 160, start + 320)
                cut = cut if cut > start else start + 320
                out.append((start, self._language(chunk[start:cut])))
                start = cut
            out.append((start, self._language(chunk[start:end])))
            position = end + 1
        return out

    def _language(self, sentence: str) -> str:
        """Which model may speak about this sentence: the other one sees names everywhere."""
        words = re.findall(r"[a-zäöüß]+", sentence.lower())
        words = [w for w in words if w not in BOTH_LANGUAGES]
        german = (sum(1 for w in words if w in GERMAN_WORDS or w in GERMAN_QUESTION_WORDS)
                  + sum(1 for w in words if re.search(r"[äöüß]", w)))
        english = sum(1 for w in words if w in ENGLISH_WORDS)
        if "en" in self.languages and english > german:
            return "en"
        return self.languages[0]

    @staticmethod
    def _on_one_line(chunk: str, result: RecognizerResult) -> RecognizerResult | None:
        span = _line_part(chunk, result.start, result.end, result.entity_type)
        if span is None:
            return None
        result.start, result.end = span
        meta = result.recognition_metadata if result.recognition_metadata is not None else {}
        # "Herr Univ.-Prof.⏎Dr. med. Lukas Maier", "Frau Anna⏎Huber": a name or a company wrapped
        # inside a sentence is one finding
        if (result.entity_type in ("PERSON", "ORGANIZATION") and meta.get("ner") is not True
                and "\n" in chunk[result.start:result.end]):
            meta["wrapped"] = True
            result.recognition_metadata = meta
        return result

    @staticmethod
    def _without_overlaps(results: list[RecognizerResult]) -> list[RecognizerResult]:
        # A pattern beats NER on the same span; otherwise the surer and longer match wins.
        rank = lambda r: (r.recognition_metadata is not None and r.recognition_metadata.get("ner") is not True, r.score, r.end - r.start)
        kept: list[RecognizerResult] = []
        for result in sorted(results, key=rank, reverse=True):
            if all(result.end <= other.start or result.start >= other.end for other in kept):
                kept.append(result)
                continue
            # A name of the language model across a pattern's finding keeps its part in front
            # (»Martina Hofbauer martina.hofbauer@…« → »Martina Hofbauer«; since 1.7.7 – before,
            # the name went with it); only when no other finding is in that part.
            if (result.recognition_metadata or {}).get("ner") is not True:
                continue
            blocking = [other for other in kept if not (result.end <= other.start or result.start >= other.end)]
            # not where a rule found the name in it itself (»Mittagspause Gruber« → »Gruber«)
            if any(other.entity_type in ("PERSON", "ORGANIZATION", "LOCATION", "STREET_ADDRESS") for other in blocking):
                continue
            cut = min(other.start for other in blocking)
            if cut - result.start >= 3 and all(not (result.start < other.end and other.start < cut) for other in kept):
                kept.append(RecognizerResult(result.entity_type, result.start, cut, result.score,
                                             recognition_metadata=result.recognition_metadata))
        return sorted(kept, key=lambda r: r.start)

    takes_gate = True     # analyze takes a gate and lets it go between the pieces of a text
    takes_pieces = True   # and remembers the findings of each piece (known, full_limit, stats)
    takes_columns = True  # a mode may end in COLUMNS (a table's sample)

    def analyze(self, text: str, mode: str, gate=None, known=None, full_limit: int | None = None,
                stats: dict | None = None) -> list[Finding]:
        """What the text holds, piece by piece (see `pieces`).

        `gate`: held while one piece is searched and let go between pieces, so that a short text
        gets its turn while a long one is worked on.
        `known`: findings of pieces searched before (get_many, put_many); what is in there is not
        searched again, whoever sent it and as part of whichever text.
        `full_limit`: more than this many characters still to be searched for names are searched
        by the patterns only (mode "fast"); `stats["reduced"]` says so."""
        gate = gate if gate is not None else contextlib.nullcontext()
        parts = read_pieces(text)
        keys = [hashlib.blake2b(part.encode("utf-8", "surrogatepass"), digest_size=16).hexdigest() for part in parts]
        # What is remembered of a piece depends on the types switched off (1.9.0): kept apart.
        types = nz.current()
        tag = nz.tag_of(types)
        scope = COLUMNS if mode.endswith(COLUMNS) else ""
        found = known.get_many(mode + tag, keys) if known is not None else {}
        todo = sum(len(part) for part, key in zip(parts, keys) if key not in found)
        how = mode
        if mode.startswith("full") and full_limit is not None and todo > full_limit:
            how = "fast" + scope
            fast = known.get_many(how + tag, [key for key in keys if key not in found]) if known is not None else {}
        if stats is not None:
            stats.setdefault("keys", []).extend(keys)
            stats["pieces"] = stats.get("pieces", 0) + len(parts)
            stats["pieces_known"] = stats.get("pieces_known", 0) + sum(1 for key in keys if key in found)
            stats["reduced"] = stats.get("reduced", False) or how != mode
        findings: list[Finding] = []
        seen: set[tuple[str, str]] = set()
        new: list[tuple[str, list[Finding]]] = []
        for part, key in zip(parts, keys):
            here = found.get(key)
            if here is None and how != mode:
                here = fast.get(key)
            if here is None:
                here = self._piece(part, how, gate, types)
                found[key] = here
                new.append((key, here))
                if known is not None and len(new) >= 20:
                    known.put_many(how + tag, new)
                    new = []
            for finding in here:
                mark = (finding.entity_type, nz.decision_key(finding.text, finding.entity_type))
                if mark not in seen:
                    seen.add(mark)
                    findings.append(finding)
        if known is not None and new:
            known.put_many(how + tag, new)
        return findings

    def _piece(self, text: str, mode: str, gate, types=None) -> list[Finding]:
        gate = gate if gate is not None else contextlib.nullcontext()
        if self.workers is not None:
            # The worker process searches with the settings of the types sent along (1.10.0): it
            # has its own copy of normalize, which the web GUI's change never reaches.
            with gate:
                return [Finding(*entry) for entry in self.workers.piece(text, mode, types if types is not None else nz.current())]
        if types is not None and types != nz.current():
            with nz.using(types):
                return self._piece(text, mode, gate)
        # Types switched off are dropped before the overlaps are settled: a company name the
        # patterns found no longer pushes aside a person the language model found in it.
        drop = nz.type_off if mode.endswith(COLUMNS) else nz.free_text_off
        mode = mode[:-len(COLUMNS)] if mode.endswith(COLUMNS) else mode
        view = nz.detection_view(text)
        findings: list[Finding] = []
        seen: set[tuple[str, str]] = set()
        step = self.chunk_size - self.overlap
        for offset in range(0, max(1, len(view)), step):
            chunk = view[offset:offset + self.chunk_size]
            if not chunk.strip():
                continue
            with gate:
                results = self._patterns(chunk)
                if mode == "full":
                    results += self._ner(chunk)
            # before the overlaps are settled: a match across lines would push aside what is
            # found on one of them ("Frau Erika Musterfrau⏎Beispielweg 12" hid the address)
            results = [part for part in (self._on_one_line(chunk, r) for r in results)
                       if part is not None and not drop(part.entity_type)]
            for result in results:
                result.start, result.end = whole_words(chunk, result.start, result.end, result.entity_type)
                if result.entity_type == "PERSON":
                    result.start = with_first_names(chunk, result.start, result.end)
            for result in self._without_overlaps(results):
                snippet = chunk[result.start:result.end].strip(" \t\n,;:")
                if (result.recognition_metadata or {}).get("wrapped"):
                    # "Markus⏎Weber": one name; masking finds it across the break (engine)
                    snippet = re.sub(r"\s+", " ", snippet)
                if result.entity_type in NER_ENTITIES and (result.recognition_metadata or {}).get("ner") is True:
                    snippet = without_times(snippet)
                lower_name = bool((result.recognition_metadata or {}).get("lower_name"))
                if (not snippet or not _plausible(result.entity_type, snippet, lower_name)
                        or nz.is_noise(snippet, result.entity_type)):
                    continue
                # Kreta, Ägypten, Wien: a place everybody knows names nobody (orte.py, since 1.7.6)
                if result.entity_type == "LOCATION" and well_known(snippet):
                    continue
                key = (result.entity_type, nz.decision_key(snippet, result.entity_type))
                if key in seen:
                    continue
                seen.add(key)
                context = chunk[max(0, result.start - 40):result.end + 40].replace("\n", " ")
                findings.append(Finding(result.entity_type, snippet, float(result.score), context))
        return findings
