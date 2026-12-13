"""Tables in what a request carries: recognise them, decide one type per column, name the cells.

Recognised are CSV/TSV/semicolon- and pipe-separated text with a header row, Markdown tables,
JSON arrays of objects and JSON lines. A column gets a type from its header (German and
English) and from a sample of its values run through the detectors and the plausibility
rules below. The values of a personal column become values of the chat's vault (engine.py);
here they are only named: which cell holds which value, and what is left of the text.

The idea follows Presidio Structured; the package itself is not used.
"""
from __future__ import annotations

import bisect
import json
import hashlib
import re
from dataclasses import dataclass, field

from . import normalize as nz

MIN_ROWS = 2            # data rows below the header; fewer is not a table
MAX_COLUMNS = 200
MAX_VALUE = 200         # a longer cell is text, not a field
MAX_JSON_TRIES = 30     # failed attempts to read JSON from a line that starts with [ or {
MAX_PROSE = 20_000      # characters of free-text cells per text that are checked like text around the table
MAX_DEPTH = 40

# Types a column can get because its values say so, whatever the header says.
VALUE_TYPES = ("EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE", "CREDIT_CARD", "AT_DE_UID", "AT_SVNR",
               "AT_DE_COMPANY_REG", "AT_DE_TAX_ID", "BIC_CODE", "PASSPORT_ID", "DATE_OF_BIRTH", "ISIN")
NAME_TYPES = ("PERSON", "ORGANIZATION", "LOCATION")
VALUE_SHARE = 0.6       # share of the sample the detectors must agree on
HEADER_SHARE = 0.5      # share of the sample that must look like what the header says
NAME_SHARE = 0.8        # names found by the language model alone, without a header that says so
NAME_MIN = 5

FILLER = frozenset({"-", "--", "?", "n/a", "na", "k.a.", "k. a.", "ka", "unbekannt", "unknown", "none", "null", "nil",
                    "nn", "n.n.", "tbd", "keine", "kein", "leer", "x", "xxx"})


@dataclass(frozen=True)
class Hint:
    entity_type: str
    role: str = ""
    strong: bool = True      # False: the header alone is too vague, another personal column must stand beside it
    word: str = ""


def _hints() -> dict[str, Hint]:
    table: dict[str, Hint] = {}

    def put(words: str, entity_type: str, role: str = "", strong: bool = True) -> None:
        for word in words.split():
            table[word] = Hint(entity_type, role, strong, word)

    put("email emailadresse emailaddress mail mailadresse", "EMAIL_ADDRESS")
    put("telefon telefonnummer telefonnr tel telnr phone phonenumber mobil mobile mobiltelefon mobilnummer mobilnr handy "
        "handynummer handynr fax faxnummer festnetz rufnummer cellphone cell", "PHONE_NUMBER")
    put("iban", "IBAN_CODE")
    put("isin isinnummer isincode wertpapierkennnummer securityid", "ISIN")
    put("bic swift swiftcode bicswift", "BIC_CODE")
    put("geburtsdatum gebdatum gebdat geburtstag geboren geb dob birthdate dateofbirth birthday", "DATE_OF_BIRTH")
    put("svnr svnummer sozialversicherungsnummer versicherungsnummer", "AT_SVNR")
    put("uid uidnummer uidnr ustid ustidnr vatid vatnumber vat umsatzsteuerid", "AT_DE_UID")
    put("steuernummer steuernr stnr steuerid taxid taxnumber tin", "AT_DE_TAX_ID")
    put("firmenbuchnummer firmenbuchnr fbnr fn handelsregisternummer hrb", "AT_DE_COMPANY_REG")
    put("reisepass reisepassnummer passnummer ausweisnummer passport passportnumber", "PASSPORT_ID")
    put("kreditkarte kreditkartennummer creditcard cardnumber", "CREDIT_CARD")
    put("vorname vornamen rufname firstname givenname forename", "PERSON", "first")
    put("nachname familienname zuname lastname surname familyname", "PERSON", "last")
    put("ansprechpartner ansprechpartnerin ansprechperson kontaktperson sachbearbeiter sachbearbeiterin betreuer betreuerin "
        "kundenname vollername fullname contactperson contactname customername kontoinhaber accountholder karteninhaber "
        "patient patientin patientenname mitarbeitername employeename personname", "PERSON", "full")
    put("name kunde kundin kunden customer client kontakt contact mitarbeiter mitarbeiterin employee inhaber inhaberin owner "
        "empfaenger recipient absender sender autor autorin author person benutzer user teilnehmer teilnehmerin bearbeiter "
        "verantwortlicher mieter kaeufer", "PERSON", "full", False)
    put("firma firmenname firmenbezeichnung unternehmen company companyname organisation organization arbeitgeber employer "
        "lieferant supplier", "ORGANIZATION", "org")
    put("adresse anschrift address wohnadresse wohnanschrift lieferadresse rechnungsadresse postadresse streetaddress "
        "strasse str street", "STREET_ADDRESS", "street")
    put("hausnummer hausnr hnr housenumber houseno", "STREET_ADDRESS", "houseno", False)
    put("plz postleitzahl zip zipcode postcode postalcode", "STREET_ADDRESS", "plz", False)
    put("ort wohnort stadt city town gemeinde ortschaft", "LOCATION", "city", False)
    return table


