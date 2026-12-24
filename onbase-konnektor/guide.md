# OnBase – guide for the connector

OnBase (Hyland) keeps documents, their index values (keywords) and their way through Workflow in one
SQL Server database. Everything here is read-only.

## Which tool for which question

| Question | Tool |
|---|---|
| What documents does customer X have? | `onbase_customer_documents` (list, and how many per type); only how many: `onbase_customer_overview` |
| Which workflows did customer X's documents go through, where are they now? | `onbase_customer_workflows`; every step of one document: `onbase_document_workflow` |
| Everything about one document (keywords, files) | `onbase_document` |
| Find documents by a name, LEI, account number, an amount from … to …, several of these at once | `onbase_search` |
| How many documents are there with …? | `onbase_search` with `count: true` |
| Sums; who or what has the most (per customer, supplier …) | `onbase_search` with `count: true`, `show` and `per` |
| A table of documents with amounts, dates, numbers | `onbase_search` or `onbase_customer_documents` with `show` – not `onbase_document` for each one |
| What does the document say? | `onbase_document_file`, when the list of tools has it, then read the file like any other document (skill `office-files`) |
| How is a workflow doing: queues, backlog, time per queue | `onbase_workflow_status` |
| Which documents wait in a workflow (or one queue), oldest first; which for more than n days | `onbase_workflow_queue`, with `min_days` |
| Document types, keywords, workflows | `onbase_doctypes`, `onbase_keywords`, `onbase_workflows` |

Answer the user with titles, types, dates, queues and people – not with internal numbers alone. When
a list says more rows exist, narrow it (document type, period) instead of raising the limit far.

One to three calls answer most questions: as soon as a result holds the answer, stop and answer. Do not check
the same fact again through other tables, columns or keywords.

Names of document types, keywords, workflows and queues may be partial, in the bank's language; what fits nothing is
answered with the names there are. So no lookup comes first. Complete examples (the names are made up):

- "Verträge von Kunde 100001 aus 2026 mit Betrag": `onbase_customer_documents`
  `{"customer": "100001", "doctype": "Vertrag", "from": "2026-01-01", "to": "2026-12-31", "show": ["Betrag"]}`
- "Garantien für Muster über 10.000 bis 50.000 Euro, älteste zuerst": `onbase_search`
  `{"doctype": "Garantie", "keyword": "Begünstigter", "value": "Muster", "match": "prefix", "also": [{"keyword": "Summe", "value": "10000", "value_to": "50000"}], "sort": "oldest"}`
- "Wie viele Vollmachten kamen im November?": `onbase_search`
  `{"doctype": "Vollmacht", "from": "2026-11-01", "to": "2026-11-30", "count": true}` – the numbers are the answer, stop.
- "Welcher Begünstigte hat die höchste Summe an Garantien?": `onbase_search`
  `{"doctype": "Garantie", "count": true, "per": "Begünstigter", "show": ["Summe"]}` – largest first, stop.
- The next page of a long list: the same call once more with `"skip": 200` (as many as you have) – only when the user wants more.
- "Welche Reklamationen warten schon zwei Wochen auf eine Antwort?": `onbase_workflow_queue`
  `{"workflow": "Reklamation", "queue": "Antwort", "min_days": 14}` – this already is the full list, stop.
- "Was steht in der Vollmacht zur Dauer?": `onbase_document_file` `{"document": 900001}` puts the file into the chat; read it
  there like any other document (skill `office-files`) and answer. Fetch a document once, and only the one the question is
  about. "Was stand vorher darin?": add `"revision": 0`.

`match`: text exact, prefix, contains, pattern (`*` any characters, `?` one); numbers and dates also at_least, at_most. Every
keyword of a search is checked by itself: in groups with several sets they can come from different sets.
Documents that belong together share a keyword (a case or account number): take it from `onbase_document`, search for it once.

An empty customer list ends with a note on what it means. "OnBase holds no documents for this customer
number" and "only inactive ones" are final answers: tell the user so. Do not go on searching by name,
ISIN, title or other customers' numbers; offer that search and do it only when the user wants it.

## The tables, for onbase_query

Prefer the tools above; write `onbase_query` (T-SQL) only for what they do not answer, and name every table with its schema.

## Documents

