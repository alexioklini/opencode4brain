# TAMBAS catalog notes

Stand: 10.12.2026, verifiziert read-only über den SQL Server und Linked Server der Zugangsdaten.

## Access

| | |
|---|---|
| SQL Server | aus den Zugangsdaten, Datenbank `inbound` |
| Kernbank | TAMBAS auf IBM i, Linked Server aus den Zugangsdaten (Provider `IBMDASQL`) |
| Query form | `SELECT * FROM OPENQUERY(<linked>, '<DB2-SQL>')` |
| Zugangsdaten | in Brain Agent unter Skills → TAMBAS → Zugangsdaten, nur auf dem Gerät |
| Rechte | read-only; der User sieht in SQL Server nur `inbound`, `master`, `msdb`, `tempdb` |

Der Befehl aus SKILL.md kapselt das OPENQUERY und verdoppelt die Single Quotes. `query` läuft nur auf dem SQL Server, `oq` auf TAMBAS.

## Katalog (IBM i)

| Katalog | Inhalt |
|---|---|
| `QSYS2.SYSSCHEMAS` | Bibliotheken, `SCHEMA_TEXT` = Beschreibung |
| `QSYS2.SYSTABLES` | Tabellen/Physical Files; `TABLE_TYPE` `P` = Physical File (TAMBAS-Standard), `T` = SQL-Tabelle, `V` = View, `L` = Logical File; `TABLE_TEXT` = deutsche Beschreibung |
| `QSYS2.SYSCOLUMNS` | Spalten; `COLUMN_TEXT` / `COLUMN_HEADING` = deutsche Feldbeschreibung |

Die MAUS-Tabellen sind **Physical Files (`P`)**, nicht `T`. Wer nur `TABLE_TYPE='T'` filtert, findet sie nicht.

## Bibliotheken

| Bibliothek | Inhalt |
|---|---|
| `H010DTA` | Konten, Kredite, Wertpapiere, Sicherheiten, MAUS, KRAU (Produktion) |
| `H000DTA` | zentrale Stammdaten Personen/Kunden |
| `PRD_ALLF`, `TAM0DTA` | Kopien derselben Tabellen – nicht verwenden, außer der Auftrag nennt sie |
| `THOBJ`, `TOBJ` | Objektbibliotheken (Programme/Parameter), keine Meldedaten |

## Tabellen

### `MWKS` – MAUS Konto-Stamm (300 Spalten)

Eine Zeile je Konto/Kredit/Wertpapier-Position und Schnappschuss.

| Feld | Bedeutung |
|---|---|
| `MWKSMWAR` | Monatsschnappschuss (`''` = laufend) |
| `MWKSIKTN`, `MWKSKONT`, `MWKSIWKN`, `MWKSIDPN`, `MWKSRFNR`, `MWKSKEY1`, `MWKSKEY2` | Join-Schlüssel zu `MWSA` |
| `MWKSKTEI` | IPID des Kontoinhabers; bei Wertpapieren der Emittent |
| `MWKSACPS`, `MWKSACPH` | AccountPool-Position Soll/Haben |
| `MWKSKTYP`, `MWKSKZDP` | Kontotyp, Depotkennzeichen |
| `MWKSZASN`, `MWKSFINT` | Bilanzposition, FINREP-Typ |
| `MWKSVON*`, `MWKSBIS*` | Laufzeit von/bis (Jahr, Monat, Tag getrennt) |
| `MWKSERD*`, `MWKSVTB*` | Kontoeröffnung, Vertragsbeginn |
| `MWKSKZHP`, `MWKSKDER`, `MWKSKZTF`, `MWKSKZKR`, `MWKSKZLM` | Handelsbuch, Derivat, täglich fällig, Kredit, Lombard |
| `"MWKS$HYP"` | hypothekarisch besichert |
| `MWKSNUT3` | NUTS-3 |
| `MWKSAFS*` | Ausfall seit |
| `MWKSUETA` | Tage überfällig |
| `MWKSIMPM`, `MWKSFINP` | Impairment-Methodik, Performing (beide praktisch leer) |

### `MWSA` – MAUS Konto-Salden

| Feld | Bedeutung |
|---|---|
| `MWSAAKTL` | Saldo EUR, **negativ = Soll = Aktivum** |
| `MWSAAKTS` | Saldo in Kontowährung |
| `MWSAKWDB` | Kurswert EUR |
| `MWSANOMI` | Nominale |
| `MWSAEWBB`, `MWSARUEC` | EWB, Rückstellung |
| `MWSAKUMZ`, `MWSAKUMA` | kumulierte Fair-Value-Änderung, kumulierte Abschreibungen |
| `MWSABELW`, `MWSAIMMW` | Beleihungswert, Wert Immobilie |
| `MWSAPERJ/M/T` | Referenzdatum |

### `MWPS` – MAUS Partner-Stamm