HINTS = _hints()
# In a header next to "Kunde", "Firma", "Ort" these words say: this is a number or a label, not the name.
NOT_THE_NAME = frozenset("nr nummer no number id ids code typ type status art datum date anzahl count seit bis von".split())
# "file name", "Produktname": a name, but not of a person.
NOT_A_PERSON = frozenset("file datei host produkt product artikel item projekt project table tabelle spalte column field feld "
                         "server domain bucket repo package paket service class klasse event task job queue index db "
                         "database schema model modell branch tag key label kategorie category gruppe group team rolle "
                         "role login".split())
PRIORITY = ("EMAIL_ADDRESS", "PHONE_NUMBER", "IBAN_CODE", "ISIN", "BIC_CODE", "DATE_OF_BIRTH", "AT_SVNR", "AT_DE_UID", "AT_DE_TAX_ID",
            "AT_DE_COMPANY_REG", "PASSPORT_ID", "CREDIT_CARD", "STREET_ADDRESS", "PERSON", "ORGANIZATION", "LOCATION")


def header_hint(header: str) -> Hint | None:
    """What a column header says its values are: 'Nachname', 'E-Mail', 'phone_number', 'Geb.-Datum'."""
    spaced = re.sub(r"(?<=[a-z0-9])(?=[A-Z])", " ", header)
    words = re.findall(r"[a-z0-9]+", nz.fold_german(spaced))
    whole = "".join(words)
    if whole in HINTS:
        return HINTS[whole]
    found = [HINTS[word] for word in words if word in HINTS]
    if not found:
        return None
    if {"plz", "city"} <= {hint.role for hint in found}:
        return Hint("STREET_ADDRESS", "street", False, "plz+ort")   # "PLZ/Ort" in one column
    best = min(found, key=lambda hint: (PRIORITY.index(hint.entity_type), not hint.strong))
    if best.entity_type in NAME_TYPES or best.role in ("plz", "houseno"):
        if any(word in NOT_THE_NAME for word in words):
            return None
        if best.entity_type == "PERSON" and any(word in NOT_A_PERSON for word in words):
            return None
    return best


# ---- what a value of a type looks like ---------------------------------------------------

_NAME_WORD = re.compile(r"[^\W\d_]+(?:[-'’.][^\W\d_]+)*")
_PHONE = re.compile(r"[+(]?\d[\d\s\-/().]*\d")
_DATE = re.compile(r"(?:\d{1,2}\.\s?\d{1,2}\.\s?(?:19|20)?\d{2}|(?:19|20)\d{2}-\d{2}-\d{2}|\d{1,2}/\d{1,2}/(?:19|20)?\d{2})")
_DATE_REST = re.compile(r"(?:[T ][\d:.]+(?:Z|[+\-]\d{2}:?\d{2})?)?")
_PLZ = re.compile(r"(?:(?:A|D|CH)\s?-\s?)?\d{4,5}")
_HOUSE_NUMBER = re.compile(r"\d{1,4}\s?[a-zA-Z]?(?:\s?[/\-]\s?\d{1,4}[a-zA-Z]?){0,3}")
_PLZ_TAIL = re.compile(r"(?P<street>.*?\S)\s*[,;]?\s+(?P<town>(?:(?:A|D|CH)\s?-\s?)?\d{4,5}\s+[^\W\d_].*)")
_CODES = {
    "EMAIL_ADDRESS": re.compile(r"[^@\s<>,;]+@[^@\s<>,;]+\.[A-Za-z]{2,}"),
    "IBAN_CODE": re.compile(r"[A-Za-z]{2}\d{2}(?:[\s\-]?[A-Za-z0-9]){11,30}"),
    "BIC_CODE": re.compile(r"[A-Z]{6}[A-Z0-9]{2}(?:[A-Z0-9]{3})?"),
    "ISIN": re.compile(r"[A-Z]{2}[A-Z0-9]{9}\d"),
    "AT_SVNR": re.compile(r"\d{4}[\s\-]?\d{6}"),
    "AT_DE_UID": re.compile(r"(?:ATU\s?\d{8}|DE\s?\d{9}|[A-Z]{2}\s?[A-Z0-9]{8,12})"),
    "AT_DE_TAX_ID": re.compile(r"\d[\d\s/\-]{6,16}\d"),
    "AT_DE_COMPANY_REG": re.compile(r"(?:FN\s?)?\d{4,6}\s?[a-zA-Z]|HR[AB]\s?\d{3,7}(?:\s?[A-Z])?"),
    "PASSPORT_ID": re.compile(r"[A-Z0-9]{7,10}"),
    "CREDIT_CARD": re.compile(r"\d(?:[\s\-]?\d){12,18}"),
}

# One part of a cell that is a value: (start in the cell, end, value, looked for in other texts, case-bound).
Part = tuple[int, int, str, bool, bool]


_TOWN_WORDS = frozenset({"am", "an", "im", "in", "bei", "ob", "der", "dem", "unter", "ober", "auf", "sur", "upon"})


def _name_shaped(text: str, strict: bool, small: frozenset = nz.NAME_PARTICLES) -> bool:
    """Words made of letters; `strict`: written like a name (capitals, or particles like 'von')."""
    words = [word.strip(".") for word in re.split(r"[ ,]+", text)]
    if not 1 <= len(words) <= 5:
        return False
    capitals = 0
    for word in words:
        if not word or not _NAME_WORD.fullmatch(word):
            return False
        if word[0].isupper():
            capitals += 1
        elif strict and word.lower() not in small:
            return False
    return capitals > 0 or not strict


