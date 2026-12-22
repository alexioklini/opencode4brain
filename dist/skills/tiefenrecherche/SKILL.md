---
name: tiefenrecherche
description: Deep research ONLY when the user asks for it (»Tiefenrecherche«, »recherchiere gründlich/ausführlich«, »deep research«, /tiefenrecherche) – a helper searches files, knowledge, connectors and the web for many sources within a budget the user picks first, and the result comes as a view. Never start it on your own; for ordinary research use recherche. You may offer it in one line when a question clearly needs many sources.
---

# Tiefenrecherche

Costs money and time: it runs **only after the user chose a budget** on the cost card.

1. **Plan.** Split the question into 3–6 Teilfragen (short, each answerable on its own). Note what the chat already read that matters (files, collections, connectors).
2. **Cost card.** Run `__PYTHON__ __TIEFE__ kosten recherche --zeichen <length of this chat so far, rough>`. Then ask with the `question` tool, header »Tiefenrecherche«: the Teilfragen as a numbered list, then »Umfang wählen«; options exactly as the program printed them, »Kompakt …« and »Ausführlich …« (with »~… Quellen · ~… Min. · etwa … · höchstens …«), and »Abbrechen«. »Abbrechen«, no answer or a failed question: stop, say one line.
3. **Start** the helper with the `subagent` tool (older versions: `task`), agent `rechercheur`, prompt:
   - first line `Budget: <höchstens of the chosen option>` exactly as printed (»Budget: 0,70 €«),
   - the question, the Teilfragen, the chosen scope (Kompakt ~10 / Ausführlich ~30 sources),
   - the files, collections and connectors of this chat that matter (paths, names), and whether the web may be used (yes for public facts; search terms go out unmasked: no customer names or account numbers in them).
4. **Result.** The helper answers with JSON. Write it to `.opencode/work/tiefe/ergebnis.json` in the chat's folder, add `"kosten"` and `"dauer"` from the line »[Kosten des Unter-Agenten: …]« if there is one (none: `"kosten": "bis <Budget>"`, no `"dauer"`). A result that comes later (`<background-result>`) is its answer: wait for it, do not start the helper again, then run `__PYTHON__ __TIEFE__ ansicht recherche .opencode/work/tiefe/ergebnis.json`. Your answer:
   - the printed block (a view) exactly as printed,
   - below it 2–4 sentences: the core answer with sources in brackets, what stayed open,
   - »Quellen«: one line per source (file with path, web page title and address, connector and query), as in recherche.
   - Offer in one line: »vom Gremium prüfen lassen« (skill gremium) and, if wanted, a file (office-create).
5. The helper failed or stopped at the budget: show what came back the same way and say plainly what is missing. Never fill gaps from general knowledge without marking it.

If the program does not start (»Python wurde nicht gefunden«): do not look for another Python; say that Tiefenrecherche is not ready on this device yet.
