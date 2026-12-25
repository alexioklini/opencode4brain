# Diagramme: Balken, Linie, Kreis/Donut, gestapelt

Beispiel: `assets/beispiel-balken-quadrat.svg` (Quadrat, 4 Balken, Hinweisbox). Werte nur aus dem
Gespräch; jede Koordinate aus dem Wert rechnen, nicht schätzen.

## Zeichenfläche

Plotbereich: links x0, rechts x1, Nulllinie y0 (unten), Oberkante y1. Links 70–90 px für die
Achsenbeschriftung frei lassen, unten 40 px für die Kategorien.

**Achsen-Maximum** = größter Wert aufgerundet auf 1, 2, 2,5 oder 5 × 10ᵏ. 4–5 Gitterlinien
(`#d8e5ec`, `stroke-dasharray="4 6"`), Beschriftung 14 px Meta rechtsbündig bei x0−15,
Baseline Linie+5. Balken beginnen immer bei 0.

```
y(v) = y0 − v / max · (y0 − y1)
```

## Farben der Reihen

1. Teal `#0f8b8d` (hervorgehobener Wert oder erste Reihe) · 2. Navy `#123a54` · 3. Meta `#5c8398`
· 4. Teal hell `#87c5c6` · Rest/„Sonstige" `#b8cfdb`. Bei einer Reihe: alle Balken `#b8cfdb`, nur
der wichtige (meist der letzte) in Teal. Andere Palette: Akzent, Ink, Meta, Akzent mit 50 % Weiß.
Mehr als 5 Kategorien in Kreis/Stapel: kleine zu „Sonstige" zusammenfassen.

## Balken (senkrecht)

```
slot = (x1 − x0) / n        breite = 0,6 · slot
x(i) = x0 + i · slot + 0,2 · slot
höhe = v / max · (y0 − y1)  y = y0 − höhe
```

`rect rx=10`; Wert 22/700 mittig über dem Balken (Baseline y−14), Kategorie 16/600 mittig
unter der Nulllinie (Baseline y0+34). Nulllinie `#9dbecb` 2 px über alles.

Beispiel (Quadrat): x0=150, x1=1020, y0=800, y1=270, max 2500, n=4 → slot 217,5, breite 130,5.
Wert 1240: höhe = 1240/2500 · 530 = 262,9, y = 537,1, x(0) = 193,5.

**Waagerecht** (lange Kategorienamen, > 6 Kategorien): gleiche Formeln mit vertauschten Achsen;
Name links rechtsbündig, Wert rechts neben dem Balken; Zeilenhöhe 36–48, Balken 60 % davon.

**Gruppiert** (2 Reihen): je Slot zwei Balken à 0,3 · slot nebeneinander, Lücke 4; Legende über
dem Plot (Kreis r=7 + Text 13,5).

## Gestapelt

Segmente je Balken von unten aufaddieren: Segment k beginnt bei y0 − Summe(davor)/max · (y0−y1).
Zwischen Segmenten 2 px weiße Fuge (`stroke="#ffffff" stroke-width="2"`), nur das oberste Segment
mit `rx`. 100-%-Stapel waagerecht: breite_k = anteil_k · (x1 − x0). Segmentwert innen nur, wenn
das Segment ≥ 28 px hoch bzw. breit ist; sonst weglassen und die Legende tragen lassen.

## Linie

```
x(i) = x0 + i · (x1 − x0) / (n − 1)
y(v) = y0 − (v − min) / (max − min) · (y0 − y1)      min meist 0
```

`<polyline points="x,y x,y …" fill="none" stroke="#0f8b8d" stroke-width="3" stroke-linejoin="round"/>`;
Punkte `r=6` weiß mit 3-px-Rand der Reihenfarbe; der letzte `r=8` und mit seinem Wert beschriftet. Optionale Fläche:
gleiche Punkte plus `x1,y0 x0,y0` als `polygon` mit einem senkrechten `linearGradient` der Reihenfarbe
(`stop-opacity` oben 0.3, unten 0.03).

Beispiel: x0=150, x1=1020, y0=800, y1=270, Werte 12/18/15/24, max 30 → x = 150/440/730/1020,
y = 588/482/535/376.

## Kreis / Donut

Jedes Segment ein `circle` mit Strich; Start oben, im Uhrzeigersinn:

```
U = 2 · π · r                 L_k = anteil_k · U − 4   (4 = Fuge)
S_k = Summe der Anteile davor · U
<g transform="rotate(-90 cx cy)" fill="none" stroke-width="w">
  <circle cx cy r stroke="Farbe" stroke-dasharray="L_k U" stroke-dashoffset="−S_k"/>
</g>
```

Beispiel: cx=540, cy=560, r=170, w=56, Anteile 45/30/25 % → U = 1068,14;
dasharray 476,66 / 316,44 / 263,04, dashoffset 0 / −480,66 / −801,10.

Mitte: Hauptwert 40/800 Navy, darunter Label 14 Meta. Beschriftung außen am Segment-Mittelwinkel
`m = 360° · (Summe davor + anteil/2)`: `x = cx + (r + w/2 + 24) · sin m`,
`y = cy − (r + w/2 + 24) · cos m` (`text-anchor` rechts der Mitte `start`, links `end`).
Kreis (ohne Loch): r = R/2 und `stroke-width` = R. Höchstens 5 Segmente.