def _whole(value: str, searchable: bool = True, bound: bool = False) -> list[Part]:
    return [(0, len(value), nz.collapse_space(value), searchable, bound)]


def value_parts(entity_type: str, role: str, value: str, strict: bool = False) -> list[Part] | None:
    """The personal value(s) in one cell of a column of this type, or None when the cell holds
    something else ("k.A.", a customer number in a name column). Titles are not part of a name;
    an address with postal code and town is two values, as everywhere else."""
    if not value or len(value) > MAX_VALUE or "[[" in value or "]]" in value or value.lower() in FILLER:
        return None
    if not value.isprintable():
        return None   # line breaks, control characters, half a surrogate pair: text or damage, not a field
    if entity_type == "PERSON":
        core = nz.strip_titles(value)
        if not core or not _name_shaped(core, strict):
            return None
        at = value.find(core)
        noise = nz.is_noise(core, "PERSON")
        # A lone name is looked for as written, not in lower case: Koch, Klein and Wolf are words too.
        return [(at, at + len(core) if at >= 0 else -1, core, not noise, " " not in core and not noise)]
    if entity_type == "ORGANIZATION":
        if len(re.findall(r"[^\W\d_]", value)) < 2 or nz.is_noise(value, "ORGANIZATION"):
            return None
        return _whole(value)
    if entity_type == "LOCATION":
        if not _name_shaped(value, strict, _TOWN_WORDS) or nz.is_noise(value, "LOCATION"):
            return None
        return _whole(value)
    if entity_type == "STREET_ADDRESS":
        if role == "plz":
            return _whole(value, False) if _PLZ.fullmatch(value) else None
        if role == "houseno":
            return _whole(value, False) if _HOUSE_NUMBER.fullmatch(value) else None
        if not re.search(r"[^\W\d_]{3}", value):
            return None
        tail = _PLZ_TAIL.fullmatch(value)
        pieces = [(tail.start("street"), tail.end("street")), (tail.start("town"), tail.end("town"))] if tail else [(0, len(value))]
        # Without a house number a street name is masked in its cell only: "Hauptstraße" is in every town.
        return [(start, end, nz.collapse_space(value[start:end]), bool(re.search(r"\d", value[start:end])), False)
                for start, end in pieces]
    if entity_type == "PHONE_NUMBER":
        digits = re.sub(r"\D", "", value)
        if not _PHONE.fullmatch(value) or not 7 <= len(digits) <= 15 or re.fullmatch(r"\d{1,4}[./\-]\d{1,2}[./\-]\d{1,4}", value):
            return None
        return _whole(value)
    if entity_type == "DATE_OF_BIRTH":
        date = _DATE.match(value)
        if not date or not _DATE_REST.fullmatch(value, date.end()):
            return None
        return [(0, date.end(), value[:date.end()], True, False)]
    pattern = _CODES.get(entity_type)
    if pattern is None or not pattern.fullmatch(value):
        return None
    if entity_type == "AT_DE_TAX_ID" and len(re.sub(r"\D", "", value)) < 8:
        return None
    return _whole(value)


# ---- reading tables ------------------------------------------------------------------------

# A cell: (start in the text, end, value, the text between start and end is the value itself, index
# of the JSON string or -1).
Cell = tuple[int, int, str, bool, int]


@dataclass
class Table:
    fmt: str                               # csv | tsv | markdown | json | jsonl
    headers: list[str]                     # as shown: "Nachname", "adresse.ort"
    names: list[str]                       # what is read for the type: the header, the bare key
    rows: list[list[Cell | None]]
    start: int                             # the region of the text the table takes
    end: int


# Line numbers in front of each line, as file readers print them: "12: …", "00012| …", "    12\t…".
_NUMBERED = re.compile(r"(?:(\d{1,7}):(?: |$)|(\d{5})\| ?| {1,7}(\d{1,7})\t)")
_SEPARATOR = re.compile(r"\s*\|?\s*:?-{2,}:?\s*(?:[|+]\s*:?-{2,}:?\s*)*\|?\s*")
_LABEL = re.compile(r"[_#]?[^\W\d_][\w .\-/#%&()§€$]*")
# A cell that is nothing but a short number (an id, an amount) between separators that no pattern
# reaches across cannot be personal data, alone or as part of something: it is not checked.
_PLAIN_NUMBER = re.compile(r"-?\d{1,6}(?:[.,]\d{1,3})?")
_DELIMITERS = ("\t", ";", "|", ",")
_FORMAT = {"\t": "tsv", ";": "csv", ",": "csv", "|": "markdown"}


def _lines(text: str) -> list[tuple[int, int, int]]:
    """(start of the line, start of its content behind a line number, end) for every line.
    A number counts as a line number when the line before or after carries the next one."""
    raw: list[tuple[int, int]] = []
    position = 0
    for line in text.split("\n"):
        end = position + len(line)
        raw.append((position, end - 1 if line.endswith("\r") else end))
        position = end + 1
    numbers: list[tuple[int, int] | None] = []
    for start, end in raw:
        match = _NUMBERED.match(text, start, end)
        numbers.append((int(match.group(match.lastindex)), match.end()) if match else None)
    lines = []
    for index, (start, end) in enumerate(raw):
        number = numbers[index]
        before = numbers[index - 1] if index else None
        after = numbers[index + 1] if index + 1 < len(raw) else None
        counted = number and ((before and before[0] == number[0] - 1) or (after and after[0] == number[0] + 1))
        lines.append((start, number[1] if counted else start, end))
    return lines


