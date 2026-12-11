# Design-System „Corporate Teal" (gilt für jede Grafik)

Alle Maße in px. Rand und Kopf/Fuß je Format: `formate.md`. Andere Farbschemata: `paletten.md`.

## Palette

| Rolle | Hex | Verwendung |
| --- | --- | --- |
| Navy (Ink) | `#123a54` | Überschriften, Titel, Icons auf hell, dunkle Flächen |
| Navy tief | `#0b2b40` | Schattenfarbe (`flood-color`) |
| Teal (Akzent) | `#0f8b8d` | Untertitel, Icon-Kreise, Checks, Akzentbalken, hervorgehobener Wert |
| Teal hell | `#12a0a1` | Endpunkt des Verlaufs in Kopfbalken |
| Teal dunkel | `#0d7a72` | Text auf hellen Teal-Flächen, Pill-Text |
| Fließtext | `#35617a` / `#3f6d82` | Karten- und Hinweistext / Schritttext |
| Lead | `#4a7a90` | Einleitungssatz unter dem Untertitel |
| Meta | `#5c8398` / `#6d8b9c` | Labels, Achsen, Footer-Unterzeile |
| Karte blau | `#e4eef9`, Rand `#cfe1f0` | Rolle A / Information / neutral |
| Karte teal | `#d9f0ec`, Rand `#c2e6df` | Rolle B / Kontrolle / hervorgehoben |
| Fläche hell | `#eff7f7`, Rand `#dceceb` | Hinweisbox |
| Pill | `#e1f1f2` | Label oben links |
| Nummernkreis | `#e2f1f3` | Schrittnummern |
| Neutral-Balken | `#b8cfdb` | Datenreihen neben dem hervorgehobenen Wert |
| Linien, Pfeile | `#d8e5ec` / `#9dbecb` | Trenn- und Gitterlinien / Verbinder, Pfeile |

Hintergrund: Verlauf `#ffffff` → `#eef6f8` (diagonal), dazu oben rechts zwei weiche
Kreise `#e7f3f4` / `#dbeef1`. Deko-Kreise nie hinter Text.

## Typografie

Schriftfamilie immer: `'Segoe UI','Helvetica Neue',Arial,sans-serif` (einmal am `<svg>`).

| Element | Größe / Gewicht | Farbe |
| --- | --- | --- |
| Pill-Label (VERSALIEN) | 11,5 / 700, `letter-spacing 1.7` | `#0d7a72` |
| H1 | 40–52 / 800 (je Format, `formate.md`) | Navy |
| Untertitel | 20–24 / 600 | Teal |
| Lead | 16 / 400 | `#4a7a90` |
| Sektions-Titel | 26–30 / 800 | Navy |
| Karten-/Box-Titel | 17–19 / 700 | Navy |
| Karten-/Hinweistext | 14 / 400, Zeilenhöhe 20–22 | `#35617a` |
| Kleiner Text (Schritte, Achsen) | 13 / 400, Zeilenhöhe 17 | `#3f6d82` |
| Großer Wert (Kennzahl, Balkenwert) | 22–44 / 700–800 | Navy oder Teal dunkel |
| Footer | 15 / 700 bzw. 12,5 / 400 | Navy / `#6d8b9c` |

Nie unter 12,5 px. Textbreite schätzen: Zeichen × 0,50 × Größe (regular), × 0,55 (bold).

## Formen

- Radien: Karten 12, kleine Boxen 10, Chips/Pills halbe Höhe, Icon-Kreise rund.
- Schatten nur für schwebende Elemente (Karten, Siegel), nie für Text:

```svg
<filter id="soft" x="-30%" y="-30%" width="160%" height="160%">
  <feDropShadow dx="0" dy="5" stdDeviation="7" flood-color="#0b2b40" flood-opacity="0.12"/>
</filter>
```

- Pfeilspitze für Verbinder (`marker-end="url(#arrow)"`):

```svg
<marker id="arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="5" markerHeight="5" orient="auto">
  <path d="M0 0 10 5 0 10z" fill="#9dbecb"/>
</marker>
```

- Linien 2 px, gestrichelt `stroke-dasharray="6 6"` für „läuft/geplant", durchgezogen für feste Beziehungen.

## Wiederkehrende Bausteine

**Kopf** (`<g id="kopf">`): Pill `h=28 rx=14`, Text 21 px eingerückt, Baseline +19; darunter H1,
Untertitel, optional Lead. Lage je Format in `formate.md`.

**Karte:** `rx=12`, Fläche + 1-px-Rand aus der Palette. Icon-Kreis `r=24–40` links, Icon weiß
zentriert, Text ab Kreisrand + 20. Innenabstand ≥ 16.

**Hinweisbox:** Fläche hell, Akzentbalken `5 × 36–54 rx=2.5` 15 px vom linken Rand, optional weißer
Icon-Kreis `r=25–27`, Titel 17–18,5/700, ein bis zwei Zeilen Text.

**Kernaussage:** Check-Kreis `r=13` Teal mit weißem Haken (16 px), Text 14 px ab x+22.

**Footer** (`<g id="fusszeile">`): Linie `#d8e5ec` über die Inhaltsbreite; links Absender
(15/700) und Unterzeile (12,5), rechts Kontakt rechtsbündig am rechten Rand. Nur Angaben aus dem
Gespräch; ohne sie den Footer weglassen.

## Icons

Bibliothek: `assets/icons.svg` (Lucide, ISC-Lizenz, Text in `assets/LICENSE-icons.txt`;
24×24-Raster). Benötigte `<symbol>`-Blöcke in die `<defs>` der Ziel-Datei kopieren, dann:

```svg
<use href="#i-user" xlink:href="#i-user" x="90" y="503" width="34" height="34" color="#ffffff"/>
```

`color` steuert die Strichfarbe (`stroke="currentColor"`). Größen: 46 (Schritte), 34 (Karten),
26–30 (Hinweis, kleine Kreise), 16 (Badges). Ein Icon im Kreis: Icon-Größe ≈ 0,85 × r, zentriert
(`x = cx − Größe/2`).

Verfügbar: `i-user`, `i-users`, `i-user-check`, `i-shield`, `i-check`, `i-clock`, `i-file`,
`i-search`, `i-clipboard`, `i-badge`, `i-scale`, `i-globe`, `i-mail`, `i-lock`, `i-alert`,
`i-target`, `i-calendar`, `i-arrow-right`, `i-eye`, `i-link`. Kein passendes Icon: weglassen oder
eine Zahl/einen Buchstaben in den Kreis setzen, nicht selbst zeichnen.
