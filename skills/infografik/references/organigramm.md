# Organigramm / Hierarchie

Beispiel: `assets/beispiel-organigramm-a4-quer.svg` (A4 quer, Leitung, 3 Bereiche, je 3 Teams).

## Aufbau

- **Ebene 0** (Leitung): eine Box mittig, `w=300–340 h=72 rx=12`, Fläche Navy, Titel 17/700
  weiß, Unterzeile 13 `#d9f0ec`, Icon-Kreis Teal `r=22` links. Schatten.
- **Ebene 1** (Bereiche): Spalten nach `formate.md` (n = Zahl der Bereiche, g = 24–34),
  `h=84`, Karte blau; die hervorgehobene Einheit Karte teal. Icon-Kreis `r=26` links
  (Navy bzw. Teal), Titel 18/700, Unterzeile 13,5.
- **Ebene 2** (Teams): unter jedem Bereich als Liste: Boxen weiß, Rand `#dbe8ef`, `h=42 rx=10`,
  eingerückt um 46, Abstand 12; Text 14 Navy ab +18.
- Höchstens 3 Ebenen, höchstens 5 Boxen in Ebene 1 (Hochformat 3). Mehr: zweite Grafik je Bereich.

## Verbinder

`<g fill="none" stroke="#9dbecb" stroke-width="2">`, nur rechte Winkel:

```
mitte_y = (unterkante_oben + oberkante_unten) / 2
M cx_eltern unterkante V mitte_y                          (von oben)
M cx_kind_erstes oberkante V mitte_y H cx_kind_letztes V oberkante   (Querbalken)
M cx_kind_i mitte_y V oberkante                           (weitere Kinder)
```

Ebene 2: senkrechte Linie bei x_bereich + 26 von der Bereichs-Unterkante bis zur Mitte der
letzten Team-Box, je Team ein Strich `H x_bereich + 46`.

Kinder unter einem einzelnen Elternteil zentrieren: Gesamtbreite = k · w + (k − 1) · g,
erstes x = cx_eltern − Gesamtbreite / 2.

## Regeln

- Nur Rollen oder Einheiten, keine Personennamen, wenn der Nutzer sie nicht nennt.
- Stab-/Querschnittsfunktion: Box seitlich der Leitung, mit gestrichelter Linie angebunden.
