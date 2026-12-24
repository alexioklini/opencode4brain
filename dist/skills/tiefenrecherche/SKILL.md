---
name: tiefenrecherche
description: Deep research ONLY when the user asks for it (»Tiefenrecherche«, »recherchiere gründlich/ausführlich«, »deep research«, /tiefenrecherche) – helpers search files, knowledge, connectors and the web for many sources within a budget the user picks first, and the result comes as a view. Never start it on your own; for ordinary research use recherche. You may offer it in one line when a question clearly needs many sources.
---

# Tiefenrecherche

Costs money and time: it runs **only after the user chose a budget** on the cost card.

1. **Plan.** Split the question into 3–6 Teilfragen (short, each answerable on its own) and give them to helpers that work at the same time: **2–4** when the web, collections or many documents are to be searched (one or two Teilfragen each; what needs the same documents goes together), **one** when up to about five documents of the chat are the only sources – several would each read the same. Note what the chat already read that matters (files, collections, connectors).
2. **Cost card.** Run `__PYTHON__ __TIEFE__ kosten recherche --teile <number of helpers> --zeichen <length of this chat so far, rough>`. Then ask with the `question` tool, header »Tiefenrecherche«: the Teilfragen as a numbered list, then »Umfang wählen«; options exactly as the program printed them, »Kompakt …« and »Ausführlich …« (with »~… Quellen · ~… Min. · etwa … · höchstens …«), and »Abbrechen«. »Abbrechen«, no answer or a failed question: stop, say one line.
3. **Start all helpers in ONE message**: one `subagent` call (older versions: `task`) per helper, agent `rechercheur`. Each prompt:
   - first line `Budget: <amount per helper of the chosen option>` exactly as printed (»Budget: 0,25 €«),
   - second line `Datei: <folder of the chat>/.opencode/work/tiefe/teil-1.json` (teil-2, teil-3 … for the others; full path),
   - the whole question in one sentence, then **its** Teilfragen, the scope (Kompakt ~10 / Ausführlich ~30 sources for all helpers together),
   - the files, collections and connectors of this chat that matter for them (paths, names), and whether the web may be used (yes for public facts; search terms go out unmasked: no customer names or account numbers in them).
4. **Result.** The helpers write their findings into their files and answer with the core of each Teilfrage. A result that comes later (`<background-result>`) is its answer: wait until all have answered, do not start one again. Do not copy or read their files. Write only `.opencode/work/tiefe/ergebnis.json` with `write`:
   `{"titel", "frage", "kurzfassung": [{"aussage", "sicherheit": "belegt|teilweise|offen"}], "kosten", "dauer"}` – your own synthesis in 2–5 statements across all Teilfragen; `kosten` is the sum and `dauer` the longest of the lines »[Kosten des Unter-Agenten: …]« (none: `"bis <Summe der Budgets>"`, no `dauer`). A helper that answered with JSON instead of a file: write that JSON into its file first.
   Run `__PYTHON__ __TIEFE__ ansicht recherche .opencode/work/tiefe/ergebnis.json .opencode/work/tiefe/teil-1.json .opencode/work/tiefe/teil-2.json` (all parts): it puts them together. Your answer:
   - the printed block (a view) exactly as printed,
   - below it 2–4 sentences: the core answer with sources in brackets, what stayed open,
   - »Quellen«: one line per source (file with path, web page title and address, connector and query), as in recherche.
   - Offer in one line: »vom Gremium prüfen lassen« (skill gremium) and, if wanted, a file (office-create).
5. A helper failed or stopped at the budget: show what came back the same way and say plainly what is missing. Never fill gaps from general knowledge without marking it.

If the program does not start (»Python wurde nicht gefunden«): do not look for another Python; say that Tiefenrecherche is not ready on this device yet.
