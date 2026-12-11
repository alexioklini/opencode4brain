# Formate und Raster

Vier Formate, ein System. Das Raster folgt der Breite: Rand, Spalten und Kopf/Fuß stehen fest,
der Inhalt füllt den Bereich dazwischen. Farben, Typo-Verhältnisse und Bausteine bleiben gleich
(`design-system.md`).

## Kopf und Fuß je Format

| | Hochformat | 16:9 | Quadrat | A4 quer |
| --- | --- | --- | --- | --- |
| Größe | 875 × 1085 | 1280 × 720 | 1080 × 1080 | 1123 × 794 |
| Rand (links/rechts) | 45 | 55 | 60 | 55 |
| Inhaltsbreite B | 785 | 1170 | 960 | 1013 |
| Pill y | 28 | 30 | 45 | 35 |
| H1 Größe / Baseline | 52 / 108 | 40 / 104 | 48 / 128 | 40 / 108 |
| Untertitel Größe / Baseline | 24 / 148 | 20 / 138 | 22 / 166 | 20 / 142 |
| Lead Baseline (optional) | 178 | – | 196 | – |
| Inhalt ab y | 205 | 170 | 230 | 175 |
| Footer-Linie y | 990 | 660 | 985 | 722 |
| Footer-Baselines | 1022 / 1044 | 686 / 706 | 1017 / 1039 | 750 / 770 |
| Beispiel | `beispiel-4-augen.svg` | `beispiel-zeitstrahl-quer.svg` | `beispiel-balken-quadrat.svg` | `beispiel-organigramm-a4-quer.svg` |

Ohne Pill rückt alles bis „Inhalt ab" um 30 nach oben. Langer Titel: H1 kürzen; erst wenn das
nicht geht, eine Stufe kleiner (52 → 44, 48 → 40, 40 → 34). Nie zweizeilig in 16:9.

Hochformat-Höhe ist frei: Höhe = letzte Footer-Baseline + 41. Weniger Inhalt → Blöcke nach oben
rücken, Footer mitziehen, Höhe neu berechnen; nicht unten Leerraum stehen lassen. Die anderen
Formate haben feste Größen: Inhalt im Bereich zwischen „Inhalt ab" und Footer-Linie − 30 vertikal
mittig verteilen.

## Spalten

Für n gleiche Spalten mit Lücke g (15–34) in der Inhaltsbreite B ab Rand M:

```
breite  = (B − (n − 1) · g) / n
x(i)    = M + i · (breite + g)          i = 0 … n−1
mitte(i)= x(i) + breite / 2
```

Beispiel A4 quer, n = 3, g = 34: breite = (1013 − 68) / 3 = 315, x = 55 / 404 / 753,
Mitten 212,5 / 561,5 / 910,5.

Für Elemente ohne Kasten (Schritte, Meilensteine) gleich verteilte Mitten:
`mitte(i) = M + B · (2i + 1) / (2n)`.

## Abstände

- Zwischen Blöcken 25–35 px, innerhalb eines Blocks 8–20 px.
- Zu viel Inhalt: Blöcke streichen (Hinweisbox, Kernaussagen, Lead), Spalten reduzieren oder in
  ein größeres Format wechseln; mehr Stoff → zwei Grafiken. **Nie** Abstände stauchen oder Schrift
  verkleinern; der Rhythmus macht den Stil aus.
- Wofür welches Format: Hochformat für Aushang und Intranet, 16:9 für Folien, Quadrat für Kacheln
  und Social Media, A4 quer für Druck, breite Abläufe und Organigramme.
