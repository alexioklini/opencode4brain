# Zyklus, Kreislauf

Abläufe, Zustände und Verzweigungen zeichnet `diagramm.py` (Teil A des Skills), nicht von Hand.

## Zyklus / Kreislauf (3–6 Stationen)

```
winkel(i) = −90° + i · 360° / n
x(i) = cx + R · cos(winkel)       y(i) = cy + R · sin(winkel)
```

- Station: Kreis `r=44–56` Navy, die hervorgehobene Teal; Icon weiß; Titel 15/700 und Text 13 außen neben der Station (rechts der Mitte `start`, links `end`).
- Bögen zwischen den Stationen auf dem Kreis R: `M x_a y_a A R R 0 0 1 x_b y_b` mit
  `marker-end`. Start bei winkel(i) + d, Ende bei winkel(i+1) − d, d = (r_station + 12) / R
  (Bogenmaß), Punkte mit denselben cos/sin-Formeln.
- In der Mitte: Kernaussage 22/800 Navy oder Icon im hellen Kreis `r = R − 90`, Fläche `#eff7f7`.
- Beispiel Quadrat: cx=540, cy=610, R=250, n=4 → Stationen (540,360) (790,610) (540,860) (290,610).
