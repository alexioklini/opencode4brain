"""Normalisation helpers: everything that decides whether two spellings are the same value.

No Presidio or spaCy in here, so the vault logic can be tested without the models.
"""
from __future__ import annotations

import contextlib
import html
import functools
import os
import re
import threading
import unicodedata

import cologne_phonetics
import jellyfish
import phonenumbers


def _latin_class(category: str) -> str:
    """The letters of one case in Latin-1, Latin Extended-A/B and Latin Extended Additional, as
    the inside of a character class with ranges (»á«, »ř«, »Đ«, »Ø«, »ő«, »ệ« …)."""
    chars = [cp for block in ((0xC0, 0x250), (0x1E00, 0x1F00)) for cp in range(*block)
             if unicodedata.category(chr(cp)) == category]
    parts, i = [], 0
    while i < len(chars):
        j = i
        while j + 1 < len(chars) and chars[j + 1] == chars[j] + 1:
            j += 1
        parts.append(chr(chars[i]) if i == j else chr(chars[i]) + "-" + chr(chars[j]))
        i = j + 1
    return "".join(parts)


# Letters of names (since 1.11.1): not only the German ones. »Schubertová«, »Đorđević«, »Øster«
# stand whole in a finding; before, a pattern stopped at the first letter outside [a-zäöüßé].
# MARKS: combining marks (»a« + U+0301 is »á« written in two characters, as macOS often sends
# it); they belong to the letter in front of them and never end a word.
UPPER = "A-Z" + _latin_class("Lu")
LOWER = "a-z" + _latin_class("Ll")
MARKS = "\u0300-\u036f\u1ab0-\u1aff\u1dc0-\u1dff\u20d0-\u20ff\ufe20-\ufe2f"
MARK_RE = re.compile("[" + MARKS + "]")


def is_mark(ch: str) -> bool:
    """A combining mark: part of the letter in front of it."""
    return bool(ch) and unicodedata.category(ch) in ("Mn", "Mc", "Me")


def nfc(text: str) -> str:
    """The text with its letters composed (»a« + U+0301 → »á«); unchanged where it already is."""
    return text if unicodedata.is_normalized("NFC", text) else unicodedata.normalize("NFC", text)


# Which types are found and masked (1.9.0; set in the web GUI since 1.10.0, stored in the vault):
#   on       found and masked everywhere
#   columns  found only as a table column (»Firma«, »Lieferant«), never in free text
#   off      neither found nor masked
# The environment gives the starting values, as long as the administration has stored none for a
# type: PII_VAULT_OFF_ENTITIES (default LOCATION), PII_VAULT_COLUMN_ONLY_ENTITIES (default
# ORGANIZATION), PII_VAULT_EXTRA_ENTITIES for the optional types (URL, IP_ADDRESS: off unless named).
# Stored values are kept either way; switched on again, they are found and masked as before.
TYPES = (
    "PERSON", "ORGANIZATION", "LOCATION", "STREET_ADDRESS", "EMAIL_ADDRESS", "PHONE_NUMBER", "DATE_OF_BIRTH",
    "IBAN_CODE", "BIC_CODE", "CREDIT_CARD", "AT_SVNR", "AT_DE_UID", "AT_DE_COMPANY_REG", "AT_DE_TAX_ID",
    "PASSPORT_ID", "CUSTOMER_ID", "ISIN", "API_KEY", "DB_URI", "URL", "IP_ADDRESS",
)
# Types that a table column can carry by its header (structured.HINTS): »nur in Tabellenspalten« is offered for them.
COLUMN_TYPES = frozenset({"PERSON", "ORGANIZATION", "LOCATION", "STREET_ADDRESS", "DATE_OF_BIRTH"})
# Rarely personal, flooding every web page and log: off unless switched on.
OPTIONAL_TYPES = frozenset({"URL", "IP_ADDRESS"})
STATES = ("on", "columns", "off")


def _env_types(name: str, default: str) -> frozenset:
    raw = os.environ.get(name)
    return frozenset(part.strip().upper() for part in (default if raw is None else raw).split(",") if part.strip())


# The state of this process. OFF_ENTITIES: types of the standard set switched off;
# COLUMN_ONLY_ENTITIES: found only as a table column; OPTIONAL_ON: optional types switched on.
OFF_ENTITIES = _env_types("PII_VAULT_OFF_ENTITIES", "LOCATION")
COLUMN_ONLY_ENTITIES = _env_types("PII_VAULT_COLUMN_ONLY_ENTITIES", "ORGANIZATION") - OFF_ENTITIES
OPTIONAL_ON = _env_types("PII_VAULT_EXTRA_ENTITIES", "") & OPTIONAL_TYPES - OFF_ENTITIES

# A detection process works on what the main process sends along with each piece (workers.py):
# held per thread while that piece is searched, so two pieces of different settings never mix.
_local = threading.local()


def current() -> tuple:
    """The settings in force for this thread, as plain sorted tuples (they travel to the workers)."""
    held = getattr(_local, "types", None)
    if held is not None:
        return held
    return (tuple(sorted(OFF_ENTITIES)), tuple(sorted(COLUMN_ONLY_ENTITIES - OFF_ENTITIES)),
            tuple(sorted(OPTIONAL_ON - OFF_ENTITIES)))


