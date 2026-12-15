# Hex: Messung Sprache zu Text

Vergleich von [Hex](https://anoma.ly/hex/) (`hex transcribe`, Modelle auf dem Gerät) mit dem Weg,
den Übersetzungen heute geht (`ue_sprache.py`, faster-whisper small int8), auf beiden Test-VMs.

- `daten/f01–f15.wav`: 15 deutsche Sätze verschiedener Sprecher aus dem FLEURS-Datensatz
  (google/fleurs, de_de dev, CC BY 4.0), 16 kHz mono; `b1–b3.wav`: Bank-Sätze mit Zahlen,
  Beträgen und IBAN, mit Piper (Stimme Thorsten) gesprochen; `ref.json`: der richtige Text.
- `messen.py` baut daraus `lang.wav` (alle f-Dateien, gut 3 Minuten), wandelt jede Datei mit
  jedem Weg um und schreibt Zeit und Wortfehlerrate (WER) als JSON.