def _split(text: str, start: int, end: int, delimiter: str) -> list[Cell] | None:
    """The cells of one line, with where each value stands. None when the line is not well formed."""
    cells: list[Cell] = []
    if delimiter == "|":
        while start < end and text[start] in " \t":
            start += 1
        while end > start and text[end - 1] in " \t":
            end -= 1
        if text.startswith("|", start):
            start += 1
        if end > start and text[end - 1] == "|" and text[end - 2:end - 1] != "\\":
            end -= 1
    position = start
    while True:
        left = position
        while left < end and text[left] in " \t" and text[left] != delimiter:
            left += 1
        if delimiter != "|" and text.startswith('"', left):
            close = left + 1
            while True:
                close = text.find('"', close, end)
                if close < 0:
                    return None
                if text.startswith('""', close):
                    close += 2
                    continue
                break
            raw = text[left + 1:close]
            value = raw.replace('""', '"')
            inner = len(raw) - len(raw.lstrip())
            stripped = value.strip()
            cells.append((left + 1 + inner, left + 1 + inner + len(raw.strip()), stripped, raw.strip() == stripped, -1))
            position = close + 1
            while position < end and text[position] in " \t" and text[position] != delimiter:
                position += 1
            if position >= end:
                return cells
            if text[position] != delimiter:
                return None
            position += 1
            continue
        stop = text.find(delimiter, left, end)
        while delimiter == "|" and stop > 0 and text[stop - 1] == "\\":
            stop = text.find(delimiter, stop + 1, end)
        right = end if stop < 0 else stop
        while right > left and text[right - 1] in " \t":
            right -= 1
        cells.append((left, right, text[left:right], True, -1))
        if stop < 0:
            return cells
        position = stop + 1


def _is_header(cells: list[Cell]) -> bool:
    """Short labels, no two alike, none of them a number or a sentence."""
    names = [cell[2].strip("\"'*`") for cell in cells]
    filled = [name for name in names if name]
    if len(filled) < 2 or len(filled) < len(names) - 1 or len({name.lower() for name in filled}) != len(filled):
        return False
    for name in filled:
        if len(name) > 40 or len(name.split()) > 3 or not _LABEL.fullmatch(name) or name.count("(") != name.count(")"):
            return False
    return True


def _delimited(text: str, lines: list[tuple[int, int, int]], index: int) -> tuple[Table, int] | None:
    """A table whose header row is line `index`, and the line after its last row."""
    _, start, end = lines[index]
    for delimiter in _DELIMITERS:
        if text.find(delimiter, start, end) < 0:
            continue
        header = _split(text, start, end, delimiter)
        if header is None or not 2 <= len(header) <= MAX_COLUMNS or not _is_header(header):
            continue
        following = index + 1
        ruled = False
        if delimiter == "|" and following < len(lines) and _SEPARATOR.fullmatch(text, lines[following][1], lines[following][2]) \
                and lines[following][2] > lines[following][1]:
            ruled = True
            following += 1
        headers = [cell[2].strip("\"'*`") for cell in header]
        # Two columns without a ruled line are too easily two halves of a sentence: then a header must say what it holds.
        if len(header) < 3 and not ruled and not any(header_hint(name) for name in headers):
            continue
        rows: list[list[Cell | None]] = []
        while following < len(lines):
            _, row_start, row_end = lines[following]
            if text.find(delimiter, row_start, row_end) < 0:
                break
            cells = _split(text, row_start, row_end, delimiter)
            if cells is None or len(cells) != len(header):
                break
            rows.append(list(cells))
            following += 1
        if len(rows) >= MIN_ROWS:
            fmt = "markdown" if ruled else "csv" if delimiter == "|" else _FORMAT[delimiter]
            return Table(fmt, headers, headers, rows, lines[index][0], lines[following - 1][2]), following
    return None


_SPACE = re.compile(r"[ \t\n\r]*")
_STRING = re.compile(r'"([^"\\\n\r]*(?:\\.[^"\\\n\r]*)*)"')
_LITERAL = re.compile(r"-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+\-]?\d+)?|true|false|null")


