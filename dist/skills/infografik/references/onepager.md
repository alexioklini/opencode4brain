# Onepager / Prinzip-Grafik

Titel, Hero-Illustration, zwei Rollenkarten, Schritt-Kette, Hinweisbox, Kernaussagen, Footer.
Vorlagen kopieren, nicht neu bauen:

| Vorlage | Format |
| --- | --- |
| `assets/beispiel-4-augen.svg` | Hochformat 875 × 1085, 4 Schritte |
| `assets/variante-3-schritte.svg` | Hochformat, 3 Schritte |
| `assets/variante-quer-16-9.svg` | 16:9 1280 × 720 |
| `assets/variante-palette-bordeaux.svg` | Hochformat im Bordeaux-Schema |

Nicht jede Sektion ist Pflicht, die Reihenfolge bleibt.

## y-Bänder Hochformat (Höhe 1085)

| Block | y |
| --- | --- |
| Pill | 28–56 |
| H1 / Untertitel / Lead (Baselines) | 108 / 148 / 178 |
| Hero | 195–440 |
| Rollenkarten | 455–585 |
| Sektions-Titel (Baseline) | 638 |
| Schritt-Icons | 665–711 |
| Schritt-Titel (Baseline) | 748 |
| Schritt-Text (Baselines) | 770 / 787 |
| Hinweisbox | 815–915 |
| Kernaussagen (Mitte) | 945 |
| Footer-Linie / Text | 990 / 1022, 1044 |

Weniger Inhalt: hinten kürzen (ohne Kernaussagen alles ab Footer −45, ohne Kernaussagen und
Hinweisbox −130), darüber nichts verschieben, Höhe neu berechnen (`formate.md`).

## Komponenten (Hochformat)

**Rollenkarte:** `w=385 h=130 rx=12`, x=45 und x=445 (Lücke 15). Icon-Kreis `r=40` bei cx=107
bzw. 507, Icon 34 px weiß (`x = cx−17`). Text ab x=167 bzw. 567 → 255 px nutzbar; Titel 19/700,
höchstens 2 Zeilen Text.

**Schritt-Spalte:** vier Spalten, Mitten **143 / 339 / 536 / 732**. Nummernkreis `r=21` bei
`cx = mitte−26`; Icon 46 px bei `x = mitte+2`. Chevrons zwischen den Spalten bei
x = 241 / 437 / 634: `M x-5 679 L x+5 688 L x-5 697`. Höchstens 4 Schritte, höchstens 3 Zeilen
Beschreibung.

**Beleg (Hero):** `x=350 y=225 w=175 h=190 rx=12`, Kopfbalken 36 px (Verlauf), drei
Platzhalterzeilen 8 px hoch, Feld `h=44`, Status-Chip `w=112 h=26 rx=13`. Siegel: weißer Kreis
`r=27` auf der oberen rechten Ecke, Schild-Icon 30 px.

**Person:** weißer Kreis `r=54`, Icon 56 px (Navy = Erfasser, Teal = Kontrolle), Check-Badge
`r=14` Teal mit weißem Haken (16 px), Label 12,5/600 darunter (Baseline `cy+80`).

**Hinweisbox:** `w=785 h=100 rx=12`, Akzentbalken `5 × 54` bei x=60, Icon-Kreis `r=27` weiß bei
cx=112, Text ab x=155.

**Kernaussagen:** zwei Spalten bei x=45 und x=455.

Muster für den Hero: Prinzip = zentrales Objekt mit zwei Akteuren und Pfeilen; Gegenüberstellung
= zwei Karten links/rechts, Farbe = Rolle; Regel = Hinweisbox mit Uhr- oder Schloss-Icon.

## 16:9 (1280 × 720)

Kopf links, Hero rechts (x 690–1230, y 45–225), Rollenkarten **in einer Zeile** (y 240, h 112,
w 570, x 55 und 655), Kernaussagen entfallen (Inhalt in die Hinweisbox), Schrift 10–15 % kleiner.

| Element | Maß |
| --- | --- |
| H1 / Untertitel / Lead | Baseline 110 (46/800) / 146 (22/600) / 173 (15) |
| Sektions-Titel | Baseline 392, 26/800 |
| Schritt-Kreise / Icons | cy 434 r 19 / 40 px bei y 414 |
| Schritt-Titel / Text | Baseline 478 (14,5) / 499, 515 (12,5) |
| Hinweisbox | y 536, h 90 |
| Footer | Linie 660, Text 686 / 706 |

5 Blöcke + Footer passen nicht ins Querformat: zwei Folien bauen.

## n Schritte

Mitten nach `formate.md` (`mitte(i) = 45 + 785 · (2i+1) / (2n)`):

| n | Mitten | Nummernkreis cx (−26) | Icon x (+2) | Chevrons |
| --- | --- | --- | --- | --- |
| 4 | 143 / 339 / 536 / 732 | 117 / 313 / 510 / 706 | 145 / 341 / 538 / 734 | 241 / 437 / 634 |
| 3 | 176 / 437 / 699 | 150 / 411 / 673 | 178 / 439 / 701 | 307 / 568 |
| 2 | 241 / 634 | 215 / 608 | 243 / 636 | 437 |

Chevron-x = Mittelwert der Nachbarmitten. Bei 3 Schritten höchstens 2 Zeilen Beschreibung.

## Reduktionsleiter

1. Kernaussagen entfernen
2. Hinweisbox auf eine Textzeile
3. Eine Rollenkarte entfernen, die andere auf volle Breite
4. 4 → 3 Schritte
5. Auf 16:9 wechseln