@contextlib.contextmanager
def using(types):
    """Works with `types` (from current()) in this thread; None: with the settings of the process."""
    before = getattr(_local, "types", None)
    _local.types = tuple(tuple(part) for part in types) if types is not None else None
    try:
        yield
    finally:
        _local.types = before


def type_off(entity_type: str) -> bool:
    """Not found and not masked anywhere."""
    off, _, optional_on = current()
    return entity_type in off or (entity_type in OPTIONAL_TYPES and entity_type not in optional_on)


def column_only(entity_type: str) -> bool:
    """Found only as a table column."""
    off, columns, _ = current()
    return entity_type in columns and entity_type not in off


def free_text_off(entity_type: str) -> bool:
    """Not found in free text: off, or found only as a table column."""
    return type_off(entity_type) or column_only(entity_type)


def tag_of(types) -> str:
    """What the remembered findings of a piece depend on besides the rules; "" for the old behaviour
    (everything on, the optional types off). Unchanged from 1.9.0 for the same settings."""
    off, columns, optional_on = types
    if not off and not columns and not optional_on:
        return ""
    return ("|off=" + ",".join(sorted(off)) + "|col=" + ",".join(sorted(set(columns) - set(off)))
            + ("|opt=" + ",".join(sorted(optional_on)) if optional_on else ""))


def types_tag() -> str:
    return tag_of(current())


def state_of(entity_type: str) -> str:
    return "off" if type_off(entity_type) else "columns" if column_only(entity_type) else "on"


def states() -> dict[str, str]:
    """Every type the service knows, with its state: on | columns | off."""
    return {entity_type: state_of(entity_type) for entity_type in TYPES}


def allowed(entity_type: str) -> tuple[str, ...]:
    """The states a type can be set to."""
    if entity_type not in TYPES:
        return ()
    return STATES if entity_type in COLUMN_TYPES else ("on", "off")


def apply(changes: dict[str, str]) -> dict[str, str]:
    """Sets the state of some types for this process (from the vault's table, or an
    administrator's change). The others stay as they are. Returns the states afterwards."""
    global OFF_ENTITIES, COLUMN_ONLY_ENTITIES, OPTIONAL_ON
    off, columns, optional_on = set(OFF_ENTITIES), set(COLUMN_ONLY_ENTITIES), set(OPTIONAL_ON)
    for entity_type, state in changes.items():
        if state not in allowed(entity_type):
            continue
        off.discard(entity_type)
        columns.discard(entity_type)
        optional_on.discard(entity_type)
        if entity_type in OPTIONAL_TYPES:
            if state == "on":
                optional_on.add(entity_type)
        elif state == "off":
            off.add(entity_type)
        elif state == "columns":
            columns.add(entity_type)
    OFF_ENTITIES, COLUMN_ONLY_ENTITIES, OPTIONAL_ON = frozenset(off), frozenset(columns - off), frozenset(optional_on)
    return states()


def off_standard() -> list[str]:
    """`off` of /health: the types of the standard set switched off (the optional ones are off
    unless switched on, as ever; `states` names them)."""
    return sorted(t for t in TYPES if t not in OPTIONAL_TYPES and type_off(t))


def column_only_list() -> list[str]:
    return sorted(t for t in TYPES if column_only(t))


TOKEN_RE = re.compile(r"\[\[([A-Z][A-Z_]*?)_(\d+)(?:v(\d+))?\]\]")

# Types whose values are codes: spaces, dashes, slashes and dots do not matter.
CODE_TYPES = frozenset({
    "IBAN_CODE", "AT_SVNR", "AT_DE_UID", "AT_DE_COMPANY_REG", "AT_DE_TAX_ID",
    "CREDIT_CARD", "BIC_CODE", "PASSPORT_ID", "ISIN",
})

NAME_PARTICLES = frozenset({"von", "van", "de", "der", "den", "zu", "zum", "zur", "vom", "di", "del", "la", "le"})

# Never an alias on their own, and never a finding on their own.
STOP_WORDS = frozenset({
    "der", "die", "das", "und", "für", "fuer", "mit", "von", "zu", "im", "am", "an", "auf", "bei", "aus",
    "the", "and", "for", "with", "from", "max", "mark", "may", "will", "jan", "march", "april", "august",
    "herr", "herrn", "frau", "firma", "kunde", "kundin", "rechnung", "vertrag", "team", "support",
    "sehr", "geehrte", "geehrter", "liebe", "lieber", "dear", "hallo", "danke", "bitte",
    "iban", "bic", "uid", "svnr", "key", "log", "api", "url", "pdf", "json", "xml", "sql", "http", "https", "todo",
})

TAX_POSTING_CODE_RE = re.compile(r"^(?:kz|kennzahl|steuercode|ust|mwst)\.?\s*\d{1,3}\s*%?$", re.IGNORECASE)