class _Json:
    """Reads JSON and remembers where every string value stands. Objects become dicts, arrays
    lists, a string value the index of its entry in `strings`, anything else None."""

    def __init__(self, text: str):
        self.text = text
        self.strings: list[tuple[int, int, str]] = []

    def _string(self, position: int) -> tuple[str, int]:
        match = _STRING.match(self.text, position)
        if not match:
            raise ValueError("string")
        raw = match.group(1)
        return (raw if "\\" not in raw else json.loads(match.group(0))), match.end()

    def value(self, position: int, depth: int = 0):
        text = self.text
        position = _SPACE.match(text, position).end()
        char = text[position:position + 1]
        if char == '"':
            value, end = self._string(position)
            self.strings.append((position + 1, end - 1, value))
            return len(self.strings) - 1, end
        if char == "{" or char == "[":
            if depth > MAX_DEPTH:
                raise ValueError("depth")
            node = {} if char == "{" else []
            closing = "}" if char == "{" else "]"
            position = _SPACE.match(text, position + 1).end()
            if text[position:position + 1] == closing:
                return node, position + 1
            while True:
                if char == "{":
                    key, position = self._string(_SPACE.match(text, position).end())
                    position = _SPACE.match(text, position).end()
                    if text[position:position + 1] != ":":
                        raise ValueError("colon")
                    node[key], position = self.value(position + 1, depth + 1)
                else:
                    child, position = self.value(position, depth + 1)
                    node.append(child)
                position = _SPACE.match(text, position).end()
                following = text[position:position + 1]
                if following == closing:
                    return node, position + 1
                if following != ",":
                    raise ValueError("comma")
                position += 1
        match = _LITERAL.match(text, position)
        if not match:
            raise ValueError("value")
        return None, match.end()


def _json_rows(node, signature: str, found: dict[str, list[dict]], depth: int = 0) -> None:
    """Objects that are elements of an array, grouped by where they stand: the rows of a table."""
    if isinstance(node, list):
        for element in node:
            if isinstance(element, (dict, list)):
                _json_rows(element, signature + "[]", found, depth + 1)
    elif isinstance(node, dict):
        if "[]" in signature:
            found.setdefault(signature, []).append(node)
        for key, child in node.items():
            if isinstance(child, (dict, list)):
                _json_rows(child, signature + "." + key if signature else key, found, depth + 1)


def _json_tables(node, strings: list[tuple[int, int, str]], start: int, end: int, fmt: str, raw: str | None = None) -> list[Table]:
    found: dict[str, list[dict]] = {}
    _json_rows(node, "", found)
    tables = []
    for signature, rows in found.items():
        if len(rows) < MIN_ROWS:
            continue
        keys: dict[str, None] = {}
        for row in rows:
            for key, child in row.items():
                if type(child) is int:
                    keys.setdefault(key)
        if not keys:
            continue
        names = list(keys)[:MAX_COLUMNS]
        prefix = signature.split("[]", 1)[1].replace("[]", "").strip(".")   # "kunden[].adresse" -> "adresse"
        cells = []
        for row in rows:
            line: list[Cell | None] = []
            for key in names:
                child = row.get(key)
                if type(child) is int:
                    left, right, value = strings[child]
                    line.append((left, right, value, raw is not None and raw[left:right] == value, child))
                else:
                    line.append(None)
            cells.append(line)
        tables.append(Table(fmt, [prefix + "." + key if prefix else key for key in names], names, cells, start, end))
    return tables


def _json_block(text: str, lines: list[tuple[int, int, int]], index: int) -> tuple[list[Table], int] | None:
    """JSON that starts at line `index`: one value over one or many lines, or one object per line."""
    numbered = any(start != content for start, content, _ in lines[index:index + 3])
    if numbered:
        # Read the lines without their numbers; positions are mapped back line by line.
        offsets, raw_starts, parts, position = [], [], [], 0
        for _, content, end in lines[index:]:
            offsets.append(position)
            raw_starts.append(content)
            parts.append(text[content:end])
            position += end - content + 1
        clean = "\n".join(parts)
        begin = 0

        def back(at: int) -> int:
            line = bisect.bisect_right(offsets, at) - 1
            return raw_starts[line] + at - offsets[line]
    else:
        clean, begin = text, lines[index][1]

        def back(at: int) -> int:
            return at

    reader = _Json(clean)
    try:
        node, stop = reader.value(begin)
    except (ValueError, RecursionError):
        return None
    def rest(at: int) -> str:
        """What follows on the line where a value ended."""
        line_end = clean.find("\n", at)
        return clean[at:line_end if line_end >= 0 else len(clean)].strip(" \t\r,")

    last = bisect.bisect_right([line[0] for line in lines], back(max(begin, stop - 1))) - 1
    if rest(stop):
        return None   # something else follows on the last line: this was not a JSON document
    rows = [node]
    fmt = "json"
    if isinstance(node, dict) and last == index:
        # One object on one line; more such lines make JSON lines.
        following = index + 1
        while following < len(lines):
            _, content, end = lines[following]
            if not text.startswith("{", content):
                break
            try:
                at = clean.index("\n", stop) + 1 if numbered else content
                item, item_stop = reader.value(at)
            except (ValueError, RecursionError):
                break
            if not isinstance(item, dict) or rest(item_stop):
                break
            rows.append(item)
            stop = item_stop
            following += 1
        if len(rows) > 1:
            node, fmt, last = rows, "jsonl", following - 1
    strings = [(back(left), back(right), value) for left, right, value in reader.strings] if numbered else reader.strings
    tables = _json_tables(node, strings, lines[index][0], lines[last][2], fmt, text)
    return tables, last + 1


def find_tables(text: str) -> list[Table]:
    """Every table in a text, in order. Prose, code and logs have none."""
    if text.count("\n") < MIN_ROWS and not text.lstrip().startswith(("[", "{")):
        return []
    lines = _lines(text)
    tables: list[Table] = []
    index = 0
    tries = 0
    while index < len(lines):
        _, start, end = lines[index]
        head = text[start:end].lstrip()[:1]
        if head and head in "[{" and tries < MAX_JSON_TRIES:
            block = _json_block(text, lines, index)
            if block is not None:
                # Well-formed JSON is taken as a whole, with or without tables in it.
                tables.extend(block[0])
                index = block[1]
                continue
            tries += 1
        if end - start >= 3 and len(lines) - index > MIN_ROWS:
            table = _delimited(text, lines, index)
            if table is not None:
                tables.append(table[0])
                index = table[1]
                continue
        index += 1
    return tables


