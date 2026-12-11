# Pyramide und Trichter

## Pyramide (3–5 Stufen)

Grundbreite W_b, Gesamthöhe H_p, Spitze bei (cx, y_top), k Stufen, Lücke 6:

```
h      = (H_p − (k − 1) · 6) / k
y_o(i) = y_top + i · (h + 6)            i = 0 (Spitze) … k−1
breite(y) = W_b · (y − y_top) / H_p      (Breite an der Höhe y)
Stufe i: polygon cx−b_o/2,y_o  cx+b_o/2,y_o  cx+b_u/2,y_u  cx−b_u/2,y_u
         mit y_u = y_o + h, b_o = breite(y_o), b_u = breite(y_u)
```

Die Spitze (i = 0) ist ein Dreieck (b_o = 0). Farben von oben: Teal, dann Navy-Töne
`#123a54`, `#35617a`, `#5c8398`, `#b8cfdb` (oder umgekehrt, wenn die Basis wichtig ist).
Text weiß 15/700 mittig, wenn die Stufe an der Textstelle breit genug ist
(Zeichen × 0,55 × 15 + 30 ≤ breite); sonst rechts außerhalb mit Linie `#9dbecb` zur Stufe und
Text in Navy. Erklärung je Stufe rechts (13–14, ≤ 2 Zeilen), linksbündig auf einer Kante.

Beispiel 16:9: cx=380, y_top=190, H_p=420, W_b=560, k=4 → h=100,5;
Stufe 1: y 296,5–397, Breite 142–276.

## Trichter (3–6 Stufen)

Gleiche Höhenformel, Breite nimmt nach unten ab bis zur Mindestbreite W_min (≈ 0,25 · W_b):

```
breite(y) = W_b − (W_b − W_min) · (y − y_top) / H_p
```

Stufen als Trapeze wie oben, oberste Teal-hell `#87c5c6`, dann zunehmend dunkler bis Navy unten
(Ergebnis). Wert je Stufe (Anzahl, %) groß 18/800 weiß mittig, Label rechts außen. Breiten nicht
proportional zu den Werten zeichnen (wirkt falsch); die Zahlen tragen die Aussage.