_DEGREE = (
    r"(?:ba|ma|bsc|msc|mba|llm|ll\.m\.|phd|ph\.d\.|md|m\.d\.|b\.a\.|m\.a\.|b\.sc\.|m\.sc\.|"
    r"bakk\.?(?:\s*techn\.?)?|mmag\.?|ddr\.?)"
)
_TITLE = (
    r"(?:"
    r"(?:sehr\s+geehrte(?:r|s)?|liebe(?:r|s)?|dear|hallo|to)|"
    r"(?:herrn?|frau|fr\.|hr\.|mr\.?|mrs\.?|ms\.?|miss|mx\.?|sir|madam)|"
    r"(?:(?:univ\.?\s*-?\s*)?(?:ao\.?\s*)?(?:prof\.?|professor(?:in)?))|"
    r"(?:priv\.?\s*-?\s*doz\.?|pd|doz\.?)|"
    r"(?:(?:d{1,3}r\.?|doktor|doctor)(?:\s+(?:med\.?|iur\.?|phil\.?|techn\.?|rer\.?\s*(?:nat|pol|soc|oec)\.?(?:\s*oec\.?)?|"
    r"mont\.?|vet\.?|dent\.?|univ\.?|h\.?\s*c\.?))*)|"
    r"(?:(?:mag\.?|magister|magistra)(?:\s*\(fh\))?(?:\s+(?:iur\.?|phil\.?|pharm\.?|arch\.?|rer\.?\s*(?:nat|soc)\.?(?:\s*oec\.?)?))*)|"
    r"(?:(?:dipl\.?\s*-?\s*(?:ing\.?|kfm\.?|kffr\.?|bw\.?|vw\.?|psych\.?|p[äa]d\.?|inf\.?)|di)(?:\s*\(fh\))?)|"
    r"(?:ing\.?|hofrat|kommerzialrat|komm\.?\s*-?\s*r\.?|okr|or)|"
    + _DEGREE +
    r")"
)
LEADING_TITLES_RE = re.compile(r"^(?:" + _TITLE + r"[\s,]+)+", re.IGNORECASE)
TRAILING_TITLES_RE = re.compile(r"(?:,?\s+(?:" + _DEGREE + r"|esq\.?|jr\.?|sr\.?))+\s*$", re.IGNORECASE)

ORG_LEGAL_SUFFIX_RE = re.compile(
    r"(?:,?\s+(?:"
    r"ges\.?\s*m\.?\s*b\.?\s*h\.?(?:\s*(?:&|und)\s*co\.?\s*k\.?g\.?)?|"
    r"gesellschaft\s+m\.?\s*b\.?\s*h\.?|"
    r"gmbh(?:\s*(?:&|und)\s*co\.?\s*(?:kg|ohg|kgaa))?|"
    r"ag|kg|og|ohg|kgaa|se|e\.?\s*u\.?|e\.?\s*v\.?|gbr|ug(?:\s*\(haftungsbeschr[äa]nkt\))?|"
    r"ltd\.?|limited|inc\.?|corp\.?|llc|plc|s\.?\s*a\.?|b\.?\s*v\.?|s\.?\s*r\.?\s*l\.?"
    r"))\s*$",
    re.IGNORECASE,
)


def fold_german(text: str) -> str:
    """Lower case, umlauts spelled out: Müller and Mueller compare equal."""
    return (text.lower().replace("ä", "ae").replace("ö", "oe").replace("ü", "ue").replace("ß", "ss"))


def collapse_space(text: str) -> str:
    """Runs of whitespace and soft hyphens become one space. Called for every value of every
    table cell: split and join do the same as the pattern `[\\s\\u00ad]+` several times faster."""
    return " ".join(text.replace("\u00ad", " ").split())


def strip_titles(raw: str) -> str:
    """'Sehr geehrter Herr Univ.-Prof. Dr. med. Anna Berger, MSc' -> 'Anna Berger'."""
    text = collapse_space(raw)
    text = LEADING_TITLES_RE.sub("", text).strip(" ,.-")
    text = TRAILING_TITLES_RE.sub("", text).strip(" ,.-")
    return text


def name_parts(raw: str) -> tuple[str, str, str]:
    """(first initial, first name, last name), folded, titles removed."""
    parts = [fold_german(p.strip(".,")) for p in strip_titles(raw).split() if p.strip(".,")]
    if not parts:
        return ("", "", "")
    if len(parts) == 1:
        return ("", "", parts[0])
    if len(parts) >= 3 and parts[-2] in NAME_PARTICLES:
        return (parts[0][0], parts[0], f"{parts[-2]} {parts[-1]}")
    return (parts[0][0], parts[0], parts[-1])


def phonetic_code(word: str) -> str:
    """Kölner Phonetik plus Metaphone, so German and English spellings both match."""
    folded = fold_german(word)
    german = "".join(code for _, code in cologne_phonetics.encode(folded) if code)
    return f"{german}:{jellyfish.metaphone(folded)}"


def sound_spelling(word: str) -> str:
    """Spelling habits levelled out: Maier/Mayer/Meyer, Schmidt/Schmitt, Philipp/Filip."""
    text = fold_german(word)
    for old, new in (("ey", "ai"), ("ay", "ai"), ("ei", "ai"), ("y", "i"), ("ph", "f"), ("th", "t"), ("dt", "t"),
                     ("ck", "k"), ("tz", "z"), ("ie", "i")):
        text = text.replace(old, new)
    return re.sub(r"(.)\1+", r"\1", text)


