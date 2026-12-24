---
name: recherche
description: ALWAYS load before answering from files, knowledge collections, connectors (e.g. a database query) or the web with figures, dates or names – research, report, comparison, summary, overview, in the chat or as a file. Use for "recherchiere", "finde heraus", "was sagen die Unterlagen zu …", "erstelle einen Bericht/Überblick/Vergleich aus …", "fasse die Dokumente zusammen", "stelle die Zahlen zusammen". Not for a thorough check of an existing answer (belege), not for the layout of a Word/PowerPoint/PDF file (office-create, used together with this skill).
---

# Recherche mit Belegen

Every statement must be traceable to a source. A check beside the chat (»Belege«) looks at each figure, date and name: it needs its origin named, or it must stand in what this chat read or asked; otherwise it shows »ohne Quellenangabe«.

1. **Sources first.** Read what the question needs before you write: the files the user named or attached – those, not everything in the folder – (for PDF/Office the text version, see office-files; for figures out of an Excel or CSV table `--analyse` of skill excel instead of reading rows), several at once in one message, the chat's knowledge collections (llm-wiki: `search`, then read the hits), connectors (e.g. a database query), and the web only when the user asked for it or the question is about public, current facts. Read the passages themselves, not only search hits. Note for each fact: value, source, place (page, section, sheet and cell, line; for a query its table).
2. **Gaps.** If the sources do not answer a part, say which part and what you searched. Do not fill it from general knowledge; if you add general knowledge, mark it as »allgemeines Wissen, nicht aus den Unterlagen«.
3. **Write.**
   - Each number, date, name and quote with its origin right after it: »4,35 Mio. Euro (quartalsbericht.pdf, S. 2)«; web: page title and address; a connector: what was asked (»Abfrage H010DTA.WF«).
   - A table or list from one source: name it once in the line above; from several: a column »Quelle«.
   - Take values over exactly; rounded or in another unit only with »gerundet« / the unit said.
   - Calculated values as a calculation with the source values: »Anteil 1,2 / 4,35 = 27,6 %«.
   - Contradicting sources: both values with origin, then which is more plausible and why.
   - Your own conclusions and recommendations as such (»Einschätzung:«), separate from the facts.
4. **Always end** with a heading »Quellen« (also in short answers): one line per source used – file with full path, title and address of a web page, or connector and what was asked – only sources you actually read.
5. **Files** (Word, Excel, PowerPoint, PDF, Markdown via office-create) and **views** (brain-ansichten): the same rules inside – origin beside the value or once above a table, in tables from several sources a column »Quelle«, at the end a source list; for a file name its full path.

Keep the answer as short as the question allows; the sources make it trustworthy, not its length. Whether a finished answer holds up in detail is »Gründlich prüfen« (skill belege) – only when the user asks for it.