# ---- typing columns ------------------------------------------------------------------------

@dataclass
class Record:
    """One personal value of a column: what is taken into the vault for it."""
    surface: str
    norm_key: str
    searchable: bool = True
    bound: bool = False
    texts: list[str] = field(default_factory=list)   # the spellings that stand in cells
    # Other spellings the value is found by (normalize.aliases), worked out with the table: they
    # depend on the value alone, and the vault then takes a column in without computing them
    # while it holds the lock. None: the vault works them out itself.
    aliases: tuple | None = None


@dataclass
class Group:
    """A personal column, or two columns that are one value per row (first name and surname)."""
    entity_type: str
    headers: list[str]
    fmt: str
    rows: int
    by: str                                # header | values
    word: str = ""                         # the header word that decided, from the list above
    records: list[Record] = field(default_factory=list)
    keys: dict[str, int] = field(default_factory=dict)
    table: str = ""                        # the table it stands in, known by all its headers (table_mark)

    @property
    def label(self) -> str:
        return " + ".join(self.headers)

    @property
    def header(self) -> str:
        """The column as a rule names it: its header(s) without case and spacing."""
        return " + ".join(_plain(header) for header in self.headers)

    def record(self, surface: str, searchable: bool, bound: bool) -> int:
        key = nz.decision_key(surface, self.entity_type)
        index = self.keys.get(key)
        if index is None:
            index = self.keys[key] = len(self.records)
            self.records.append(Record(surface, key, searchable, bound, [],
                                       tuple(nz.aliases(surface, self.entity_type)) if searchable and not bound else None))
        return index


@dataclass
class Plan:
    """What the engine does with a text that holds tables."""
    mode: str
    strict: bool                           # the text is one JSON document and must stay one
    groups: list[Group]
    # (start, end, JSON string index or -1, how the text there relates to the value (see _groups),
    #  ((start in the value, end, group, record, spelling), …)); a start of -1: no place in the cell
    cells: list[tuple[int, int, int, int, tuple]]
    strings: list[tuple[int, int, str]] | None
    outside: str                           # the text around the tables: checked like any text
    inside: str                            # the tables without their personal cells: patterns only
    tables: list[dict]                     # counts for the diary, no values and no headers


