# Karte / Standortliste (nur schematisch)

Keine Länder- oder Stadtumrisse aus dem Gedächtnis zeichnen – sie werden falsch. Die Karte ist ein
Schema: Standorte als Punkte in richtiger relativer Lage, dazu eine Liste.

## Lage aus Koordinaten

Bekannte Längen/Breiten (λ, φ in Grad) der Standorte, Bereich x0…x1, y0…y1 (Plot, Seitenverhältnis
beibehalten):

```
k    = cos(mittlere Breite)                     z. B. 48° → 0,67
x    = x0 + (λ − λ_min) · k · s
y    = y0 + (φ_max − φ) · s
s    = min( (x1 − x0) / ((λ_max − λ_min) · k),  (y1 − y0) / (φ_max − φ_min) )
```

Nur Koordinaten verwenden, die sicher sind; sonst nach Region gruppiert als Liste ohne Karte.

## Gestaltung

- Hintergrund des Plots: Fläche `#eff7f7` `rx=12`, darauf optional ein dezentes Punktraster
  (`circle r=1.5 fill="#d8e5ec"`, Abstand 24) als „Landfläche"-Andeutung.
- Standort: Kreis `r=8` Teal mit 3-px-Rand weiß, Hauptsitz `r=12` Navy; Name 13/700 Navy rechts
  daneben (Kollision: links oder darüber), Zusatz 12,5 Meta.
- Verbindungen (Lieferwege, Zuständigkeiten): gebogene Linien `Q`-Pfad, `#9dbecb` 2 px, gestrichelt.
- Standortliste daneben oder darunter: Nummer im Kreis (`r=12` `#e2f1f3`) = Nummer auf der Karte,
  Name 14/700, Adresse/Rolle 13. Bei mehr als 12 Standorten: nach Region gruppieren.