def org_core(raw: str) -> str:
    """'ACME Ges.m.b.H. & Co KG' -> 'acme'."""
    core = collapse_space(raw)
    while True:
        stripped = ORG_LEGAL_SUFFIX_RE.sub("", core).strip(" ,.-")
        if stripped == core or not stripped:
            break
        core = stripped
    return fold_german(core)


# What may follow a house number and still belongs to it: door, stair, floor ("42/3", "42/3-5",
# "42, Stg. 2, Top 3", "42 Tür 7").
_HOUSE_EXTRA = r"(?:[\s,]*(?:[/\-]\s*\d+[a-z]?|/?\s*(?:stg|stiege|top|tuer|tür|stock|og)\.?\s*\d+[a-z]?))*"
_STREET_TYPES = ("strasse", "gasse", "platz")


def street_key(raw: str) -> str:
    """One key for every spelling of an address, down to the building.

    'Mariahilfer Str. 42 / 3', 'Mariahilfer-Straße 42, Stg. 2, Top 3' and 'Mariahilferstrasse 42'
    are the same address; door, stair and floor are spellings of it, another house number is
    another address. 'A-1070 Wien' and '1070 Wien' are the same too."""
    s = fold_german(collapse_space(raw))
    s = re.sub(r"str\.?(?=\s*\d|\s*$)", "strasse", s)
    s = re.sub(r"(?<=[a-z])str\b", "strasse", s)
    s = re.sub(r"[\s\-]+strasse", "strasse", s)
    # Postal code with or without the country in front.
    s = re.sub(r"^(?:a|d|ch)\s*-?\s*(?=\d{4,5}\b)", "", s)
    if not re.match(r"\d{4,5}\b", s):
        s = re.sub(r"(?<=[a-z.])\s*(\d+[a-z]?)" + _HOUSE_EXTRA + r"$", r" \1", s)
    s = re.sub(r"(?<=[a-z]{3})g\.(?=\s*\d)", "gasse", s)
    s = re.sub(r"(?<=[a-z]{3})pl\.(?=\s*\d)", "platz", s)
    return re.sub(r"\s+", " ", s).strip()


def _prefixes(word: str) -> str:
    """Regex for `word` written out."""
    out = re.escape(word)
    for folded, umlaut in (("ae", "ä"), ("oe", "ö"), ("ue", "ü"), ("ss", "ß")):
        out = out.replace(folded, f"(?:{folded}|{umlaut})")
    return out


def street_regex(key: str) -> str:
    """Matches every spelling street_key() maps to `key`, in any case, across line breaks.
    A word of the street name may be abbreviated with a full stop ("Mhf. Str. 42"); whether
    the abbreviation fits the word is checked afterwards (street_abbreviations_fit)."""
    parts = []
    for token in re.split(r"(strasse|gasse|platz|\s+|[/\-])", key):
        if not token:
            continue
        if token == "strasse":
            parts.append(r"[\s\-]*(?:stra(?:ß|ss)e|str\.?)")
        elif token == "gasse":
            parts.append(r"[\s\-]*(?:gasse|g\.)")
        elif token == "platz":
            parts.append(r"[\s\-]*(?:platz|pl\.)")
        elif token.isspace():
            parts.append(r"[\s\-]+")
        elif token in "/-":
            parts.append(r"\s*" + re.escape(token) + r"\s*")
        elif token.isalpha() and len(token) >= 5:
            parts.append("(?:" + _prefixes(token) + "|" + re.escape(token[0]) + r"[a-zäöüß]{1,9}\.)")
        else:
            parts.append(_prefixes(token))
    if re.match(r"\d{4,5} ", key):
        return r"(?i:(?<![\w/\-])(?:(?:a|d|ch)\s*-?\s*)?" + "".join(parts) + r"(?!\w))"
    return r"(?i:(?<![\w/\-])" + "".join(parts) + _HOUSE_EXTRA + r"(?!\w))"


def street_abbreviations_fit(matched: str, key: str) -> bool:
    """True when every abbreviated word in `matched` can stand for the word of the address:
    same first letter, its letters in the same order ("Mhf." for "Mariahilfer")."""
    words = [t for t in re.split(r"(?:strasse|gasse|platz|\s+|[/\-]|\d+[a-z]?)", key) if t.isalpha()]
    name = fold_german(matched).split(next(iter(re.findall(r"\d", matched)), "\0"))[0]
    tokens = re.findall(r"[a-z]+\.?", name)
    for word, token in zip(words, tokens):
        if not token.endswith(".") or token.rstrip(".").startswith(word):
            continue
        short = token.rstrip(".")
        letters = iter(word)
        if len(short) < 2 or short[0] != word[0] or not all(letter in letters for letter in short):
            return False
    return True


