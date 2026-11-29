"""Detection with Microsoft Presidio: German first, English second, plus DACH patterns.

`full` runs spaCy NER and every pattern; `fast` runs the patterns only (no NLP), which is
what high-volume tool output gets. Both look at a cleaned copy of the text (see
normalize.detection_view), never at offsets of the original.
"""
from __future__ import annotations

import ipaddress
import os
import re

import phonenumbers
from presidio_analyzer import EntityRecognizer, Pattern, PatternRecognizer, RecognizerResult
from presidio_analyzer.nlp_engine import NlpEngineProvider
from presidio_analyzer.predefined_recognizers import (
    CreditCardRecognizer, EmailRecognizer, IbanRecognizer, IpRecognizer, PhoneRecognizer, UrlRecognizer,
)

from . import normalize as nz
from .engine import Finding

NER_ENTITIES = ["PERSON", "ORGANIZATION", "LOCATION"]
PATTERN_ENTITIES = [
    "EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE", "BIC_CODE", "CREDIT_CARD", "AT_SVNR", "AT_DE_UID",
    "AT_DE_COMPANY_REG", "AT_DE_TAX_ID", "PASSPORT_ID", "DATE_OF_BIRTH", "STREET_ADDRESS", "API_KEY",
    "DB_URI", "IP_ADDRESS", "PERSON", "ORGANIZATION",
]
# URLs are rarely personal and flood every web page and log; switch them on with PII_VAULT_EXTRA_ENTITIES=URL.
OPTIONAL_ENTITIES = ["URL"]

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
    "STREET_ADDRESS": ["adresse", "anschrift", "wohnhaft", "wohnort", "straße", "strasse", "str.", "gasse", "platz",
                       "weg ", "plz", "address", "lieferadresse", "rechnungsadresse"],
}
CONTEXT_BOOST = 0.35
CONTEXT_WINDOW = {"DATE_OF_BIRTH": 24}
DEFAULT_WINDOW = 70
# Presidio compiles patterns case-insensitively by default; names and codes need the case.
FLAGS = re.DOTALL | re.MULTILINE
GERMAN_WORDS = frozenset("der die das und ist nicht ein eine einen mit von für auf den dem des im zu sich auch wird wurde "
                         "sind bei oder aber wie wir sie ich bitte nach über unter dass kann an aus am zum zur hat".split())
ENGLISH_WORDS = frozenset("the and is are not a an with of for on to in it this that was were be been by or but as we you "
                          "please at from has have will can which their your our".split())
GREETINGS = frozenset(["guten tag", "guten morgen", "guten abend", "grüß gott", "gruess gott", "hallo zusammen", "servus",
                       "liebe grüße", "viele grüße", "beste grüße", "schöne grüße", "mit freundlichen grüßen",
                       "freundliche grüße", "best regards", "kind regards", "good morning", "thank you", "vielen dank"])
LABEL_WORDS = frozenset("iban bic uid svnr key log api url id pdf json xml sql http https todo ok fn hrb plz tel fax "
                        "mail email e-mail betreff subject re aw wg "
                        "bash grep read glob edit write shell zsh python node npm git github docker linux windows macos "
                        "markdown json yaml html css javascript typescript sqlite fastapi opencode claude gpt".split())
LABELS = {"PER": "PERSON", "PERSON": "PERSON", "LOC": "LOCATION", "GPE": "LOCATION", "ORG": "ORGANIZATION"}
LEGAL_FORM = (r"(?:Ges\.?\s?m\.?\s?b\.?\s?H\.?|GmbH|GesmbH|AG|KG|OG|OHG|KGaA|SE|e\.\s?U\.|e\.\s?V\.|GbR|UG|Ltd\.?|Limited|Inc\.?|"
              r"Corp\.?|LLC|PLC|S\.A\.|B\.V\.)(?:\s?&\s?Co\.?\s?(?:KG|OG|OHG|KGaA))?")

NOT_A_NAME = (r"(?!(?:Sie|Ihr|Ihre|Ihnen|Wir|Ich|Bitte|Danke|Und|Oder|Der|Die|Das|Hat|Ist|War|Wird|Mit|Von|Aus|Bei|Zu|"
              r"Am|Im|In|An|Auf|Für|Nach|Vor|Unter|The|And|Has|Is|Was|Will|Please)\b)")
