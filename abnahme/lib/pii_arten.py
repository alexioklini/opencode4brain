"""Which kinds of values the PII service finds and masks (PII service 1.10.0: set in its web GUI).

A case whose expectations depend on a type being masked reads the live states at run time from
the service's /health (no key needed; the address is the device's piivault.url, as the clean-up
uses it) and expects masking only for what is switched on:

    on       found and masked everywhere
    columns  only in a table column whose header fits (»Firma«, »Name«, »Ort«)
    off      neither found nor masked: the value goes out as it is

The case log gets one line with what is not on (»PII-Arten: aus: Orte; nur Spalten: Firmen«).
A case that only makes sense with a type on declares it in faelle.json, `"pii_arten": [...]`:
if none of them is masked in free text, the runner skips it (»übersprungen – Art aus: …«).
A service before 1.10.0 reports `off` and `column_only` only (1.9.0); one before 1.9.0 nothing:
every type was on then.
"""
import json
import os
import urllib.error
import urllib.request

# The plural the case log uses (as the plugin's status says it).
PLURAL = {
    "PERSON": "Namen", "ORGANIZATION": "Firmen", "LOCATION": "Orte", "STREET_ADDRESS": "Adressen",
    "EMAIL_ADDRESS": "E-Mail-Adressen", "PHONE_NUMBER": "Telefonnummern", "DATE_OF_BIRTH": "Geburtsdaten",
    "IBAN_CODE": "IBANs", "BIC_CODE": "BICs", "CREDIT_CARD": "Kreditkarten", "AT_SVNR": "Sozialversicherungsnummern",
    "AT_DE_UID": "UID-Nummern", "AT_DE_COMPANY_REG": "Firmenbuchnummern", "AT_DE_TAX_ID": "Steuernummern",
    "PASSPORT_ID": "Ausweisnummern", "CUSTOMER_ID": "Kundennummern", "ISIN": "ISINs", "API_KEY": "Zugangsschlüssel",
    "DB_URI": "Datenbankzugänge", "URL": "Adressen im Netz", "IP_ADDRESS": "IP-Adressen",
}
OPTIONAL = ("URL", "IP_ADDRESS")   # off unless switched on, as ever: not named in the log line
# The starting values of the service (1.9.0 and later) when /health cannot be read.
DEFAULT = {"LOCATION": "off", "ORGANIZATION": "columns"}


class Arten:
    def __init__(self, states=None, source="Dienst"):
        self.states = dict(states or {})
        self.source = source   # "Dienst" | "Vorgabe" (not read, the service's starting values assumed)

    @classmethod
    def from_health(cls, health):
        types = (health or {}).get("types") if isinstance(health, dict) else None
        if not isinstance(types, dict):
            return cls({}, "Dienst")   # before 1.9.0: every type on
        states = dict(types.get("states") or {})
        if not states:   # 1.9.x
            states = {t: "off" for t in types.get("off") or []}
            states.update({t: "columns" for t in types.get("column_only") or [] if t not in states})
        return cls(states, "Dienst")

    def state(self, entity_type):
        if entity_type in self.states:
            return self.states[entity_type]
        return "off" if entity_type in OPTIONAL else "on"

    def in_text(self, entity_type):
        """Masked in free text (a chat message, a document's text)."""
        return self.state(entity_type) == "on"

    def in_column(self, entity_type):
        """Masked in a table column whose header fits."""
        return self.state(entity_type) in ("on", "columns")

    def protected(self, typed, where="text"):
        """The values of `typed` ({value: type} or [(value, type)]) that are masked in `where`
        ("text" or "column"), in their order."""
        pairs = typed.items() if isinstance(typed, dict) else typed
        test = self.in_column if where == "column" else self.in_text
        return [value for value, entity_type in pairs if test(entity_type)]

    def unprotected(self, typed, where="text"):
        pairs = list(typed.items() if isinstance(typed, dict) else typed)
        kept = set(self.protected(pairs, where))
        return [value for value, _ in pairs if value not in kept]

    def line(self):
        """»PII-Arten: aus: Orte; nur Spalten: Firmen« – what is not on, for the case log."""
        named = lambda kind: [PLURAL.get(t, t) for t, s in sorted(self.states.items(), key=lambda p: order(p[0]))  # noqa: E731
                              if s == kind and not (kind == "off" and t in OPTIONAL)]
        parts = []
        if named("off"):
            parts.append("aus: " + ", ".join(named("off")))
        if named("columns"):
            parts.append("nur Spalten: " + ", ".join(named("columns")))
        on = [PLURAL.get(t, t) for t in OPTIONAL if self.states.get(t) == "on"]
        if on:
            parts.append("zusätzlich an: " + ", ".join(on))
        text = "; ".join(parts) or "alle an"
        note = {"Vorgabe": " (nicht abgefragt, Vorgabe des Dienstes angenommen)", "Lauf": " (vorgegeben, ABNAHME_PII_ARTEN)"}
        return "PII-Arten: " + text + note.get(self.source, "")

    def skip_reason(self, needed):
        """Why a case that needs one of `needed` masked in free text cannot run; None if it can."""
        if not needed or any(self.in_text(t) for t in needed):
            return None
        return "Art aus: " + ", ".join(PLURAL.get(t, t) for t in needed)


def order(entity_type):
    names = list(PLURAL)
    return names.index(entity_type) if entity_type in names else len(names)


def fetch(url=None, opener=None, timeout=5):
    """The states as the service reports them; the service's starting values if it cannot be read.
    ABNAHME_PII_ARTEN (JSON, {"LOCATION": "on", ...}) sets them without asking the service: for the
    self-tests (they never reach a real service) and to try a case against other settings."""
    given = os.environ.get("ABNAHME_PII_ARTEN")
    if given is not None and url is None:
        try:
            states = json.loads(given or "{}")
        except ValueError:
            states = None
        return Arten(states if isinstance(states, dict) else DEFAULT, "Lauf")
    if url is None:
        import runner
        try:
            with open(os.path.join(runner.config_dir(), "piivault.url"), encoding="utf-8") as f:
                url = f.read().strip()
        except OSError:
            url = ""
    if not url:
        return Arten(DEFAULT, "Vorgabe")
    opener = opener or (lambda u: urllib.request.urlopen(u, timeout=timeout).read())
    try:
        health = json.loads(opener(url.rstrip("/") + "/health"))
    except (urllib.error.URLError, OSError, ValueError):
        return Arten(DEFAULT, "Vorgabe")
    return Arten.from_health(health)


def of(rep):
    """The states for this case: read once and noted in its log."""
    arten = getattr(rep, "pii_arten", None)
    if arten is None:
        arten = fetch()
        rep.pii_arten = arten
        rep.step(arten.line())
    return arten