@functools.lru_cache(maxsize=100_000)
def canonical_phone(raw: str, default_region: str = "AT") -> tuple[str, str]:
    """Any spelling -> (E.164, national significant digits)."""
    text = collapse_space(raw)
    # "+43 (0) 664", "+43 -0664", "0043/0664": the trunk zero after a country code is noise.
    cleaned = re.sub(r"^((?:\+|00)\d{1,3})[\s\-/.]*\(?\s*0\s*\)?[\s\-/.]*", r"\1 ", text)
    if cleaned.startswith("00"):
        cleaned = "+" + cleaned[2:]
    try:
        parsed = phonenumbers.parse(cleaned, default_region)
        if phonenumbers.is_possible_number(parsed):
            return (phonenumbers.format_number(parsed, phonenumbers.PhoneNumberFormat.E164),
                    str(parsed.national_number))
    except phonenumbers.NumberParseException:
        pass
    digits = re.sub(r"\D", "", text)
    if digits.startswith("00"):
        digits = digits[2:]
    elif digits.startswith("0"):
        digits = ("43" if default_region == "AT" else "49") + digits[1:]
    return (f"+{digits}", re.sub(r"^(?:43|49|41)", "", digits))


def phone_surface(raw: str) -> str:
    """A phone number without a bracket it does not close: "(0662 123456" is the number in
    brackets of a sentence, the bracket belongs to the sentence. "(0662) 123456" stays."""
    text = raw.strip()
    while text.startswith("(") and text.count("(") > text.count(")"):
        text = text[1:].lstrip()
    while text.endswith(")") and text.count(")") > text.count("("):
        text = text[:-1].rstrip()
    return text


def phone_regex(national_digits: str) -> str:
    """Matches the number behind any country or trunk prefix and with any separators.
    A bracket only as a pair: "(0)", "(0662)"; an opening bracket in front of the number
    without its closing one belongs to the text around it (phone_surface)."""
    sep = r"[\s\-/.]*"
    prefix = r"(?:(?:\+|00)\d{1,3}[\s\-/.]*(?:\(\s*0\s*\)|0)?[\s\-/.]*|\(\s*0\s*\)[\s\-/.]*|0[\s\-/.]*)?"
    digits = [re.escape(d) for d in national_digits]
    body = sep.join(digits)
    # The area code in brackets: "(0662) 123456", "(662)123456".
    areas = [r"\(\s*0?" + sep.join(digits[:k]) + r"\s*\)" + sep + sep.join(digits[k:])
             for k in range(1, min(5, len(digits) - 4) + 1)]
    return rf"(?<![\w+])(?:{'|'.join(areas + [prefix + body])})(?!\d)"


def code_regex(compact: str) -> str:
    """A code with optional separators between its characters."""
    return r"(?<!\w)" + r"[\s\-/.]?".join(re.escape(c) for c in compact) + r"(?!\w)"


def compact_code(raw: str) -> str:
    return re.sub(r"[\s\-/().]", "", raw)


# »anna.huber [at] firma (dot) at« → »anna.huber@firma.at«: the spaces around the marks go, the marks
# become »@« and ».« (since 1.10.2). One decision and one placeholder for every spelling.
_MAIL_AT_RE = re.compile(r"(?i)\s*(?:\[\s*(?:at|ät|@)\s*\]|\(\s*(?:at|ät|@)\s*\)|<\s*(?:at|ät|@)\s*>|\{\s*(?:at|ät|@)\s*\}|"
                         r"&lt;\s*(?:at|ät|@)\s*&gt;|-(?:at|ät)-|\s+at\s+)\s*")
_MAIL_DOT_RE = re.compile(r"(?i)\s*(?:\[\s*(?:dot|punkt)\s*\]|\(\s*(?:dot|punkt)\s*\)|<\s*(?:dot|punkt)\s*>|"
                          r"\{\s*(?:dot|punkt)\s*\}|&lt;\s*(?:dot|punkt)\s*&gt;|\s+(?:dot|punkt)\s+)\s*")


def plain_mail(raw: str) -> str:
    """A mail address as programs write it, whatever marks stand for »@« and »«.«."""
    text = collapse_space(raw)
    if "@" in text and not _MAIL_AT_RE.search(text):
        return text
    return re.sub(r"\s*\.\s*", ".", _MAIL_DOT_RE.sub(".", _MAIL_AT_RE.sub("@", text, count=1)))


@functools.lru_cache(maxsize=100_000)
def decision_key(raw: str, entity_type: str) -> str:
    """The key a decision is stored under: one decision covers every spelling of a value
    (composed or not: »á« and »a« + U+0301 are one)."""
    clean = collapse_space(nfc(raw))
    if entity_type == "PHONE_NUMBER":
        return canonical_phone(clean)[0]
    if entity_type == "PERSON":
        return fold_german(strip_titles(clean)) or fold_german(clean)
    if entity_type == "ORGANIZATION":
        return org_core(clean) or fold_german(clean)
    if entity_type == "STREET_ADDRESS":
        return street_key(clean)
    if entity_type in CODE_TYPES:
        return compact_code(clean).lower()
    if entity_type == "EMAIL_ADDRESS":
        return fold_german(plain_mail(clean))
    return fold_german(clean)


