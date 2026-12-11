# Prozess, Ablauf, Zyklus

Ein Prozess hat Schritte (Boxen), Verbinder (Pfeile) und höchstens eine Entscheidung pro Ebene.
Kurzer linearer Ablauf in einem Onepager: `onepager.md` (Schritt-Kette).

## Linear

- Waagerecht (bis 5 Schritte, 16:9 / A4 quer): Boxen nach Spaltenformel (`formate.md`) mit Lücke
  g = 40–50 für die Pfeile. Box `h=110–140 rx=12`, Karte blau; Nummernkreis `r=18` `#e2f1f3`
  oben links (cx = x+30, cy = y+30), Icon 34 px rechts daneben, Titel 16/700, Text 13,5 (≤ 3 Zeilen).
- Pfeil: Linie von Boxrand + 6 bis nächste Box − 8, `stroke="#9dbecb" stroke-width="2"`
  `marker-end="url(#arrow)"` auf Box-Mitte-y.
- Senkrecht (6–8 Schritte, Hochformat): Boxen volle Breite, `h=64–80`, Abstand 28, Pfeil mittig
  dazwischen. Mehr als 8 Schritte: in Phasen gruppieren (Pill als Phasen-Titel).
- Der Schritt, um den es geht (Ergebnis, Freigabe), als Karte teal; alle anderen Karte blau.

## Mit Verzweigung

- Entscheidung als Raute: Quadrat 96 × 96, `transform="rotate(45 cx cy)"`, Fläche weiß, Rand
  Teal 2 px, Frage 13/700 Navy (höchstens 2 kurze Zeilen, ≤ 12 Zeichen je Zeile) mittig.
- Ausgänge rechtwinklig (`path d="M… H… V…"`), Beschriftung „ja"/„nein" 12,5/700 Teal dunkel
  direkt am Ausgang. Der Hauptweg läuft gerade weiter, der Nebenweg zweigt ab.
- Zusammenführung: Pfeil auf die Box-Mitte des gemeinsamen Schritts. Pfeile kreuzen sich nie;
  sonst Boxen umsortieren.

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
