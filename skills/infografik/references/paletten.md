# Farbpaletten

Ein Layout, vier Anstriche. Getauscht werden **nur** Farbwerte – nie Struktur,
Größen oder Icon-Stil. Vollständig umgefärbtes Beispiel:
`assets/variante-palette-bordeaux.svg`.

## Rollen (Standard „Navy & Teal“)

| Rolle | Standard | Salbei & Anthrazit | Bordeaux & Sand | Marine & Ocker |
| --- | --- | --- | --- | --- |
| Ink (Überschrift, Icons) | `#123a54` | `#22322c` | `#3a2430` | `#16324f` |
| Schatten (`flood-color`) | `#0b2b40` | `#101a16` | `#241019` | `#0a1b2b` |
| Akzent | `#0f8b8d` | `#3f7d61` | `#a04052` | `#b07a22` |
| Akzent hell (Verlaufsende) | `#12a0a1` | `#4c8f70` | `#b04b5d` | `#c08a30` |
| Akzent dunkel (Text auf hell) | `#0d7a72` | `#2f6350` | `#8a3343` | `#8a5b12` |
| Fließtext | `#35617a` | `#3d5a52` | `#5c4350` | `#35526b` |
| Schritttext | `#3f6d82` | `#4a665d` | `#6a4f5b` | `#42607a` |
| Meta / Labels / Footer | `#5c8398` | `#6d867c` | `#8a7380` | `#6b8496` |
| Karte A | `#e4eef9` | `#e8eef0` | `#f4ece3` | `#e6eef6` |
| Karte A Rand | `#cfe1f0` | `#d3e0e3` | `#e6d8c9` | `#d0dfec` |
| Karte B | `#d9f0ec` | `#dfeee6` | `#f1dcdf` | `#f6e9d6` |
| Karte B Rand | `#c2e6df` | `#c6e0d3` | `#e3c4c8` | `#e8d3b4` |
| Hinweisfläche | `#eff7f7` | `#eff6f1` | `#f8f0ee` | `#f8f3ea` |
| Hinweisrand | `#dceceb` | `#dbe9e2` | `#e9dad6` | `#ebdcc4` |
| Hintergrund-Verlauf (Ende) | `#eef6f8` | `#f1f7f3` | `#f9f3f1` | `#f5f8fb` |
| Deko-Kreise | `#e7f3f4` / `#dbeef1` | `#e8f2ec` / `#eaf1ee` | `#f0e3de` / `#f2e6e3` | `#e6eef6` / `#f0f5fa` |
| Trennlinie Footer | `#d8e5ec` | `#dbe6e0` | `#e6d7d2` | `#d8e3ee` |

## Restliche Tints ableiten

Feine Flächen (Platzhalterzeilen `#dfeaf1`, Eingabefeld `#f2f7fa`,
Status-Chip `#d7f0eb`, Nummernkreis `#e2f1f3`, Chevrons `#a9c6d2`,
gestrichelte Pfeile `#9dbecb`) werden **nicht** einzeln definiert, sondern
abgeleitet:

- helle Fläche = zugehörige Karten-/Akzentfarbe mit **90–95 % Weiß** gemischt
- Linien/Pfeile = Mischung aus Randfarbe und Meta-Farbe (ca. 50 / 50)

Referenz für die richtige Wirkung: die Bordeaux-Datei enthält alle Ableitungen.

## Regeln

1. **Zwei Farbtöne pro Grafik.** Ink + Akzent. Kein dritter Ton, auch nicht in
   den Icons.
2. **Weiße Icons auf Akzent** brauchen mindestens 3:1 Kontrast. Ocker
   (`#b07a22`) liegt darunter → im Kopfbalken (9,5 px Schrift) Ink verwenden
   oder den Akzent auf `#8a5b12` abdunkeln.
3. **Kleiner Text auf Akzent** (Kopfbalken „WERTPAPIER-ORDER“, Chip) braucht
   4,5:1. Im Zweifel: Akzentfläche heller machen und Akzent-dunkel als Schrift.
4. **Logik beibehalten:** Karte A = neutrale/kühle Fläche, Karte B = die
   Akzentfarbe in hell. Nicht beide Karten bunt.
5. **Keine Palette mischen.** Wenn eine Grafik in Bordeaux läuft, sind auch
   Deko-Kreise, Pfeile und Footer-Linie bordeaux.
6. Nach dem Umfärben **neu rendern** und prüfen, ob irgendwo noch der alte
   Hex-Wert steht (Suche nach `#0f8b8d` bzw. `#123a54`).

## Wofür welche Palette

| Palette | Wirkung | Passt zu |
| --- | --- | --- |
| Navy & Teal | sachlich, modern | Standard, Compliance, Produkt, IT |
| Salbei & Anthrazit | ruhig, natürlich | HR, Nachhaltigkeit, Gesundheit |
| Bordeaux & Sand | klassisch, seriös | Recht, Revision, Steuern, Vorstand |
| Marine & Ocker | kräftig, aktiv | Vertrieb, Marketing, Energie |

Palette in einem Satz festhalten (z. B. „im Bordeaux-Schema“), damit mehrere
Grafiken einer Reihe zusammenpassen.