`MWPSIPID` (IPID), `MWPSPSBZ` (Name), `MWPSESVG` (ESVG-Sektor), `MWPSNACE`/`MWPSOENC`, `MWPSNACQ`, `MWPSILND`/`MWPSRLND`, `MWPSLEIC` (LEI), `MWPSFBNR`, `MWPSREFO`, `"MWPS$IOG"`, `"MWPS$MFI"`, `"MWPS$INS"`, `MWPSKMU*` (KMU), `MWPSAFS*`, Adresse. Aktive Zeilen: `MWPSEBNE = ''` und `"MWPS$AKT" = 'J'`.

Enthält personenbezogene Daten (Name, Adresse, SV-Nr., E-Mail). Nur benötigte Spalten abziehen.

### `MWVS`, `BG`, `BGIM`, `KRAU`

- `MWVS`: Konto ↔ Sicherheit (`MWVSIKTN`; `MWVSBGIP/BGCD/BGLN`; `MWVSBGZP` Zuordnung %; `MWVSMISI` Sicherheit ohne Rahmen).
- `BG`: Sicherheit je Kredit (`BGIPID`, `BGCD`, `BGBGLN`, `BGART` B/H/I/L/V, `BGARTI`, `BGWERT`, `BGMWBT`, `BGPLZ`, `BGORT`, `"BG$AKT" = 'J'`).
- `BGIM`: Immobilien-Stamm (`BGIMLFNR`, `BGIMNUT3`, Adresse, `BGIMBAUJ`; EPC `BGIMEUKL`, `BGIMKHWB`, `BGIMKPEB`, `BGIMFEEB`, `BGIMFGEE` – leer).
- `KRAU`: Kredit-Ausfallinfo (`KRAUKZPF`).

## Joins

```
MWKS ↔ MWSA:  MWAR, IKTN, KONT, IWKN, IDPN, RFNR, KEY1, KEY2
MWKS.KTEI = MWPS.IPID  (mit MWPSEBNE = '')
MWVS.BGIP/BGCD/BGLN = BG.BGIPID/BGCD/BGBGLN
```

`BG` liefert mehrere Zeilen je Schlüssel (354 Verknüpfungen → 646 Zeilen). Vor Aggregation bewusst deduplizieren.

## AccountPool-Positionen

| Präfix | Bedeutung |
|---|---|
| `A*` | Aktiva |
| `B*` | Passiva |
| `C*` | außerbilanziell (Rahmen, Garantien) |
| `E*` | Erfolg (P&L) |
| `F*` | Fremdbestand / Depot B |

Kredite stehen doppelt: `KEY1='RA'` + `ACPS='CE'` = Rahmen, `ACPS='ABB'` = Forderung.

Selektion bilanzwirksame Aktiva:

```
(S.MWSAAKTL < 0 AND K.MWKSACPS LIKE 'A%')
OR (S.MWSAAKTL > 0 AND K.MWKSACPH LIKE 'A%')
```

Für GCA das Vorzeichen umkehren (`-MWSAAKTL`).

## Verifizierte Größen (Stichtag 30.11.2026, `MWAR='B'`)

- 320 Positionen, 106 Gegenparteien, 286,2 Mio EUR (Dokumentation: 286,3 – Rundung).
- `MWPS` mit `MWAR='B'` und `MWPSEBNE=''`: 2.505 Zeilen.
- `MWKS` hat 300 Spalten; `MWPS`-Schnappschuss ist monatlich.

## Fehlerbilder

| Meldung | Ursache / Lösung |
|---|---|
| `SQL0104` | Token unerwartet – meist fehlendes Leerzeichen nach dem Komma in einer Liste (`'A', 'B'`) oder Komma als Dezimaltrenner |
| `SQL0206` | Spalte/Global Variable nicht gefunden – Name prüfen mit `columns TABLE --search` |
| `SQL0418` | Parameter/Literal unzulässig – OPENQUERY erlaubt keine Parameter, Werte inline setzen |
| Fehler 7321/7412 | IBM-Fehler ist eingebettet – den inneren `SQL0xxx`-Text lesen |
| leere Menge trotz erwarteter Daten | falscher `MWAR`, fehlendes `MWPSEBNE = ''` oder `TABLE_TYPE` verwechselt (`P` statt `T`) |
| Zeitüberschreitung | Query ohne Schnappschussfilter oder ohne Selektion auf große Rohtabellen; erst `count` mit `--where` |

## Offene Punkte

1. Schnappschuss 31.12.: `C` oder `N`? Am 31.12.2025 existierten beide (16.818 / 16.825 Zeilen) – mit dem Meldewesen klären. Der Lauf ist erst nach dem Monatsausweis im Jänner verfügbar.
2. `BG` → `BGSI`/`BGIM`: kein Schlüssel gefunden; bis zur Klärung Objektadresse aus `BG.BGPLZ/BGORT`.
3. Energieausweis in `BGIM` leer – nacherfassen oder Climcycle-Schätzwerte (`*_Estimate`) verwenden.
4. Wertpapiere: `MWSAAKTL` (Buchwert) oder `MWSAKWDB` (Kurswert) als Bruttobuchwert? Mit Rechnungswesen abstimmen.
5. IFRS-9-Stage (`MWKSIMPM`) leer, `MWKSFINP` kaum befüllt.
6. Abstimmung GCA gegen Bilanzsumme Aktiva / FINREP F 01.01.
