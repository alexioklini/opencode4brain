"""Check digits: IBAN (ISO 13616, mod 97) and ISIN (ISO 6166, Luhn)."""
from __future__ import annotations


def _digits(text: str) -> str:
    return "".join(str(int(ch, 36)) for ch in text)


def iban(land: str, bban: str) -> str:
    """The IBAN of a country code and a BBAN, with its two check digits."""
    check = 98 - int(_digits(bban + land + "00")) % 97
    return f"{land}{check:02d}{bban}"


def iban_gueltig(text: str) -> bool:
    text = text.replace(" ", "")
    return len(text) > 4 and text.isalnum() and int(_digits(text[4:] + text[:4])) % 97 == 1


def _luhn(digits: str) -> int:
    """The Luhn check digit that follows `digits`."""
    total = 0
    for i, ch in enumerate(reversed(digits)):
        n = int(ch) * (2 if i % 2 == 0 else 1)
        total += n // 10 + n % 10
    return (10 - total % 10) % 10


def isin(land: str, nsin: str) -> str:
    """The ISIN of a country code and nine characters, with its check digit."""
    body = land + nsin
    return body + str(_luhn(_digits(body)))


def isin_gueltig(text: str) -> bool:
    return len(text) == 12 and text.isalnum() and text[-1].isdigit() and _luhn(_digits(text[:-1])) == int(text[-1])