NAME_WORD = NOT_A_NAME + r"[A-ZÄÖÜ][a-zäöüßé]+(?:-[A-ZÄÖÜ][a-zäöüßé]+)?"
TITLE_WORD = (r"(?:Herrn?|Frau|Hr\.|Fr\.|Mr\.?|Mrs\.?|Ms\.?|Dr\.|DDr\.|Prof\.|Univ\.-Prof\.|Mag\.a?|MMag\.|Ing\.|DI|"
              r"Dipl\.-Ing\.|Dipl\.-Kfm\.|PD|Doz\.)")
TITLE_TAIL = r"(?:\s+(?:" + TITLE_WORD + r"|med\.|iur\.|phil\.|techn\.|rer\.|nat\.|soc\.|oec\.|pol\.|\(FH\)|h\.\s?c\.))*"
STREET_END = (r"(?:straße|strasse|str\.|gasse|weg|platz|allee|ring|gürtel|guertel|kai|damm|zeile|promenade|steig|"
              r"ufer|markt|hof|lände|laende|chaussee)")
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
            Pattern("NATIONAL", r"(?<![\w+.,/\-])\(?0[1-9]\d{0,4}\)?(?:[\s\-/]*\d){5,10}(?!\d|\.\d)", 0.5),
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
        SvnrRecognizer(),
        AssignedSecretRecognizer(),
        simple("PERSON", "TitledPersonRecognizer", [
            ("SALUTATION_NAME", r"\b" + TITLE_WORD + TITLE_TAIL + r"\s+" + NAME_WORD +
             r"(?:\s+(?:von|van|de|zu|zur|vom)(?=\s+[A-ZÄÖÜ]))?(?:\s+" + NAME_WORD + r"){0,2}", 0.7)]),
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


def _plausible(entity_type: str, text: str) -> bool:
    if entity_type == "IP_ADDRESS":
        return _public_ip(text)
    if entity_type in NER_ENTITIES:
        # NER on German text tags plenty of ordinary nouns and code; keep what looks like a name.
        if len(text) > 80 or "\n" in text or not re.search(r"[A-ZÄÖÜ]", text):
            return False
        if re.search(r"[{}<>=;|\\/_@#$%^*`~]|\d{3,}", text) or re.search(r"[a-z][A-Z]", text) and entity_type == "PERSON":
            return False
        if entity_type == "PERSON" and re.search(r"\d", text):
            return False
        # kunde.txt, example.org, v1.2: a dot inside a word is a file or host name, not a person or place.
        if re.search(r"\w\.\w", text) and entity_type != "ORGANIZATION":
            return False
    if entity_type == "PHONE_NUMBER":
        digits = re.sub(r"\D", "", text)
        if re.fullmatch(r"\d{1,4}[./\-]\d{1,2}[./\-]\d{1,4}", text.strip()) or not 7 <= len(digits) <= 15:
            return False
    if entity_type == "URL":
        return not re.search(r"localhost|127\.0\.0\.1|example\.(?:com|org|net)", text)
    return True