- `hsi.itemdata`: one row per document. `itemnum` (the document's number), `itemname` (title),
  `itemtypenum` → `hsi.doctype`, `itemdate` (document date), `datestored` (stored), `usernum` →
  `hsi.useraccount.username` (who stored it), `status` (0 = active; other values: deleted, purge
  queue – leave them out unless asked), `maxdocrev` (newest revision).
- `hsi.doctype`: `itemtypenum`, `itemtypename`, `itemtypegroupnum` → `hsi.itemtypegroup.itemtypegroupname`.
- Text columns are `nchar` and padded with blanks: compare with `=` (SQL Server ignores trailing
  blanks), show with `RTRIM(…)`.

## Keywords (index values)

- `hsi.keytypetable`: one row per keyword type – `keytypenum`, `keytype` (name), `datatype`.
- `hsi.itemtypexkeyword`: which keyword types a document type has (`itemtypenum`, `keytypenum`, `seqnum`).
- The values: one table per keyword type, named after its number n:
  - single table `hsi.keyitem<n>` (`itemnum`, value column by data type): 1 `keyvaluebig`,
    3/11 `keyvaluecurr`, 4 `keyvaluedate`, 5 `keyvaluefloat`, 6 `keyvaluesmall`, 9 `keyvaluetod`,
    10/13 `keyvaluechar` (13 in capitals, as written in `keyvaluecharcs`).
  - dual table (data types 2 and 12): `hsi.keyxitem<n>` (`itemnum`, `keywordnum`) joined to
    `hsi.keytable<n>` (`keywordnum`, `keyvaluechar`; 12 in capitals, as written in `keyvaluecharcs`).
  - in a keyword type group g (`onbase_keywords` names it): column `kg<n>` of `hsi.keygroupdata<g>` (one row per
    document) or `hsi.keyrecorddata<g>` (several, `recordnum`). The tools look there by themselves.
  - A document can carry a keyword several times (multi-value, keyword sets: `keysetnum`).
- So: find the keyword's number first (`onbase_keywords`), never guess a table name.

Example – documents with a keyword value:

```sql
SELECT TOP 50 i.itemnum, RTRIM(d.itemtypename) AS doctype, RTRIM(i.itemname) AS title, i.itemdate
FROM hsi.itemdata i JOIN hsi.doctype d ON d.itemtypenum = i.itemtypenum
WHERE i.status = 0 AND EXISTS (SELECT 1 FROM hsi.keyitem123 k WHERE k.itemnum = i.itemnum AND k.keyvaluechar = 'VALUE')
ORDER BY i.itemdate DESC
```

## Files

- `hsi.itemdatapage`: the files of a document per revision (`docrevnum` = `itemdata.maxdocrev` for the
  newest) and page (`itempagenum`): `filetypenum` → `hsi.filetype` (`filetypestr`, `extension`,
  `mimetype`), `filesize`, `numberpages`, `diskgroupnum` → `hsi.diskgroup`, `logicalplatternum`,
  `filepath` (relative to the platter).
- `hsi.physicalplatter`: where a disk group's platter lies (`lastuseddrive`, a share).
- The connector hands out a file only when the bank allows it (`onbase_document_file`), and never a print file that holds
  several documents. `numbernotes` > 0: there are notes, to be read in OnBase only.

## Workflow

- `hsi.lifecycle`: the workflows (life cycles) – `lcnum`, `lifecyclename`, `initialstatenum`.
- `hsi.lcstate`: the queues (states) – `statenum`, `statename`; `hsi.lcxstate` says which queues belong
  to which life cycle (`lcnum`, `statenum`, `seqnum`).
- `hsi.lctransition`: the transitions between queues (`statenumfrom`, `statenumto`, `lcnum`).
- `hsi.wflog`: the history – one row per stay of a document in a queue: `itemnum`, `lcnum`,
  `statenum`, `entrytime`, `exittime`, `statenumto` (the next queue), `usernum` (moved it in),
  `exitusernum` (moved it on). **A stay that has not ended has `exittime` = 1964-01-01** (OnBase's empty
  date): `exittime < '19700101'` means »the document is still in this queue«.
- `hsi.itemlc`: where Workflow holds a document now (`lcnum`, `statenum`, `transdate`,
  `assignedtouser`, `assignedtogroup`), for Unity life cycles `hsi.workitemlc` (`contentnum` the document when
  `wfcontenttype` = 1); open stays in `wflog` are the safer source. `wflog.wfcontenttype` 2 and 3 are folders and
  WorkView objects, not documents.
- `hsi.wftransactionlog`: what Workflow did (actions, rules, tasks) per document: `logdate`,
  `objectname`, `objecttype`, `usernum`, `lcnum`, `statenum`; messages in `hsi.wftransactionmsg`. Large:
  always filter by `itemnum` or a short period.
- Users that are services (scheduler, import) move many documents; name them as such.

Example – time per queue of one workflow since a day:

```sql
SELECT RTRIM(s.statename) AS queue, COUNT(*) AS stays,
 AVG(CAST(DATEDIFF(minute, w.entrytime, w.exittime) AS float)) / 60 AS avg_hours
FROM hsi.wflog w JOIN hsi.lcstate s ON s.statenum = w.statenum
WHERE w.lcnum = 123 AND w.entrytime >= '20260101' AND w.exittime >= '19700101'
GROUP BY s.statename ORDER BY stays DESC
```

## Rules for onbase_query

- One T-SQL `SELECT` or `WITH … SELECT`; no `;`, no comments, no `SELECT … INTO`, no procedures.
- Use `TOP n` and filters; `hsi.wflog` and `hsi.wftransactionlog` are large.
- Passwords stored by OnBase (columns with »password«, `connectstring`) are never read; `useraccount`, `itemtypegroup`,
  `keywordset` and `lifecycle` only with named columns.
- Dates: `'YYYYMMDD'` literals; `CONVERT(nvarchar(10), x, 23)` for YYYY-MM-DD.
