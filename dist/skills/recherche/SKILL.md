---
name: recherche
description: ALWAYS load before answering from files, knowledge collections or the web with figures, dates or names – research, report, comparison, summary, overview, in the chat or as a file. Use for "recherchiere", "finde heraus", "was sagen die Unterlagen zu …", "erstelle einen Bericht/Überblick/Vergleich aus …", "fasse die Dokumente zusammen", "stelle die Zahlen zusammen". Not for a check of an existing answer (belege), not for the layout of a Word/PowerPoint/PDF file (office-create, used together with this skill).
---

# Recherche mit Belegen

Every statement must be traceable to a source. A check beside the chat (»Belege«) compares the answer with what was read in this chat – what you did not read counts as »ohne Beleg«.

1. **Sources first.** Read what the question needs before you write: the files the user named or attached (for PDF/Office the text version, see office-files), the chat's knowledge collections (llm-wiki: `search`, then read the hits), and the web only when the user asked for it or the question is about public, current facts. Read the passages themselves, not only search hits. Note for each fact: value, file or address, place (page, section, sheet and cell, line).
2. **Gaps.** If the sources do not answer a part, say which part and what you searched. Do not fill it from general knowledge; if you add general knowledge, mark it as »allgemeines Wissen, nicht aus den Unterlagen«.
3. **Write.**
   - Each number, date, name and quote with its origin right after it: »4,35 Mio. Euro (quartalsbericht.pdf, S. 2)«; web: page title and address.
   - Take values over exactly (no rounding, no unit change without saying so).
   - Calculated values as a calculation with the source values: »Anteil 1,2 / 4,35 = 27,6 %«.
   - Contradicting sources: both values with origin, then which is more plausible and why.
   - Your own conclusions and recommendations as such (»Einschätzung:«), separate from the facts.
4. **Always end** with a heading »Quellen« (also in short answers): one line per source used (file with full path, or title and address of a web page), only sources you actually read.
5. **Files** (Word, Excel, PowerPoint, PDF, Markdown via office-create): the same rules inside the file – origin beside the value, in tables a column »Quelle«, at the end a source list; then name the file's full path. A file with values that you changed from the source says so beside the value.

Keep the answer as short as the question allows; the sources make it trustworthy, not its length.
