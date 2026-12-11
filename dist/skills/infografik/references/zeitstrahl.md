# Zeitstrahl

Beispiel: `assets/beispiel-zeitstrahl-quer.svg` (16:9, 5 Meilensteine, Legende).

## Waagerecht (bis 6 Punkte; 16:9, A4 quer)

- Achse bei y_a, von x_a0 bis x_a1 (je ≈ 120 px innerhalb des Rands, damit die Karten am Rand
  Platz haben). Punkte: `x(i) = x_a0 + i · (x_a1 − x_a0) / (n − 1)`.
- Erledigt bis jetzt: Linie Teal 4 px; Rest gestrichelt `#9dbecb` 3 px `stroke-dasharray="2 8"`
  `stroke-linecap="round"`.
- Punkt erledigt: Kreis `r=15` Teal mit weißem Haken 16 px. Laufend: Halo `r=24` `#d9f0ec`, darauf
  Kreis `r=13` weiß mit 4-px-Rand Teal, Karte mit 2-px-Rand Teal. Geplant: Kreis `r=13` weiß,
  3-px-Rand `#9dbecb`, Datum in Meta.
- Datum 16/700 Teal dunkel mittig über dem Punkt (Baseline y_a − 34).
- Karte darunter: Mitte = Punkt, Breite ≤ Punktabstand − 30, oben y_a + 45, `rx=12`, weiß,
  Schatten. Titel 17/700 (Baseline +38), Text 14 mittig, höchstens 2 Zeilen à 20 px.
- Legende (erledigt / läuft / geplant) links unter den Karten, Kreise r=7–8, Text 13,5.

Beispiel 16:9: x_a0=175, x_a1=1105, n=5 → Abstand 232,5, Kartenbreite 214, y_a=300.

## Senkrecht (mehr als 6 Punkte; Hochformat)

Achse bei x = M + 90, Punkte von oben nach unten im festen Abstand 70–110. Datum links
rechtsbündig (x = Achse − 30), Titel und Text rechts ab Achse + 30. Abschnitte (Jahre) als
Pill auf der Achse.

## Regeln

- Zeitliche Abstände nur proportional zeichnen, wenn der Nutzer es braucht; sonst gleiche
  Abstände (übersichtlicher). Proportional: `x = x_a0 + (t − t_start) / (t_ende − t_start) · (x_a1 − x_a0)`.
- Nur Daten aus dem Gespräch; „läuft" nur, wenn der Stand bekannt ist, sonst alle gleich (Teal).