def _sample(table: Table, column: int, size: int) -> list[str]:
    seen: dict[str, None] = {}
    rows = table.rows
    step = max(1, len(rows) // size)
    for index in list(range(min(len(rows), size // 2))) + list(range(size // 2, len(rows), step)):
        cell = rows[index][column]
        value = cell[2].strip() if cell else ""
        if value and len(value) <= MAX_VALUE:
            seen.setdefault(value)
            if len(seen) >= size:
                break
    return list(seen)


def _votes(detector, mode: str, table: Table, samples: list[list[str]]) -> list[dict[str, float]]:
    """Per column: which share of its sample the detectors call which type. The header stands in
    front of each value, so patterns that need a word beside them ("Geburtsdatum") get it."""
    votes: list[dict[str, float]] = [{} for _ in samples]
    if detector is None or not any(samples):
        return votes
    lines = [f"{table.names[column] or 'Wert'}: {value}" for column, sample in enumerate(samples) for value in sample]
    keys: dict[str, set[str]] = {}
    # A column may hold what free text never yields (organisations, 1.9.0): the detector is told so.
    how = mode + ":columns" if getattr(detector, "takes_columns", False) else mode
    for found in detector.analyze("\n".join(lines), how):
        if nz.type_off(found.entity_type):
            continue
        keys.setdefault(found.entity_type, set()).add(nz.decision_key(found.text, found.entity_type))
    for column, sample in enumerate(samples):
        for entity_type, known in keys.items():
            hits = sum(1 for value in sample if nz.decision_key(value, entity_type) in known)
            if hits:
                votes[column][entity_type] = hits / len(sample)
    return votes


def _share(entity_type: str, role: str, sample: list[str], strict: bool) -> float:
    return sum(1 for value in sample if value_parts(entity_type, role, value, strict)) / len(sample) if sample else 0.0


def type_columns(table: Table, detector=None, mode: str = "fast", support: bool = False) -> dict[int, tuple[str, str, str, str]]:
    """column -> (type, role, 'header' | 'values', header word). One type per column: the values
    decide when they are unambiguous, the header when its values look like what it says.
    `support`: personal columns stand beside this table (nested objects of the same JSON rows)."""
    count = len(table.headers)
    size = 30 if count <= 8 else 15 if count <= 20 else 8
    samples = [_sample(table, column, size) for column in range(count)]
    hints = [header_hint(name) if name else None for name in table.names]
    votes = _votes(detector, mode, table, samples)
    typed: dict[int, tuple[str, str, str, str]] = {}
    for column in range(count):
        sample, hint = samples[column], hints[column]
        if not sample:
            continue
        best = max(VALUE_TYPES, key=lambda entity_type: votes[column].get(entity_type, 0.0))
        if votes[column].get(best, 0.0) >= VALUE_SHARE and (len(sample) >= 3 or (hint and hint.entity_type == best)):
            typed[column] = (best, hint.role if hint and hint.entity_type == best else "", "values", "")
        elif hint and hint.strong and _share(hint.entity_type, hint.role, sample, False) >= HEADER_SHARE:
            typed[column] = (hint.entity_type, hint.role, "header", hint.word)
    support = support or bool(typed)
    for column in range(count):
        sample, hint = samples[column], hints[column]
        if column in typed or not sample:
            continue
        if hint and not hint.strong:
            # "Name", "Kunde", "Ort" say little on their own: a table of products has names too.
            backed = support or votes[column].get(hint.entity_type, 0.0) >= 0.3
            if backed and _share(hint.entity_type, hint.role, sample, True) >= HEADER_SHARE:
                typed[column] = (hint.entity_type, hint.role, "header", hint.word)
        elif not hint and len(sample) >= NAME_MIN:
            best = max(NAME_TYPES, key=lambda entity_type: votes[column].get(entity_type, 0.0))
            if votes[column].get(best, 0.0) >= NAME_SHARE and _share(best, "", sample, True) >= NAME_SHARE:
                typed[column] = (best, "", "values", "")
    for column, (entity_type, role, by, word) in list(typed.items()):
        # A column of names that are companies ("Huber GmbH") is a column of organisations.
        if entity_type == "PERSON" and role == "full":
            legal = sum(1 for value in samples[column] if nz.ORG_LEGAL_SUFFIX_RE.search(value))
            if legal / len(samples[column]) >= 0.5:
                typed[column] = ("ORGANIZATION", "org", by, word)
    return typed


def _pairs(table: Table, typed: dict[int, tuple[str, str, str, str]]) -> list[tuple[int, int, str]]:
    """Columns that hold one value per row between them: (left, right, type)."""
    roles: dict[str, list[int]] = {}
    for column, (_, role, _, _) in typed.items():
        roles.setdefault(role, []).append(column)
    one = lambda role: roles[role][0] if len(roles.get(role, ())) == 1 else None   # noqa: E731
    pairs = []
    first, last = one("first"), one("last")
    if first is not None and last is None and len(roles.get("full", ())) == 1:
        # "Name; Vorname": next to a first name, the name is the surname.
        column = roles["full"][0]
        values = [row[column][2].strip() for row in table.rows[:50] if row[column] and row[column][2].strip()]
        if typed[column][0] == "PERSON" and values and sum(1 for value in values if " " not in value) / len(values) >= 0.7:
            last = column
    if first is not None and last is not None:
        pairs.append((first, last, "PERSON"))
    if one("street") is not None and one("houseno") is not None:
        pairs.append((one("street"), one("houseno"), "STREET_ADDRESS"))
    if one("plz") is not None and one("city") is not None:
        pairs.append((one("plz"), one("city"), "STREET_ADDRESS"))
    return pairs


def _cell_parts(cell: Cell | None, entity_type: str, role: str, strict: bool) -> tuple[int, list[Part]] | None:
    if cell is None:
        return None
    value = cell[2]
    lead = len(value) - len(value.lstrip())
    parts = value_parts(entity_type, role, value.strip(), strict)
    return (lead, parts) if parts else None


def _plain(header: str) -> str:
    return " ".join(str(header).casefold().split())


def table_mark(headers: list[str]) -> str:
    """What a table is known by again: the set of its headers, whatever their order, case and spacing."""
    return hashlib.sha256("\x00".join(sorted({_plain(header) for header in headers})).encode()).hexdigest()[:16]


def _groups(table: Table, typed: dict[int, tuple[str, str, str, str]], groups: list[Group], cells: list[tuple]) -> None:
    def spot(cell: Cell, lead: int, part: Part, group: int, record: int, text: str) -> None:
        start, end = (part[0] + lead, part[1] + lead) if part[0] >= 0 else (-1, -1)
        # 1: the text of the cell is its value, parts can be cut out of it; 2: it is written with
        # escapes, but the value is the whole cell; 0: neither, the cell is left to the search.
        place = 1 if cell[3] else 2 if (start, end) == (0, len(cell[2])) else 0
        cells.append((cell[0], cell[1], cell[4], place, ((start, end, group, record, text),)))

    paired: set[int] = set()
    for left, right, entity_type in _pairs(table, typed):
        paired.update((left, right))
        by, word = typed[left][2], typed[left][3]
        group = Group(entity_type, [table.headers[left], table.headers[right]], table.fmt, len(table.rows), by, word,
                      table=table_mark(table.headers))
        index = len(groups)
        roles = (typed[left][1], typed[right][1])
        # The halves take the type of the whole: a town next to its postal code is part of an address.
        kinds = (typed[left][0], typed[right][0])
        for row in table.rows:
            halves = [_cell_parts(row[column], kind, role, False) for column, kind, role in zip((left, right), kinds, roles)]
            whole = all(halves) and all(len(half[1]) == 1 for half in halves)
            if whole and roles[0] == "street" and halves[0][1][0][3]:
                whole = False   # the street cell already carries its house number
            if whole:
                texts = [half[1][0][2] for half in halves]
                surface = " ".join(texts)
                if nz.is_noise(surface, entity_type):
                    continue
                record = group.record(surface, True, False)
                for column, half, text in zip((left, right), halves, texts):
                    if text not in group.records[record].texts:
                        group.records[record].texts.append(text)
                    spot(row[column], half[0], half[1][0], index, record, text)
                continue
            for column, half, role in zip((left, right), halves, roles):
                if half is None or role == "houseno":
                    continue
                for part in half[1]:
                    record = group.record(part[2], part[3] and role != "city", part[4])
                    if part[2] not in group.records[record].texts:
                        group.records[record].texts.append(part[2])
                    spot(row[column], half[0], part, index, record, part[2])
        if group.records:
            groups.append(group)
    for column in sorted(typed):
        entity_type, role, by, word = typed[column]
        if column in paired or role == "houseno":
            continue
        # A type switched off (places, 1.9.0): such a column alone is no personal column. Next to
        # its postal code a town is still part of an address (the pairs above).
        if nz.type_off(entity_type):
            continue
        group = Group(entity_type, [table.headers[column]], table.fmt, len(table.rows), by, word,
                      table=table_mark(table.headers))
        index = len(groups)
        for row in table.rows:
            found = _cell_parts(row[column], entity_type, role, False)
            if found is None:
                continue
            for part in found[1]:
                record = group.record(part[2], part[3], part[4])
                if part[2] not in group.records[record].texts:
                    group.records[record].texts.append(part[2])
                spot(row[column], found[0], part, index, record, part[2])
        if group.records:
            groups.append(group)


def analyze(text: str, detector=None, mode: str = "fast", strict: bool = False) -> Plan | None:
    """The tables of a text with their personal columns, or None when there is nothing to do
    differently from plain text. `strict`: the text is one JSON document (a tool result the
    plugin sent whole); it always gets a plan, so that only its string values are ever changed.
    Mode `vault` types nothing: known values are masked, nothing new is looked for."""
    strings = None
    if strict:
        reader = _Json(text)
        try:
            node, stop = reader.value(0)
        except (ValueError, RecursionError):
            return None
        if text[stop:].strip():
            return None
        strings = reader.strings
        tables = _json_tables(node, strings, 0, len(text), "json") if mode != "vault" else []
    else:
        tables = find_tables(text) if mode != "vault" else []
    groups: list[Group] = []
    cells: list[tuple] = []
    facts: list[dict] = []
    regions: list[tuple[int, int]] = []
    numbers: list[tuple[int, int]] = []
    prose: list[tuple[int, int, str]] = []   # cells that hold sentences (a note): names are looked for in them
    budget = MAX_PROSE
    types = [type_columns(table, detector, mode) for table in tables]
    for index, table in enumerate(tables):
        # Objects nested in the rows of one JSON document are tables of their own; a vague header
        # ("name") in one of them is backed by a personal column in another.
        if any(found and other is not table and (other.start, other.end) == (table.start, table.end)
               for other, found in zip(tables, types)):
            types[index] = type_columns(table, detector, mode, True)
    for table, typed in zip(tables, types):
        before = len(groups)
        if typed:
            _groups(table, typed, groups, cells)
        if len(groups) > before:
            for row in table.rows:
                for cell in row:
                    if cell is None:
                        continue
                    # A tab is white space, and patterns do reach across that: numbers stay in a TSV.
                    if table.fmt != "tsv" and _PLAIN_NUMBER.fullmatch(cell[2]):
                        numbers.append((cell[0], cell[1]))
                    elif cell[2].count(" ") >= 2 and len(cell[2]) <= budget:
                        prose.append((cell[0], cell[1], cell[2]))
                        budget -= len(cell[2])
        facts.append({"format": table.fmt, "rows": len(table.rows), "columns": len(table.headers),
                      "typed": [{"type": group.entity_type, "by": group.by, "header_word": group.word,
                                 "columns": len(group.headers), "values": len(group.records)} for group in groups[before:]]})
        if len(groups) > before and (not regions or regions[-1] != (table.start, table.end)):
            regions.append((table.start, table.end))
    if not groups and not strict:
        return None
    # Several parts of one cell (street and town) become one entry per cell, in the order of the text.
    merged: dict[tuple[int, int, int], list] = {}
    for start, end, string, place, parts in cells:
        entry = merged.setdefault((start, end, string), [place, []])
        entry[0] = min(entry[0], place)
        entry[1].extend(parts)
    ordered = [(*spot, place, tuple(sorted(parts))) for spot, (place, parts) in sorted(merged.items())]
    outside, inside, position = [], [], 0
    personal = {(cell[0], cell[1]) for cell in ordered}
    sentences = [cell for cell in prose if (cell[0], cell[1]) not in personal]
    blank = iter(sorted(personal | set(numbers) | {(cell[0], cell[1]) for cell in sentences}))
    cell = next(blank, None)
    for start, end in sorted(regions):
        if start < position:
            continue
        outside.append(text[position:start])
        at = start
        while cell is not None and cell[0] < end:
            if cell[0] >= at:
                inside.append(text[at:cell[0]])
                at = cell[1]
            cell = next(blank, None)
        inside.append(text[at:end])
        inside.append("\n")
        position = end
    outside.append(text[position:])
    outside.extend(cell[2] for cell in sentences)
    return Plan(mode, strict, groups, ordered, strings, "\n".join(part for part in outside if part.strip()),
                "".join(inside), facts)