class Detector:
    def __init__(self, *, models: dict[str, str] | None = None, threshold: float = 0.45, english_threshold: float = 0.55,
                 chunk_size: int = 8000, overlap: int = 200, extra_entities: list[str] | None = None):
        self.threshold = threshold
        self.english_threshold = english_threshold
        self.chunk_size = chunk_size
        self.overlap = overlap
        models = models or {"de": os.environ.get("PII_VAULT_MODEL_DE", "de_core_news_lg"),
                            "en": os.environ.get("PII_VAULT_MODEL_EN", "en_core_web_lg")}
        extra = extra_entities if extra_entities is not None else [
            e.strip().upper() for e in os.environ.get("PII_VAULT_EXTRA_ENTITIES", "").split(",") if e.strip()]
        self.pattern_entities = PATTERN_ENTITIES + [e for e in extra if e in OPTIONAL_ENTITIES]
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
        self.languages = list(models)
        self.nlp_engine = nlp_engine

    # ---- one chunk --------------------------------------------------------------

    def _patterns(self, chunk: str) -> list[RecognizerResult]:
        results = []
        lowered = chunk.lower()
        for recognizer in self.patterns:
            entities = [e for e in recognizer.supported_entities if e in self.pattern_entities]
            if not entities:
                continue
            for result in recognizer.analyze(chunk, entities, None) or []:
                words = CONTEXT.get(result.entity_type)
                if words and result.score < self.threshold + 0.2:
                    window = CONTEXT_WINDOW.get(result.entity_type, DEFAULT_WINDOW)
                    before = lowered[max(0, result.start - window):result.start]
                    if any(word in before for word in words):
                        result.score = min(1.0, result.score + CONTEXT_BOOST)
                if result.score >= (0.4 if result.entity_type == "PHONE_NUMBER" else self.threshold):
                    results.append(result)
        return results

    def _ner(self, chunk: str) -> list[RecognizerResult]:
        """Names from spaCy, kept only when they are made of proper nouns: the German model
        otherwise tags ordinary nouns, verbs at the start of a sentence and English words."""
        results = []
        for index, lang in enumerate(self.languages):
            score = 0.85 if index == 0 else 0.8
            doc = self.nlp_engine.process_text(chunk, lang).tokens
            for ent in doc.ents:
                entity_type = LABELS.get(ent.label_)
                if not entity_type:
                    continue
                # The language of the line around the name decides, not spaCy's sentence: a German
                # request wrapped in English boilerplate is still German where the name stands.
                line_start = chunk.rfind("\n", 0, ent.start_char) + 1
                line_end = chunk.find("\n", ent.end_char)
                line = chunk[max(line_start, ent.start_char - 160):min(len(chunk) if line_end < 0 else line_end, ent.end_char + 160)]
                if self._language(line) != lang or ent.text.lower() in GREETINGS:
                    continue
                tokens = [t for t in ent if not t.is_punct and not t.is_space]
                proper = [t for t in tokens if t.pos_ == "PROPN"]
                if not proper or any(t.pos_ in ("VERB", "AUX", "PRON", "ADV", "SCONJ", "CCONJ", "INTJ") for t in tokens):
                    continue
                if entity_type != "ORGANIZATION" and any(t.pos_ in ("NOUN", "ADJ") for t in tokens):
                    continue
                if entity_type == "LOCATION" and len(tokens) > 3:
                    continue
                start, end = ent.start_char, ent.end_char
                # "Key: …", "Log timestamp: …": a label in front of a value, not a name.
                if chunk[end:end + 1] == ":" or ent.text.lower() in LABEL_WORDS:
                    continue
                if entity_type == "ORGANIZATION":
                    # The tokenizer cuts "Ges.m.b.H." apart; take the legal form back in.
                    tail = re.match(r"(?:\.?\s?(?:[mbHh]\.?){1,3}|[\s,]+" + LEGAL_FORM + r")(?!\w)", chunk[end:end + 24])
                    if tail:
                        end += tail.end()
                results.append(RecognizerResult(entity_type, start, end, score, recognition_metadata={"ner": True}))
        return results

    def _language(self, sentence: str) -> str:
        """Which model may speak about this sentence: the other one sees names everywhere."""
        words = re.findall(r"[a-zäöüß]+", sentence.lower())
        german = sum(1 for w in words if w in GERMAN_WORDS) + sum(1 for w in words if re.search(r"[äöüß]", w))
        english = sum(1 for w in words if w in ENGLISH_WORDS)
        if "en" in self.languages and english > german:
            return "en"
        return self.languages[0]

    @staticmethod
    def _without_overlaps(results: list[RecognizerResult]) -> list[RecognizerResult]:
        # A pattern beats NER on the same span; otherwise the surer and longer match wins.
        rank = lambda r: (r.recognition_metadata is not None and r.recognition_metadata.get("ner") is not True, r.score, r.end - r.start)
        kept: list[RecognizerResult] = []
        for result in sorted(results, key=rank, reverse=True):
            if all(result.end <= other.start or result.start >= other.end for other in kept):
                kept.append(result)
        return sorted(kept, key=lambda r: r.start)

    def analyze(self, text: str, mode: str) -> list[Finding]:
        view = nz.detection_view(text)
        findings: list[Finding] = []
        seen: set[tuple[str, str]] = set()
        step = self.chunk_size - self.overlap
        for offset in range(0, max(1, len(view)), step):
            chunk = view[offset:offset + self.chunk_size]
            if not chunk.strip():
                continue
            results = self._patterns(chunk)
            if mode == "full":
                results += self._ner(chunk)
            for result in self._without_overlaps(results):
                snippet = chunk[result.start:result.end].strip(" \t\n,;:")
                if not snippet or not _plausible(result.entity_type, snippet) or nz.is_noise(snippet, result.entity_type):
                    continue
                key = (result.entity_type, nz.decision_key(snippet, result.entity_type))
                if key in seen:
                    continue
                seen.add(key)
                context = chunk[max(0, result.start - 40):result.end + 40].replace("\n", " ")
                findings.append(Finding(result.entity_type, snippet, float(result.score), context))
        return findings
