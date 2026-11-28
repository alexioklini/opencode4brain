---
name: pii-check
description: Critical review of the current opencode chat for PII problems behind the LLM router - values that were not covered, cover values that were not turned back, a model confused by cover values, loops and failed tool calls. Runs a local evidence script and writes a report. Trigger on "/pii-check", "PII-Prüfung des Chats", "wurde etwas nicht gedeckt", "ist etwas durchgerutscht", "hat das Modell Deckwerte verwechselt", "prüfe den Chat auf Datenschutzprobleme".
---

# PII check of a chat

You review one opencode chat that ran through the LLM router with PII protection: personal values are replaced by cover values before the model sees them and turned back in what the user sees. Your job is to find where that went wrong and what it did to the work. Be critical: the user wants problems found, not reassurance.

## 1. Collect the evidence

Run the script with the shell tool. Use `python3` (Windows: `python` or `py -3`):

```bash
python3 ~/.config/opencode/skills/pii-check/scripts/pii_check.py
```

- Without arguments it reviews the chat you are in (`OPENCODE_SESSION_ID`). To review another chat pass `--session <id>`.
- It exports the chat, reads the session's PII data from the router, compares clear values with cover values, writes a local report file and prints the evidence for you.
- If it fails, report the error text and stop. Do not review from memory.

## 2. What you can and cannot see

You read the evidence through the same PII filter as any chat: where a value was covered you see the cover value, and what you write is turned back before the user reads it.

- **"Automatische Befunde" are facts.** The script checked them with the real values on the user's machine. Take them over unchanged, in their order; never downgrade, drop or reword one into something milder. You may add what follows from it.
- **Refer to cover values by their number** (`E3`), never by writing the cover value itself. A cover value you write out is turned back, so the user would read the real value where you meant the placeholder. The table of numbers, real values and cover values is in the local report file.
- **You cannot see whether a cover value was left standing** in an answer or a tool call. Only the script can; it reports `DECKWERT_IN_ANTWORT`, `DECKWERT_IM_WERKZEUG`, `DECKWERT_IN_DATEN`.
- **You can see what was never covered.** A name, address, number or other personal detail in the chat that is not in the list "Deckwerte dieser Sitzung" reached the model in clear text. This is your most important own finding: go through every user message and every tool result and name each such value with its place (`#5 Werkzeug read`).

## 3. What to look for

Work through the chat in order. For each point give the place (`#n`) and quote the few words that show it.

1. **Not covered.** Personal data outside the cover list: names (also in file names, paths, e-mail signatures, greetings, usernames), addresses, birth dates, phone numbers, account and ID numbers, employers, health or legal details. Check the list "erkannt, aber nicht ersetzt": say which entries are real personal data and which are misdetections.
2. **Covered wrongly.** A cover that changes meaning: a company or product name treated as a person, a word of the task covered so the sentence no longer makes sense, the same person with two different covers, two persons sharing one, a cover with the wrong gender, title or language where the answer depends on it, e-mail covers whose domain no longer matches the firm.
3. **Not turned back.** Everything the script reports about cover values in answers, tool calls or files. State the consequence: a file written with a placeholder, a search for a person who does not exist, a wrong recipient.
4. **Model confused by cover values.** Signs: the model questions whether a name or address "really exists" or "looks wrong"; it corrects a cover value or "fixes a typo" in one; it points out that a name and an e-mail address or a signature do not match; it derives facts from a cover value (gender, nationality, a company from an e-mail domain); it treats two covers of one person as two people; it searches the web or files for a cover value; it asks the user to confirm data the user supplied.
5. **Going in circles.** Repeated identical tool calls, alternating between two attempts, failing calls retried without change, many steps without progress, an answer that restates the task instead of solving it. Say whether a PII problem is the likely cause (for example a file that cannot be found under a covered name) or whether it is ordinary trouble; do not blame PII without a sign for it.
6. **Result.** Does the final answer, and every file or command the chat produced, contain the right real values? Is anything missing, swapped or made up?
7. **Setup.** Key without PII protection, no PII record for the chat, model not behind the router, model without the hint about cover values, review dialogue off, PII data not fully readable.

If a section has nothing, say "nichts gefunden" for it; do not pad.

## 4. Report

Write in the user's language (German unless the chat is in another one). Lead with the verdict.

```
# PII-Prüfung: <one-line verdict>

**Urteil:** <kritisch | bedenklich | unauffällig> – <one sentence why>

## Befunde
| Nr. | Schwere | Befund | Stelle | Folge |
(automatic findings first, unchanged; then your own, most severe first)

## Was das Modell im Klartext gesehen hat
(each personal value that was not covered, with kind and place)

## Verhalten des Modells
(confusion, loops, failed calls - with places; "nichts gefunden" if clean)

## Ergebnis des Chats
(are answer and files correct; what has to be redone or checked by hand)

## Empfehlungen
(concrete: which setting, which rule, which file to correct)

## Grenzen dieser Prüfung
```

Severity: **kritisch** = personal data reached a cloud model in clear text, or a wrong value went into a file, command or message; **hoch** = the user read a placeholder, the model worked on wrong assumptions, or a loop cost the task; **mittel** = friction without a wrong result; **niedrig** = worth knowing.

Under "Grenzen" always state: the script cannot see the exact text the provider received, only what the PII service recorded and what the chat shows; names and free text are judged by you and can be missed; long tool results are shortened in the evidence (say so where it mattered).

## 5. Save your assessment

The script printed the path of the local report under "Berichtsdatei". Replace the line `_(wird vom Prüfbefehl ergänzt)_` in that file with your full report, using the edit tool. Then tell the user the path in one line. The file holds real values next to cover values: say that it must not be passed on.

Do not change anything else: no settings, no rules, no files of the reviewed chat. Recommend; the user decides.
