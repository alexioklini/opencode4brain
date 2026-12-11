/* TAMBAS – getestete Beispielabfragen
   Ausführen mit dem Befehl aus SKILL.md: tambas oq @block.sql
   ACHTUNG: das ist EINE Datei mit mehreren Blöcken. Für "oq @datei" jeweils nur
   einen Block in eine eigene .sql-Datei kopieren (OPENQUERY erlaubt ein Statement).
   Stichtag jeweils über MWAR steuern: '1'..'9' Jan..Sep, 'A' Okt, 'B' Nov,
   'C' Dez, 'N' Jahresabschluss, '' laufender Stand.
   DB2 for i: Listen mit ", " (Leerzeichen), kein TOP, "$"-Felder in "". */

/* ------------------------------------------------------------------
   1) Welche Schnappschüsse gibt es und wie groß sind sie?
   ------------------------------------------------------------------ */
SELECT K.MWKSMWAR AS MWAR, COUNT(*) AS POSITIONEN
FROM   H010DTA.MWKS K
WHERE  K.MWKSMWAR IN ('B', 'C', 'N', '')
GROUP  BY K.MWKSMWAR
ORDER  BY K.MWKSMWAR;

/* ------------------------------------------------------------------
   2) Bilanzwirksame Aktiva nach AccountPool-Position (Anker: 320 / 286,2 Mio)
   ------------------------------------------------------------------ */
SELECT K.MWKSACPS                                   AS ACCP_POSITION,
       COUNT(*)                                     AS ANZAHL,
       COUNT(DISTINCT K.MWKSKTEI)                   AS GEGENPARTEIEN,
       ROUND(SUM(-S.MWSAAKTL) / 1000000.0, 2)       AS MIO_EUR
FROM   H010DTA.MWKS K
JOIN   H010DTA.MWSA S
       ON   S.MWSAMWAR = K.MWKSMWAR
       AND  S.MWSAIKTN = K.MWKSIKTN
       AND  S.MWSAKONT = K.MWKSKONT
       AND  S.MWSAIWKN = K.MWKSIWKN
       AND  S.MWSAIDPN = K.MWKSIDPN
       AND  S.MWSARFNR = K.MWKSRFNR
       AND  S.MWSAKEY1 = K.MWKSKEY1
       AND  S.MWSAKEY2 = K.MWKSKEY2
WHERE  K.MWKSMWAR = 'B'
  AND  (   (S.MWSAAKTL < 0 AND K.MWKSACPS LIKE 'A%')
        OR (S.MWSAAKTL > 0 AND K.MWKSACPH LIKE 'A%'))
GROUP  BY K.MWKSACPS
ORDER  BY MIO_EUR DESC;

/* ------------------------------------------------------------------
   3) Aktiva nach ESVG-Sektor der Gegenpartei
   ------------------------------------------------------------------ */
SELECT P.MWPSESVG                                   AS ESVG_SEKTOR,
       COUNT(*)                                     AS POSITIONEN,
       COUNT(DISTINCT K.MWKSKTEI)                   AS GEGENPARTEIEN,
       ROUND(SUM(-S.MWSAAKTL) / 1000000.0, 2)       AS MIO_EUR
FROM   H010DTA.MWKS K
JOIN   H010DTA.MWSA S
       ON   S.MWSAMWAR = K.MWKSMWAR
       AND  S.MWSAIKTN = K.MWKSIKTN
       AND  S.MWSAKONT = K.MWKSKONT
       AND  S.MWSAIWKN = K.MWKSIWKN
       AND  S.MWSAIDPN = K.MWKSIDPN
       AND  S.MWSARFNR = K.MWKSRFNR
       AND  S.MWSAKEY1 = K.MWKSKEY1
       AND  S.MWSAKEY2 = K.MWKSKEY2
JOIN   H010DTA.MWPS P
       ON   P.MWPSIPID = K.MWKSKTEI
       AND  P.MWPSEBNE = ''
       AND  P.MWPSMWAR = K.MWKSMWAR
WHERE  K.MWKSMWAR = 'B'
  AND  (   (S.MWSAAKTL < 0 AND K.MWKSACPS LIKE 'A%')
        OR (S.MWSAAKTL > 0 AND K.MWKSACPH LIKE 'A%'))
GROUP  BY P.MWPSESVG
ORDER  BY MIO_EUR DESC;

/* ------------------------------------------------------------------
   4) Kreditforderungen mit Fälligkeit im Jahr 2027
   ------------------------------------------------------------------ */
