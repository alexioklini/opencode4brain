---
name: belege
description: Check an answer or a produced Excel, Word, PowerPoint, PDF, Markdown or CSV file thoroughly – sources, sums, shares, percent changes, dates, plausibility – by the Prüfer agent, after telling the user the cost. Use it when the user asks for a thorough check ("prüfe das gründlich", "prüf die Antwort genau", "stimmen die Zahlen in der Datei?").
---

# Gründlich prüfen

A check beside the chat already runs after every answer (the strip »Belege«). This is the
thorough one: the agent `pruefer` recalculates the files, checks the claims against the sources,
asks a second model about unsure claims and writes a report plus annotated copies. It costs money,
so the user decides after hearing the cost.

1. **Cost:** `__PYTHON__ __BELEGE__ schaetzung --zeichen <length of the answer to check> [<files>…]`
   prints »Gründlich prüfen kostet etwa … ct.«
2. **Ask** with the `question` tool: that sentence plus »Starten?«, options »Prüfen« and »Abbrechen«.
   »Abbrechen«, no answer or the question failed: stop and say nothing more about it – only »Prüfen« starts it.
3. **Prüfen:** call the `subagent` tool with agent `pruefer`, description »Gründlich prüfen« and the
   prompt `Prüfauftrag letzte` – followed by one file path per line when the user named files. Add
   nothing else: the Prüfer reads the answer from the chat itself.
4. Pass on the Prüfer's report as it is and name the files it made (»Prüfbericht <Datum>.md«,
   »<Name> (geprüft).xlsx/.docx/.pptx/.pdf«, »<Name> (Prüfhinweise).md«). Originals are never changed.

Only a recalculation of one file, without the agent and free of cost:
`__PYTHON__ __BELEGE__ pruefen <file> --json <out.json>` (prints a short German summary; exit 2:
file missing or unreadable, 3: wrong Python, 4: format not supported).