# »logo@2x.png«, »icon@3x.webp«, »bundle@1.2.3.js«: names of files on web pages, not addresses
# (1.9.1, a chat of web searches). Only extensions that are no country domain (not .py, .md).
FILE_NOT_MAIL_RE = re.compile(
    r"@[^@\s]*\.(?:png|jpe?g|gif|svg|webp|avif|ico|bmp|tiff?|css|js|mjs|cjs|json|map|html?|xml|woff2?|ttf|otf|eot|"
    r"mp4|webm|mp3|wav|ogg|zip|gz|tgz|wasm|txt|csv|pdf|docx?|xlsx?|pptx?)$", re.I)


# »09. – 06.01.2027«, »02.01.–06.01.2027«, »06.01.2027«: a date or a span of dates, not a phone
# number (1.10.1, the PII dialog of a chat). A real number with dots starts with + or 00, or has no
# day.month. in it.
DATE_NOT_PHONE_RE = re.compile(r"(?<!\d)(?:0?[1-9]|[12]\d|3[01])\.\s*(?:0?[1-9]|1[0-2])\.\s*(?:\d{4}|\d{2})?(?!\d)")
DATE_SPAN_RE = re.compile(r"^\d{1,2}\.\s*(?:\d{1,2}\.\s*)?[-–—]\s*\d{1,2}\.")


def is_noise(raw: str, entity_type: str) -> bool:
    """Findings that are never worth a question: stop words, posting codes, fragments."""
    clean = collapse_space(raw)
    if len(clean) < 2 or TOKEN_RE.search(clean) or "[[" in clean or "]]" in clean:
        return True
    if entity_type == "EMAIL_ADDRESS" and FILE_NOT_MAIL_RE.search(clean):
        return True
    if entity_type == "PHONE_NUMBER" and not re.match(r"\s*(?:\+|00)", clean) and (
            DATE_NOT_PHONE_RE.search(clean) or DATE_SPAN_RE.match(clean)):
        return True
    if TAX_POSTING_CODE_RE.match(clean):
        return True
    if entity_type in ("PERSON", "ORGANIZATION", "LOCATION"):
        core = strip_titles(clean) if entity_type == "PERSON" else clean
        if len(core) < 3 or fold_german(core) in STOP_WORDS or core.lower() in STOP_WORDS:
            return True
        if not re.search(r"[A-Za-zÄÖÜäöüß]", core):
            return True
    return False


def aliases(surface: str, entity_type: str) -> list[tuple[str, bool]]:
    """Other spellings that mean the same value, as (text, ignore_case).

    The detected text itself is not in this list. Parts of a name match only as written
    (Maier, MAIER): the lower-case word could be an ordinary one.
    """
    clean = collapse_space(surface)
    out: dict[str, bool] = {}

    def add(text: str, ignore_case: bool) -> None:
        text = collapse_space(text)
        if len(text) < 3 or text.lower() in STOP_WORDS or fold_german(text) in STOP_WORDS:
            return
        if TAX_POSTING_CODE_RE.match(text):
            return
        out[text] = out.get(text, False) or ignore_case

    folded_variants = lambda text: {text, text.replace("ä", "ae").replace("ö", "oe").replace("ü", "ue")
                                    .replace("Ä", "Ae").replace("Ö", "Oe").replace("Ü", "Ue").replace("ß", "ss")}

    if entity_type == "PERSON":
        core = strip_titles(clean)
        for full in folded_variants(core):
            add(full, True)
        parts = [p.strip(".,") for p in core.split() if p.strip(".,")]
        if len(parts) >= 2:
            first = parts[0]
            last = f"{parts[-2]} {parts[-1]}" if len(parts) >= 3 and parts[-2].lower() in NAME_PARTICLES else parts[-1]
            for name in (last, first if len(first) >= 4 else ""):
                if len(name) >= 3:
                    for variant in folded_variants(name):
                        add(variant, False)
                        add(variant.upper(), False)
            # Maier, Mayer, Meier, Meyer: known as one name even where nothing is detected anew.
            sounds = {re.sub(r"(?i)(?<=[a-zäöü])(?:ai|ay|ei|ey)", swap, last) for swap in ("ai", "ay", "ei", "ey")}
            sounds |= {re.sub(r"(?i)^(?:ai|ay|ei|ey)", lambda m: swap.capitalize(), last) for swap in ("ai", "ay", "ei", "ey")}
            for variant in sorted(sounds - {last}):
                add(variant, False)
                add(f"{first[0]}. {variant}", False)
            # the usual short and long forms of the first name (vornamen.py, since 1.10.2):
            # »Alexander Klinsky« is »Alex Klinsky« and »Klinsky, Alex« too
            from .vornamen import other_forms
            for other in sorted(other_forms(first)):
                for variant in folded_variants(last):
                    add(f"{other} {variant}", True)
                    add(f"{variant}, {other}", True)
                    add(f"{variant} {other}", True)
                if len(other) >= 4:
                    add(other, False)
            for variant in folded_variants(last):
                add(f"{first[0]}. {variant}", False)
                add(f"{first[0]}.{variant}", False)
                add(f"{variant}, {first}", True)
                add(f"{variant} {first}", True)
                add(f"{variant} {first[0]}.", False)   # »Klinsky A.« (since 1.10.2)
                add(f"{variant}, {first[0]}.", False)
    elif entity_type == "ORGANIZATION":
        core = org_core(clean)
        if len(core) >= 4:
            # The brand without its legal form, as written and in the usual casings.
            written = collapse_space(clean)
            while True:
                stripped = ORG_LEGAL_SUFFIX_RE.sub("", written).strip(" ,.-")
                if stripped == written or not stripped:
                    break
                written = stripped
            for variant in folded_variants(written):
                add(variant, True)
    elif entity_type == "STREET_ADDRESS":
        key = street_key(clean)
        add(key, True)
        if "strasse" in key:
            add(key.replace("strasse", "straße"), True)
            add(re.sub(r"strasse", " str.", key), True)
            add(re.sub(r"strasse", "str.", key), True)
            add(re.sub(r"strasse", " straße", key), True)
            add(re.sub(r"strasse", " strasse", key), True)
    elif entity_type in ("EMAIL_ADDRESS", "URL", "LOCATION"):
        for variant in folded_variants(clean):
            add(variant, True)
        if entity_type == "EMAIL_ADDRESS" and plain_mail(clean) != clean:
            # the address as it is usually written is the same value (since 1.10.2)
            for variant in folded_variants(plain_mail(clean)):
                add(variant, True)
    # The same value as programs write it (since 1.7.6): JSON with \\u codes (K\\u00f6gler) and a web
    # address (Ferdinand%20Kogler, Ferdinand+Kogler, K%C3%B6gler). The search reads them decoded
    # (detection_view); without these the value was found but stayed readable in the original.
    for text, ignore_case in list(out.items()) + [(clean, True)]:
        for variant in encoded_variants(text):
            if variant != text:
                out[variant] = out.get(variant, False) or ignore_case
    out.pop(clean, None)
    return sorted(out.items())