SELECT K.MWKSKRNR                                   AS KREDITNUMMER,
       K.MWKSKTEI                                   AS GEGENPARTEI_ID,
       K.MWKSACPS                                   AS ACCP_POSITION,
       K.MWKSBISJ * 10000 + K.MWKSBISM * 100 + K.MWKSBIST AS FAELLIGKEIT,
       S.MWSAAKTL                                   AS SALDO_EUR,
       S.MWSAKWDB                                   AS KURSWERT_EUR
FROM   H010DTA.MWKS K
JOIN   H010DTA.MWSA S
       ON   S.MWSAMWAR = K.MWKSMWAR
       AND  S.MWSAIKTN = K.MWKSIKTN
       AND  S.MWSAKONT = K.MWKSKONT
       AND  S.MWSAIWKN = K.MWKSIWKN
       AND  S.MWSAIDPN = K.MWKSIDPN
       AND  S.MWSARFNR = K.MWKSRFNR
       AND  S.MWSAKEY1 = K.MWKSKEY1
       AND  S.MWSAKEY2 = K.MWKSKEY2
WHERE  K.MWKSMWAR = 'B'
  AND  K.MWKSACPS = 'ABB'
  AND  K.MWKSBISJ * 10000 + K.MWKSBISM * 100 + K.MWKSBIST
       BETWEEN 20270101 AND 20271231
ORDER  BY FAELLIGKEIT;

/* ------------------------------------------------------------------
   5) Sicherheiten je Konto (BG kann je Schlüssel mehrere Zeilen liefern)
   ------------------------------------------------------------------ */
SELECT V.MWVSIKTN                                   AS KONTO_IKTN,
       V.MWVSBGIP, V.MWVSBGCD, V.MWVSBGLN,
       V.MWVSBGZP                                   AS ZUORDNUNG_PROZENT,
       G.BGART                                      AS BESICHERUNGSART,
       G.BGARTI                                     AS ART_IMMOBILIE,
       G.BGWERT                                     AS WERT,
       G.BGMWBT                                     AS MELDEWESEN_BETRAG,
       G.BGPLZ, G.BGORT
FROM   H010DTA.MWVS V
LEFT   JOIN H010DTA.BG G
       ON   G.BGIPID = V.MWVSBGIP
       AND  G.BGCD = V.MWVSBGCD
       AND  G.BGBGLN = V.MWVSBGLN
       AND  G."BG$AKT" = 'J'
WHERE  V.MWVSMWAR = 'B'
  AND  V.MWVSBGIP > 0;

/* ------------------------------------------------------------------
   6) Tabellen einer Bibliothek finden (Katalog)
   ------------------------------------------------------------------ */
SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE, TABLE_TEXT
FROM   QSYS2.SYSTABLES
WHERE  TABLE_SCHEMA = 'H010DTA'
  AND  (UPPER(TABLE_NAME) LIKE '%MAUS%' OR UPPER(TABLE_TEXT) LIKE '%MAUS%')
ORDER  BY TABLE_NAME;

/* ------------------------------------------------------------------
   7) Felder einer Tabelle mit deutscher Beschreibung finden
   ------------------------------------------------------------------ */
SELECT COLUMN_NAME, DATA_TYPE, LENGTH, COLUMN_TEXT
FROM   QSYS2.SYSCOLUMNS
WHERE  TABLE_SCHEMA = 'H010DTA'
  AND  TABLE_NAME = 'MWKS'
  AND  (UPPER(COLUMN_NAME) LIKE '%KTEI%' OR UPPER(COLUMN_TEXT) LIKE '%EIGNER%')
ORDER  BY ORDINAL_POSITION;

/* ------------------------------------------------------------------
   8) OPENQUERY-Ergebnis auf dem SQL Server weiterverarbeiten
   Nur mit `query`, nicht mit `oq` (mehrere Statements, Temp-Tabelle).
   ------------------------------------------------------------------ */
-- SELECT * INTO #trx
-- FROM OPENQUERY(<linked>,
--   'SELECT MWKSKTEI, MWKSACPS, MWSAAKTL
--      FROM H010DTA.MWKS K JOIN H010DTA.MWSA S
--        ON S.MWSAMWAR = K.MWKSMWAR AND S.MWSAIKTN = K.MWKSIKTN
--       AND S.MWSAKONT = K.MWKSKONT AND S.MWSAIWKN = K.MWKSIWKN
--       AND S.MWSAIDPN = K.MWKSIDPN AND S.MWSARFNR = K.MWKSRFNR
--       AND S.MWSAKEY1 = K.MWKSKEY1 AND S.MWSAKEY2 = K.MWKSKEY2
--     WHERE K.MWKSMWAR = ''B''');
-- SELECT TOP 10 * FROM #trx ORDER BY MWSAAKTL;
