---
name: tambas
description: Read-only queries against the TAMBAS core banking system on IBM i – accounts, loans, securities, counterparties, collateral, real estate and the MAUS reporting snapshots. Use for "TAMBAS", "Kernbankensystem", "Kernbank", "TAMBAS-SQL", "OPENQUERY", "MAUS", "MWKS", "MWSA", "MWPS", "Konten/Kredite/Sicherheiten abfragen", "Auswertung Kernbank", CRR/FINREP extracts.
---

# TAMBAS (core banking) queries

TAMBAS runs on IBM i. Access goes through a SQL Server and its linked server to TAMBAS (provider IBMDASQL), read-only. Run every command with the shell tool:

    __PYTHON__ __TAMBAS__ <command> ...

It wraps DB2 SQL into `OPENQUERY`, escapes quotes, shows German field descriptions and exports CSV/JSON. Below, `tambas` means this command.

**Access data** (server, linked server, user, password or Windows sign-in) is entered by the user in Brain Agent under Skills → TAMBAS → Zugangsdaten and stays on this device. If the script says there is no access data, that it works on Windows only, or that the connection failed, tell the user exactly that in one sentence and stop: no second try with other options, drivers or servers, never look for a password or read the access data, never install anything (no `pip install`), never use another Python. Never print or repeat access data.

If this chat has the connector TAMBAS (tools `tambas_query`, `tambas_tables`, …), use it instead of this script: read `tambas_guide` once, write plain DB2 SQL (it adds `OPENQUERY` itself); the DB2 and result rules below apply the same. If the connector is on but does not work (a system line says so, or its tools are missing), tell the user and stop – nothing in its place, not this script either.

Check access first: `tambas libs`, then `tambas tables --schema H010DTA --search MW`.

If `__PYTHON__` does not exist or does not start, read `__STATUS__`, tell the user what it says and stop.

## Commands

| Command | Purpose |
|---|---|
| `libs [--search X]` | IBM i libraries (schemas) |
| `tables [--schema LIB] [--search X]` | tables/physical files of a library, with German text (default `H010DTA`) |
| `columns TABLE [--schema LIB] [--search X]` | columns incl. `COLUMN_TEXT` (German field description) |
| `count TABLE [--where "COND"]` | row count, optionally filtered |
| `head TABLE [N] [--where "COND"]` | first N rows (`FETCH FIRST`, not `TOP`); prints all columns – `MWKS` has 300 |
| `oq "DB2-SQL"` | run DB2 SQL on TAMBAS through `OPENQUERY` |
| `query "SQL"` | run SQL on the local SQL Server only (temp tables, results of OPENQUERY) |

`oq` and `query` also accept `@file.sql` (write the query with `write` into the helper folder) or `-` (stdin). Output options work before or after the command: `--csv FILE`, `--json FILE`, `--max-rows N` (default 1000, `0` = all), `--width N`.

All data queries belong in `oq`. `query` is only for the SQL Server side; it cannot see TAMBAS tables directly.

## Explore before querying

Do not guess table or column names.

    tambas tables --schema H010DTA --search KRED
    tambas columns MWKS --search "KTEI"
    tambas columns KRAU --search "KZPF"

`COLUMN_TEXT` and `COLUMN_HEADING` are the German field descriptions from the TAMBAS catalog (`QSYS2.SYSCOLUMNS`). A column that does not appear there does not exist.

## DB2 for i rules (avoids most errors)

- **Decimal separator is a comma.** In lists write `", "` with a space: `IN ('A', 'B')`, `ORDER BY A, B`. Missing space → `SQL0104`.
- **No `TOP`.** Use `FETCH FIRST n ROWS ONLY`.
- **`$` in names** must be quoted: `K."MWKS$HYP"`, `"MWPS$AKT"`. Put such a query in a `.sql` file and use `@file` – in the shell `$AKT` would be expanded.
- **No `EXISTS` inside `CASE`**; no parameters or variables inside `OPENQUERY` – inline literals.
- Single quotes in the DB2 text are doubled by the script; do not double them yourself.
- `OPENQUERY` takes one statement as a string; SQL Server limits it to 8000 characters. Longer logic → create a temp table from several `OPENQUERY` calls via `query`.
- The full error arrives nested in error 7321/7412 – read the inner `SQL0xxx` message.
- `SELECT ... INTO #tmp FROM OPENQUERY(...)` works on the SQL Server side (`query @file.sql`), not inside `oq`.

## Snapshots (MWAR)

MAUS tables keep one frozen month-end snapshot per `MWAR`; empty `MWAR` is the current day.

| MWAR | Month | MWAR | Month |
|---|---|---|---|
| `1`–`9` | Jan–Sep | `A` | Oct |
| `B` | Nov | `C` | Dec |
| `N` | annual closing (verify with reporting) | `''` | current |

Always state the snapshot in the answer. Filter `MWAR` in **every** joined table. Snapshots are monthly and only available after the month-end run; there is no daily history.

## Main data