def encoded_variants(text: str) -> set[str]:
    import json
    from urllib.parse import quote, quote_plus
    out: set[str] = set()
    if any(ord(char) > 127 for char in text):
        escaped = json.dumps(text)[1:-1]
        out |= {escaped, re.sub(r"\\u([0-9a-f]{4})", lambda m: "\\u" + m.group(1).upper(), escaped)}
    if " " in text or any(ord(char) > 127 for char in text):
        out |= {quote(text, safe="@.-_"), quote_plus(text, safe="@.-_")}
    return out


def _decoded_url_part(match: re.Match) -> str:
    from urllib.parse import unquote_plus
    # »?name=Anna%20Huber&ort=Graz« → lines »name: Anna Huber«, »ort: Graz«: the language model sees
    # no name glued to the address or between = and &
    return "\n" + match.group(2) + ": " + unquote_plus(match.group(3)) + "\n"


def _decoded_percent(match: re.Match) -> str:
    from urllib.parse import unquote
    try:
        return unquote(match.group(0), errors="strict")   # not UTF-8 (%E4 of Latin-1): left as it was
    except UnicodeDecodeError:
        return match.group(0)


# Tags of HTML and XML as they come in mails, web pages and documents, and the wrapper of opencode's
# read (<path>, <content>): only these are taken out before the search, with their attributes'
# values kept. Until 1.7.5 everything between »<« and »>« that began with a letter went – »Anna Huber
# <anna.huber@firma.at>« (the sender of every mail), »<Herrn Ferdinand Kogler>«, »IBAN <AT61 …>«,
# <input value="Ferdinand Kogler"> reached the model unmasked (found 13.12.2026).
KNOWN_TAGS = frozenset("""a abbr address area article aside audio b base bdi bdo blockquote body br button canvas caption center
cite code col colgroup data datalist dd del details dfn dialog div dl dt em embed fieldset figcaption figure font footer
form h1 h2 h3 h4 h5 h6 head header hr html i iframe img input ins kbd label legend li link main map mark meta meter nav
noscript object ol optgroup option output p param picture pre progress q rp rt ruby s samp script section select small
source span strike strong style sub summary sup table tbody td template textarea tfoot th thead time title tr track tt u
ul var video wbr svg path g rect circle line polyline polygon text tspan defs use symbol xml o:p v:shape w:p w:r w:t
content file entries type system-reminder""".split())
TAG_RE = re.compile(r"<(/?)([A-Za-z][\w:.\-]*)([^<>\n]{0,400}?)(/?)>")
ATTRIBUTE_VALUE_RE = re.compile(r"""=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>=`]+))""")
# <anna.huber@firma.at>, <https://…>, <mailto:…>: an address in angle brackets
BRACKETED_ADDRESS_RE = re.compile(r"(?:mailto:)?[^\s@<>\"']+@[^\s<>\"']+|(?:https?|ftp)://\S+|mailto:\S+")


