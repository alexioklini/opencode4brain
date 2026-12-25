---
name: gremium
description: Expert panel ONLY when the user asks for it (»Gremium«, »Expertengremium«, »frag mehrere Modelle«, »zweite Meinung von mehreren«, /gremium) – several strong models answer the same question independently, you compare them and write the synthesis, shown as a view. Never start it on your own; you may offer it in one line for a weighty decision.
---

# Expertengremium

Costs money: it runs **only after the user confirmed** the cost card. You are the chair: the experts advise, you write the synthesis and carry out what follows.

1. **The question** in one or two sentences, and 2–5 Kernpunkte to take a position on (»Verlängern?«, »Laufzeit 5 Jahre?«). Collect what the chat already knows that matters: facts with their source, file paths the experts may read.
2. **Cost card.** Run `__PYTHON__ __TIEFE__ kosten gremium --zeichen <length of the context you pass, rough>`. Ask with the `question` tool, header »Expertengremium«: the question, the Kernpunkte and the experts as printed, options »Starten · etwa … · höchstens …« exactly as printed, and »Abbrechen«. The program says experts are missing: say so in one line and stop. »Abbrechen« or no answer: stop.
3. **Ask the experts** – all at once: one `subagent` call (older versions: `task`) per expert in the same message, agent `gremium-<key>` as printed. Each prompt the same:
   - first line `Budget: <je Experte>` as printed,
   - the question, the Kernpunkte, the facts with sources, the file paths.
   Do not tell an expert what the others think.
4. **Synthesis – your own work.** Compare: where they agree, where they differ and why, who brings a fact or risk the others miss. Weigh by reasons and sources, not by majority. Then write `.opencode/work/tiefe/gremium.json` in the chat's folder:
   `{"frage", "empfehlung", "einig": [...], "strittig": [...], "positionen": [{"punkt", "haltungen": {"<Expert name>": "ja|nein|mit Vorbehalt"}}], "meinungen": [{"modell": "<Expert name>", "text": "<their answer, shortened to the essentials>"}], "kosten", "dauer"}` (the sum of the lines »[Kosten des Unter-Agenten: …]« if there are any, else `"bis <Summe der Budgets>"`; the longest »Dauer«, else none). Answers that come later (`<background-result>`) are the experts' answers: wait until every expert has answered, do not start one again
   and run `__PYTHON__ __TIEFE__ ansicht gremium .opencode/work/tiefe/gremium.json`.
5. **Answer:** the printed block (a view) exactly as printed; below it the recommendation in 2–4 sentences as »Einschätzung des Gremiums«, the strongest objection, and the sources the experts named, as in recherche. Expert statements are opinions: facts in them only with their source. An expert that failed: name it, go on with the others.
6. The user wants it done: you carry it out (files, drafts) as in any chat – the experts never act.

If the program does not start (»Python wurde nicht gefunden«): do not look for another Python; say that the Gremium is not ready on this device yet.