Libraries: `H010DTA` (accounts, loans, securities, collateral, MAUS) and `H000DTA` (central person/customer master). `PRD_ALLF` and `TAM0DTA` hold copies of the same tables – use `H010DTA` unless the user says otherwise. `THOBJ`/`TOBJ` are object libraries (programs), not reporting data.

| Table | Content | Key fields |
|---|---|---|
| `MWKS` | account/loan/securities position, 300 fields | `MWKSMWAR`, `MWKSIKTN/KONT/IWKN/IDPN/RFNR/KEY1/KEY2`, `MWKSKTEI` (IPID, for securities the issuer), `MWKSACPS/ACPH` (AccountPool position), `MWKSBIS*` (maturity), `MWKSKZHP`, `MWKSKDER` |
| `MWSA` | balances per position | same join key, `MWSAAKTL` (EUR, negative = debit), `MWSAAKTS`, `MWSAKWDB`, `MWSANOMI`, `MWSAEWBB`, `MWSARUEC`, `MWSAKUMZ`, `MWSAKUMA` |
| `MWPS` | counterparty master | `MWPSIPID`, `MWPSESVG`, `MWPSNACE/OENC`, `MWPSILND/RLND`, `MWPSLEIC`, `MWPSKMU*`, `MWPSAFS*`, address |
| `MWVS` | account ↔ collateral link | `MWVSIKTN`, `MWVSBGIP/BGCD/BGLN`, `MWVSBGZP`, `MWVSMISI` |
| `BG` | collateral / mortgage per loan | `BGIPID`, `BGCD`, `BGBGLN`, `BGART`, `BGWERT`, `BGMWBT`, `BGPLZ`, `BGORT` |
| `BGIM` | real estate master | `BGIMLFNR`, `BGIMNUT3`, address, EPC fields (empty) |
| `KRAU` | loan default info | `KRAUKZPF` |

Join `MWKS` ↔ `MWSA` on `MWAR, IKTN, KONT, IWKN, IDPN, RFNR, KEY1, KEY2`. Join `MWKS.MWKSKTEI` = `MWPS.MWPSIPID` with `MWPSEBNE = ''`.

## Balance-sheet assets

```
(S.MWSAAKTL < 0 AND K.MWKSACPS LIKE 'A%')   -- debit balance on an asset position
OR (S.MWSAAKTL > 0 AND K.MWKSACPH LIKE 'A%') -- credit balance on an asset position
```

AccountPool positions: `A*` assets, `B*` liabilities, `C*` off-balance (limits/guarantees), `E*` P&L, `F*` third-party holdings (depot B). Loans appear twice in MAUS: `KEY1='RA'` + `ACPS='CE'` is the limit, `ACPS='ABB'` the claim – the filter keeps the claim. For GCA flip the sign.


## Typical tasks

1. Portfolio snapshot: count and sum by `MWKSACPS` / `MWKSKTYP`.
2. Counterparties: select the IPIDs from the asset query, then `MWPS` for sector/NACE/country.
3. Loans: filter `MWKSKZKR`, `MWKSHILZ`, maturity `MWKSBIS*`; default via `KRAU.KRAUKZPF` or `MWKSAFS*`.
4. Securities: `ISIN`, `MWSAKWDB` (market value) vs `MWSAAKTL` (book value) – clarify which is the gross book value.
5. Collateral: `MWVS` → `BG` (multiple rows per key: deduplicate deliberately); `BG` → `BGIM` key is unresolved (see known gaps).
6. Monthly comparison: same query with two `MWAR` values.

## Rules for results

- Read-only. Never attempt `INSERT`, `UPDATE`, `DELETE` or DDL on TAMBAS.
- Select only the columns you need. `MWPS` contains names, addresses, social-security numbers and e-mail. Do not pass household names (ESVG 1400) on to third parties; for geocoding, postal code and city are enough.
- Always report snapshot (`MWAR`), currency (EUR) and whether a figure is a single position or an aggregate.
- The data is live: never quote figures from memory or from these instructions; every number comes from a query of this chat. Reconcile totals against FINREP/OeNB reporting when the user has it.
- Save exports (`--csv`, `--json`; Excel with skill office-files) in the folder for results of the system note "Files in this chat" or where the user asks; check the file before reporting it.

## Known gaps (do not invent data)

- `MWKSIMPM` (IFRS-9 stage) is empty; TAMBAS does not maintain IFRS-9 stages.
- `MWKSFINP` (performing) is barely filled – use `MWKSAFS*`/`MWPSAFS*` and `KRAU.KRAUKZPF`.
- `BGIM` EPC fields (EUKL, HWB, PEB, fGEE), construction year and physical risks are empty.
- `BG` → `BGIM` join key is unknown; until clarified take the object address from `BG.BGPLZ/BGORT`.
- EWB/reserves (`MWSAEWBB`, `MWSARUEC`) may be 0; report them as queried, do not fill them in.

Detail: `references/katalog.md`, runnable examples: `references/beispiele.sql`.