def _untag(match: re.Match, closed: frozenset[str] = frozenset()) -> str:
    """A tag the search should not see: a known one becomes a break with its attributes' values;
    an address in angle brackets stays without the brackets; anything else in angle brackets is
    text like any other and stays as it was."""
    name, rest = match.group(2), match.group(3)
    # »anna.huber <at> firma <dot> at«: part of a mail address, not a tag (since 1.10.2)
    if not match.group(1) and not rest.strip() and name.lower() in ("at", "ät", "dot", "punkt"):
        return match.group(0)
    inner = match.group(0)[1:-1]
    if BRACKETED_ADDRESS_RE.fullmatch(inner.strip()):
        return " " + inner.strip() + " "
    if rest and not rest[:1].isspace():
        return match.group(0)
    # <kunde>, </name>, <Vorname>…</Vorname>: a bare tag of some XML is a tag too; »<Kogler>«
    # (a capital and no closing tag) and »<Anna Huber, Tel. …>« are text
    if name.lower() not in KNOWN_TAGS and (rest.strip() or name[:1].isupper() and not match.group(1)
                                           and name not in closed):
        return match.group(0)
    values = [next(v for v in groups if v) for groups in ATTRIBUTE_VALUE_RE.findall(rest) if any(groups)]
    return "\n" + " ".join(values) + "\n" if values else "\n"


SURROGATE_RE = re.compile("[\ud800-\udbff][\udc00-\udfff]|[\ud800-\udfff]")


def _whole_pairs(text: str) -> str:
    """Halves of a character (UTF-16 surrogates) joined; a half alone becomes U+FFFD."""
    def join(match: re.Match) -> str:
        pair = match.group(0)
        if len(pair) == 2:
            return chr(0x10000 + ((ord(pair[0]) - 0xD800) << 10) + (ord(pair[1]) - 0xDC00))
        return "\ufffd"
    return SURROGATE_RE.sub(join, text) if SURROGATE_RE.search(text) else text


def detection_view(raw: str) -> str:
    """A cleaned copy for the detectors: entities decoded, tags and escapes turned into breaks.

    The original text is never changed by this; values found here are masked in the
    original by a pattern that tolerates the differences.
    """
    # composed letters (since 1.11.1): »Schubertová« written as »a« + U+0301 is read like the
    # usual spelling; the vault masks it in the original either way (vault._flex)
    text = nfc(html.unescape(raw))
    text = text.replace('\\"', '"').replace("\\n", "\n").replace("\\r", "\n").replace("\\t", " ")
    # since 1.7.6: what programs encode is read decoded – \\u00f6 in JSON, %20 and + in a web address,
    # a Markdown link [Anna Huber](mailto:…) as its text and its address
    text = re.sub(r"\\u([0-9a-fA-F]{4})", lambda m: chr(int(m.group(1), 16)), text)
    # an emoji escaped as two halves (\\ud83d\\ude00, Python's json.dumps) is one character; a half
    # alone can't be read by spaCy (UnicodeEncodeError, since 1.11.1 not any more)
    text = _whole_pairs(text)
    text = re.sub(r"([?&])([\w.\-\[\]]{1,60})=([^\s&#\"'<>]+)", _decoded_url_part, text)
    text = re.sub(r"(?:%[0-9A-Fa-f]{2})+", _decoded_percent, text)
    text = re.sub(r"\[([^\[\]\n]{1,200})\]\(([^()\s]{1,500})\)", r"\1 \2", text)
    closed = frozenset(re.findall(r"</([A-Za-z][\w:.\-]*)>", text))
    text = TAG_RE.sub(lambda match: _untag(match, closed), text)
    text = re.sub(r"([A-Za-zÄÖÜäöüß])-[ \t]*\n[ \t]*([a-zäöüß])", r"\1\2", text)
    text = re.sub(r"[ \t\r\f\v\u00ad]+", " ", text)
    lines = [line.strip() for line in text.split("\n")]
    out: list[str] = []
    for line in lines:
        # A break after a long line of running text is a wrap, not a boundary.
        if (out and line and len(out[-1]) >= 60 and re.search(r"[A-Za-zÄÖÜäöüß0-9,]$", out[-1])
                and re.match(r"[A-Za-zÄÖÜäöüß0-9]", line)):
            out[-1] += " " + line
        elif line:
            out.append(line)
    return "\n".join(out)


# Markings that say a text must not leave the house. Matched as whole words, in any case,
# with a space, hyphen or line break between the words ("STRENG\nVERTRAULICH", "streng-vertraulich").
CONFIDENTIAL_MARKERS = ("streng vertraulich", "streng geheim", "strictly confidential", "top secret")


def confidential_pattern(markers) -> re.Pattern | None:
    parts = [r"[\s\-_]+".join(re.escape(word) for word in marker.split()) for marker in markers if marker.strip()]
    return re.compile(r"(?<![\w\-])(?:" + "|".join(parts) + r")(?![\w\-])", re.IGNORECASE) if parts else None


def confidential_hit(text: str, pattern: re.Pattern | None) -> dict | None:
    """The first marking in `text` with a little context, or None."""
    match = pattern.search(text) if pattern and text else None
    if not match:
        return None
    context = collapse_space(text[max(0, match.start() - 40):match.end() + 40])
    return {"marker": collapse_space(match.group(0)), "context": context}
