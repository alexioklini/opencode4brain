# PII vault

A small service that finds personal data with [Microsoft Presidio](https://github.com/microsoft/presidio)
and replaces it by placeholders that can be turned back. The opencode plugin in this
repository calls it for every model request. The service holds **all** state: which values
were found in a chat, which placeholder stands for which spelling, and every decision the
user made (mask or false positive). The plugin keeps nothing.

German first, English second: spaCy `de_core_news_md` and `en_core_web_md`, plus patterns
for Austrian and German formats.

## What it detects

| Type | Found by | Mode |
|---|---|---|
| `PERSON`, `ORGANIZATION`, `LOCATION` | spaCy NER (only names made of proper nouns, in the language of the sentence) | full |
| `PERSON` after a title (`Herr Mag. …`, `Frau Dr. …`), `ORGANIZATION` with a legal form (`… GmbH`, `… Ges.m.b.H.`) | pattern | full, fast |
| `PERSON` next to a known first name (`Alex Klinsky`, `Klinsky Alex`, `Klinsky, Alex`; list in `pii_vault/vornamen.py`) and with an initial (`A. Klinsky`, `Klinsky A.`) – since 1.10.3 / 1.10.2 | pattern | full, fast |

**Since 1.11.4 a short German question is read as German:** `was`, `in`, `will`, `an` and `am` belong to both languages and no longer count when the language of a line is decided (`BOTH_LANGUAGES`), and more words of a German question do (`GERMAN_QUESTION_WORDS`). Before, `Um was geht es in der Wissenssammlung?` went to the English model, which takes long German nouns for names (25 of 175 sentences, now 1) and missed some surnames (`Was will Huber von uns?`). Over the documents of this repository: 33 false findings gone, 3 new, no name lost. `DETECTION_RULES` 22.

**Since 1.11.3 a short command at the start of a sentence is no name:** the German model reads `Schreib mir …`, `Lies den Bericht`, `Lösch das` as surnames (10 of 62 commands), so the word went to the model as a placeholder. Such a word (`COMMAND_WORDS`) stays readable only alone, at the start of a line or sentence, and in front of a word that follows a command (`mir`, `den`, `das` …; `in den …` only behind words that are hardly ever a surname). `Lösch hat angerufen`, `Frau Lösch` and `Kontakt: Lösch, …` are still found. `DETECTION_RULES` 21.

**Since 1.11.2 a person takes the first names in front of it:** `Hans Peter Wimmer` was found as `Peter Wimmer` (`Hans` is also a word), and `Hans` went to the model. A known first name right before a person's finding (only blanks between, no punctuation, no line end) goes with it: `Maria Theresia Huber`, `Karl-Heinz Gruber`, `Anna-Lena Berger` (a double name with a hyphen counts when both parts are first names, `vornamen.is_first_name`). A role, a month or a greeting in front stays outside (`Termin Peter Wimmer`, `Im August Peter Wimmer` → `Peter Wimmer`); titles as before (`detect.with_first_names`).

**Since 1.11.1 names are found whole with every Latin letter:** `Martina Schubertová`, `Đorđević`, `Øster`, `Šimon Dvořák` (before, the patterns knew only `[a-zäöüßé]` and found `Martina Schubertov`). A letter may come decomposed (`a` + U+0301, as macOS often sends it): the detectors read the text composed (NFC, `normalize.detection_view`), a finding of a name never ends or starts inside a word (`detect.whole_words`; combining marks go with their letter for every type), and the vault matches a value in both spellings and never in front of a combining mark (`vault._flex`). A decomposed spelling gets a token of its own and turns back exactly; decisions are keyed by the composed spelling. An emoji escaped as two halves (`\ud83d\ude00`, as Python's `json.dumps` writes it) is read as one character, a half alone as U+FFFD: before, spaCy stopped with a `UnicodeEncodeError` on such a text. `DETECTION_RULES` 19: findings remembered under the old rules are searched again.

**Since 1.10.3 first names count:** a capitalised word next to a known first name (`pii_vault/vornamen.py`, written by hand: names common in AT/DE/CH and of the larger groups living there) is a person, also in mode `fast` – not a role, thing, weekday or greeting in front of it (`Kollegin Anna Huber` → `Anna Huber`, `Bericht Anna` stays); a first name that is also a word (`Ernst`, `Rosa`, `Roman`, `Mark`) only in front of a name. A known person is masked under the usual short and long forms of the first name too: `Alexander Klinsky` → `Alex Klinsky`, `Klinsky, Alex`, `Sascha Klinsky`, `Alex`.

**Since 1.10.2 a mail address written with words for »@« and ».« is found:** `anna.huber[at]firma.at`, `anna.huber <at> firma.at`, `(at)`, `{at}`, `[ät]`, `[@]`, `-at-`, `firma[dot]at`, `(punkt)`, also `anna.huber at firma dot at` (only with »dot«/»punkt«) – the spaces around the marks do not count; one decision and one placeholder with `anna.huber@firma.at`. `<at>` and `<dot>` are no HTML tags. **A name with its first name cut to an initial is found:** `A. Klinsky`, `A.Klinsky`, `H.-P. Gruber`, `Klinsky A.`, `Huber, M.` – not after an abbreviation (`z. B. Name`), not a heading (`A. Einleitung`), not a part (`Anlage A.`, `Variante B.`), not a noun (`-ung`, `-heit` …).

**Since 1.10.1 a date or a span of dates is no phone number:** `06.01.2027`, `09. – 06.01.2027`, `02.01.–06.01.2027` (a day.month. in it, or the shape of a span) are never `PHONE_NUMBER` unless they start with `+` or `00`.

**Since 1.9.1 file names are no mail address:** `logo@2x.png`, `icon@3x.webp`, `app@1.2.3.js` (an extension of an image, script, style, font, media or office file after the `@` part) are never `EMAIL_ADDRESS` – web pages are full of them. `.py` and `.md` stay addresses (country domains).

**Since 1.10.0 every type is switched in the web GUI** (page »Arten«, administration only): per type
»An« (found and masked everywhere), »Nur in Tabellenspalten« (offered for `PERSON`, `ORGANIZATION`,
`LOCATION`, `STREET_ADDRESS`, `DATE_OF_BIRTH`: the types a column header can name) or »Aus«
(neither found nor masked). Every type the service knows is listed, the optional `URL` and
`IP_ADDRESS` too (off unless switched on). The choice is stored in the vault (table `type_states`)
and holds at once for new requests, without a restart; the environment variables below only give
the starting values for a type nothing is stored for. Switching to »Aus« or to »Nur in
Tabellenspalten« asks first and names how many types are then off. Every change is written to the
diary (`type_state`: type, before, after, who – no values). Nothing stored is deleted by switching:
a type switched on again finds and masks its values as before, with their old placeholders.
How it reaches every part: the detection processes get the settings with each piece of text they
search (they have their own copy of the module), the caches of detection and tables are keyed by
the settings, and a chat's vault is read anew on its next use after a switch (a chat waiting for its
review keeps its vault until the review is over). `GET /v1/types` and `PUT /v1/types`
`{"states": {"LOCATION": "on"}}` do the same with the service's token.

**Since 1.9.0 `LOCATION` is off and `ORGANIZATION` is found only as a table column** (defaults of
`PII_VAULT_OFF_ENTITIES=LOCATION` and `PII_VAULT_COLUMN_ONLY_ENTITIES=ORGANIZATION`): both caused
far more needless questions than they protected. In free text neither spaCy nor a pattern yields
them; they are dropped before overlaps are settled, so a person spaCy sees inside a company name is
not pushed aside. A column »Firma«/»Lieferant« (or a name column whose values carry a legal form)
is masked as before, and such a value is masked in later texts of the same chat too. A column
»Ort« alone gets no type; next to »PLZ« it stays part of an address. Stored values of a type that
is off (and organisations that came from free text) stay in the database, are not masked and not
listed (`/findings`, reviews, `auto_values`); their old placeholders still turn back. An
organisation stored before 1.5.5 (no `column_members` yet) cannot be told apart and stays masked.
Empty values switch everything on again, stored values included. `GET /health` names both lists
as `types: {off, column_only}`, since 1.10.0 with `states` for every type (`on`, `columns`, `off`);
`off` leaves out the optional types that are off, as before.
| `PHONE_NUMBER` | pattern and libphonenumber, validated; AT/DE/CH and international | full, fast |
| `EMAIL_ADDRESS`, `IBAN_CODE`, `CREDIT_CARD` | Presidio | full, fast |
| `BIC_CODE`, `PASSPORT_ID`, `DATE_OF_BIRTH`, 11-digit tax id | pattern, only next to a word that says what it is (`BIC`, `Reisepass`, `geb.` …) | full, fast |
| `AT_SVNR` | pattern with check digit, next to `SVNR` etc. | full, fast |
| `AT_DE_UID`, `AT_DE_COMPANY_REG`, `AT_DE_TAX_ID` | pattern (`ATU…`, `FN 123456a`, `HRB …`, `12 345/6789`) | full, fast |
| `STREET_ADDRESS` | pattern: street with number, postal code with town | full, fast |
| `API_KEY`, `DB_URI` | known key formats, `password = …`, connection strings with credentials | full, fast |

**Names in any spelling (since 1.5.1).** A person is found without the usual capitals too:
`alexander klinsky`, `aleXander kLINsky`, `ALEXANDER KLINSKY`. Lines with a word that is neither
lower case nor capitalised are read a second time in lower case. Such a finding is kept only when
the model reads every word as a proper noun and it is two words, or one behind a form of address
(`herrn klinsky`, `frau HUBER`). A single word without one (`klinsky`, `sarah`) is not kept, and
places and organisations still need a capital letter. Since 1.5.3 a lower-case name is also kept
when the model calls it a person but mislabels its words (`gernot purgstaller`: an adjective and
a noun to it): two words or more, letters only, and at least one the model does not know. What was remembered about a text under
older rules is thrown away on the first start with new ones (`DETECTION_RULES` in `vault.py`).

Since 1.7.4 a name, company or place from spaCy loses a date or time at either end, and one with no
word of two letters is dropped: `22T10:30:00+01:00` (the rest of an ISO time cut at its hyphens) was
a place, and the start of a calendar entry of brain-mail became `[[LOCATION_2]]`. `Kofler 14:00`
becomes `Kofler`, `14:00 – 15:30 Linz` becomes `Linz`, `um 14 Uhr Salzburg` becomes `Salzburg`;
`Raum 2` stays (detection rules 10).

Since 1.7.6 (detection rules 12):
- only real tags go before the search (HTML elements, bare XML tags), with their attributes' values
  searched; other text in angle brackets is searched. Until 1.7.5 everything between `<` and `>` that
  began with a letter went, and the sender address of every mail (`Anna Huber <anna.huber@firma.at>`)
  reached the model unmasked;
- `\u00f6` in JSON, `%20`/`+` in web addresses (each parameter on its own line `name: value`) and
  Markdown links (`[Anna Huber](mailto:…)`) are read decoded, and the encoded spelling in the original
  is masked too (`normalize.encoded_variants`); Base64 is not decoded;
- well-known places stay readable (`orte.py`: countries, states, large cities, holiday regions such as
  `Ägypten`, `Kreta`, `Wien`); small places and addresses are masked as before;
- a word of ten characters or more with digits, capitals and small letters is a code, never a person,
  company or place (`a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw`).

Since 1.7.7 (detection rules 13): a mail header word with its colon (`Von:`, `An:`, `Cc:`, `From:`, `To:`)
is not part of the name behind it (`von` without a colon stays: `Ursula von der Leyen`); and a name of
spaCy that runs into an address, phone number or other pattern keeps its own part instead of being
dropped (`Martina Hofbauer martina.hofbauer@…` → both masked; before, only the address was).

Since 1.8.1 (detection rules 14): a person of two or more capitalised proper nouns directly before a
colon is a name (`Mail von Ferdinand Kogler: …`, speakers of a chat export `Anna Huber: Hallo`); single
words, common words and technical terms stay labels (`Key:`, `Log timestamp:`). The purge goes by a
chat's last request (`session_seen`), not by its last new value; a deleted chat is remembered
(`session_forgotten`) and its next request is searched in full, every text of it, once.

Not detected on purpose, since 1.5.2: IP addresses (section numbers like `20.2.1.2` look the
same; switch them on with `PII_VAULT_EXTRA_ENTITIES=IP_ADDRESS`, public addresses only); decimal
fractions as phone numbers (`0.352941` is a colour value) and dates with an hour behind them
(`05/05/2025 12`, as file listings print them); one word in capitals as an organisation or a
place (`ISMS`, `DORA`, `CISO`: a company with its legal form, `OMV AG`, is still found);
compounds like `IT-Security-Audits` as a person, place or organisation; the subject of a degree
behind a title (`Mag. Handelswissenschaften`). Also not detected: time stamps and plain dates, private and loopback IP addresses,
posting codes (`KZ 000`, `Steuercode 20`). `URL` is off by default because every web page
and log is full of them; switch it on with `PII_VAULT_EXTRA_ENTITIES=URL` (several: `URL,IP_ADDRESS`).

**Modes.** `full` runs NER and patterns, `fast` only the patterns (no language model, for
high-volume tool output), `vault` only replaces values that are already known. The caller
picks the mode per text.

## One value, many spellings

- **The usual spelling is the main one** (since 1.5.2): typed `stefan selden`, found later as
  `Stefan Selden`, and `[[PERSON_1]]` stands for `Stefan Selden` from then on; the typed spelling
  keeps a token of its own. The model mostly copies the main token, and what it writes should
  carry the name as it is written. Holds for people, organisations and places; a spelling that
  is already usual is never pushed aside.
- A **placeholder per spelling**: `[[PERSON_1]]` is the first spelling seen, `[[PERSON_1v2]]`
  the next one of the same person. A placeholder turns back into exactly the text it
  replaced, so file paths and search patterns in tool calls stay correct, and the model
  still sees that both are the same person.
- **People**: titles and salutations are not part of the name (`Sehr geehrter Herr
  Univ.-Prof. Dr. med. Lukas Maier` masks `Lukas Maier`). `Maier`, `L. Maier`, `MAIER`,
  `Maier, Lukas` and the umlaut-free spelling belong to the same person, and so do
  `Mayer`/`Meier`/`Meyer` and typing errors (`Schwarzeneger`). Different first names stay
  different people. A lower-case name part alone is never masked (`klein`, `wolf`).
- **Organisations**: the legal form does not matter (`ACME Ges.m.b.H.`, `ACME GmbH`, `Acme`).
- **Phone numbers**: every spelling of a number is one value (`+43 (0) 664 …`, `0043-664/…`,
  `0664 …`, `(0664) …`), also across line breaks. A bracket counts only as a pair: in
  `Steiner (0664 123456)` the brackets belong to the sentence, not to the number (since 1.5.7).
- **Codes** (IBAN, UID, tax numbers …): spaces, dashes and slashes do not matter.
- **Addresses**: `Mariahilfer Straße 42/3`, `Mariahilfer Str. 42 / 3`, `Mariahilfer-Straße 42/3`,
  `Mariahilferstrasse 42/3` are one address; so are `A-1070 Wien` and `1070 Wien`. An address is
  kept down to the building: door, stair and floor (`42/3-5`, `42, Stg. 2, Top 3`, `42 Tür 7`) are
  spellings of it, and so is an abbreviated street name whose letters fit (`Mhf. Str. 42`) once the
  full address is known. Another house number is another address.
- **Structure**: detection looks at a cleaned copy (XML/HTML tags and entities, JSON escapes,
  hyphenated line wraps); masking matches values across line breaks and escaped breaks, and
  (since 1.1.2) across a word hyphenated at a line end – `Stadl-⏎bauer`, also with the line
  number a reading tool sets in front of the next line – so that such a name is masked whole
  and not only up to the hyphen.

- **Customer numbers and names after a role** (since 1.6.1): `CUSTOMER_ID` – a bank prefix with
  digits (`KD-4711-0815`, `VTR 123456`) or letter-digit groups, only next to a word such as
  Kundennummer, Vertragsnummer, Mandatsreferenz, customer number; a product code without such a
  word stays. `PERSON` also for two or three capitalised words after a role (`Ihr Berater Max
  Beispiel`, `Ansprechpartnerin: Eva Huber`, Sachbearbeiter, Relationship manager …), the role
  stays readable. A finding that starts with „Grüßen“, „Grüße“ or „Regards“ is dropped (spaCy took
  „Grüßen“ in „Mit freundlichen Grüßen“ for an organisation).
- **Surnames in subjects** (since 1.7.5): the surname behind a meeting word (`Workshop Kofler`,
  `Kundentermin Bergmayr [ABN-MK]`, `Termin mit Frau Haslinger`) or at the end of a short subject, table
  cell or list line (`Kreditantrag Tschernutter`) is a `PERSON` alone; the subject stays readable. Rooms,
  branches and projects (`Raum Kranich`), English terms (`SQL Server`), hyphenated words and German compound
  nouns (`Kontoführung Girokonto`) are no person. In 4,920 invented subjects the surname alone was found
  in 85 % (before 43 %); the repository documents show no new finding but one real surname (detection rules 11).
- **»Automatisch schützen«** (since 1.7.0): `POST /v1/anonymize` with `"auto": true` asks nobody
  and masks every new value; a Fehlalarm of a team or of all does not hold in that chat (the
  owner's and the chat's own decisions do), and a new team or global rule does not unmask a value
  there. The chat's mode is kept (`session_modes`); when it changes, the values a team or global
  Fehlalarm concerns are masked again or released again. The answer has `auto` and `masked_new`:
  how many values the request masked without a decision. Nothing automatic becomes a decision.
  The user's choice per chat: `PUT /v1/sessions/{id}/mode` `{"mode": "auto"|"ask"}`, read with
  `GET …/mode` → `{mode, chosen, auto_values}`. A request without `auto` takes the chat's own
  choice, else `auto_default` (the default for new chats the plugin sends). Since 1.7.1,
  `POST /v1/sessions/{id}/mode/keep` (»Behalten« after switching back) turns the chat's
  automatically masked values into decisions »nur diesmal«: still masked, not asked again in this
  chat, never remembered beyond it; the answer adds `kept`.
- **A finding ends with its line** (since 1.6.2): a person, organisation, place, address or
  customer number does not reach over a line break that ends a unit of its own – the next line is
  an address line (street with number, postal code with town) or a complete company with its legal
  form, or the line before is a greeting or closing, ends with a comma, is a title alone, a
  heading, or the next line starts a list item or table row. A PDF or a letter gives its text line
  by line: „Mit freundlichen Grüßen⏎Ihre Musterbank Nord AG“ was one organisation „Grüßen Ihre
  Musterbank Nord AG“ (once the lines ran together) or none at all, and „Frau Erika
  Musterfrau⏎Beispielweg 12“ one person, which hid the address. Such a match keeps what follows
  the break (`Herrn⏎Max Mustermann` gives the name), a spaCy finding is cut there (a part cut off
  only as two capitalised proper nouns or more). A name wrapped inside a sentence stays one
  finding (`Markus⏎Weber`, `Herr Univ.-Prof.⏎Dr. med. Lukas Maier`, `Stadl-⏎bauer`). Words of a
  salutation or a closing in front (`Grüßen`, `Ihre`, `Ihr`, `Mit freundlichen`, `Sehr geehrte`,
  `Liebe`, `Dear` …) are never part of a name or a company, and a street with its house number
  behind a name (`Erika Musterfrau Beispielweg 12`) is the address, not the name's next word.

## Names of files and folders

Since 1.6.0 `/v1/anonymize` takes `keep`: names of existing files and folders in the chat's
working folder (the plugin collects them). A person, organisation or place that stands only
within such a name (or reaches one word beyond it, like "Ordner 'Kunden Müller'") is not taken
as a value, and a known one is not replaced there: the model sees the folder `Kunden Müller`
the user means. Elsewhere in the text the same name is masked as ever; other types (IBAN,
phone, e-mail …) are masked inside file names too. A name counts where it stands exactly as
written (case and all, not inside a longer word); a name of letters only (`Müller`) only in a
path (`Müller/notiz.txt`) or in quotes. Names shorter than three characters or without a letter
are ignored. Without `keep` nothing changes. The limit: a client's name in a file or folder
name goes to the cloud model in clear; what the files hold is still masked.

## Structured data

Tables are not checked as plain text. `structured.py` recognises CSV/TSV/semicolon- and
pipe-separated text with a header row, Markdown tables, JSON arrays of objects and JSON lines
(at least two rows; also inside other text and behind line numbers), and decides **one type per
column** from the header name (German and English: `Nachname`, `E-Mail`, `Telefon`, `IBAN`,
`Geburtsdatum`, `phone_number` …) and a sample of at most 30 values run through the detectors:

- values alone decide when they are unambiguous (60 % of the sample is an e-mail address, a
  phone number, an IBAN …), whatever the header says;
- a header counts when at least half of the sample looks like what it says; vague headers
  (`Name`, `Kunde`, `Ort`, `PLZ`) only next to another personal column;
- ids, amounts, dates, status and product names stay untouched. A table without a personal
  column is handled like any text.

Every value of a personal column becomes a value of the chat with the usual rules (first name
and surname of a row are one person, titles are not part of a name, street and house number
are one address) and is masked in its cell; no detector runs over the cells. Around the
table the text gets its mode, free-text cells too (up to 20 000 characters), the other cells
the patterns only. Spellings that only make sense in a cell (a lone first name, a postal code)
get a placeholder but are never searched for in other texts (`surfaces.scope = 'cell'`).

**Review.** A personal column is one item: `{entity_type, text, source, masked, column:
{headers, format, rows, count, samples}}`. Its decision applies to all values of the column
that have none yet. `confirmed` and `once` are stored per value as for single findings;
`false_positive` and `once_false_positive` (the same for a column) are stored **for this chat
only** (scope = the chat), never on the general list. Unattended requests mask the column like other undecided values.

**JSON documents.** An item with `"format": "json"` is one JSON document (the plugin sends tool
results with lists of objects this way). Only string values are changed: keys, order, numbers,
booleans and `null` stay, and the answer is valid JSON of the same shape.

A 5 000-row CSV with names, e-mail addresses and phone numbers (427 KB, 14 358 values) takes
about 1.0 s on the first request, 0.02 s when repeated, 0.2 s when the chat's values changed.

## Decisions

A value that was never decided is put to the user (see the plugin). Four answers:

| Decision | Effect |
|---|---|
| `confirmed` | masked, and from now on in every chat without asking |
| `once` | masked in this chat; asked again in the next one |
| `false_positive` | never masked again, in any chat; existing placeholders still turn back |
| `once_false_positive` (1.8.0) | readable in this chat only; asked again in the next one; no vote |

`once` and `once_false_positive` are stored as a decision of the chat (scope = the chat id,
decision `confirmed` resp. `false_positive`); the narrowest scope wins in `Store.effective`, so
they hold in that chat over the user's, the team's and the general decision, and nowhere else.
Neither counts as a vote, derives a rule or changes other chats. A later `confirmed` or
`false_positive` replaces them; deleting the chat deletes them. In the chat's findings such a
false positive is listed with `rating: "once_false_positive"`, `reason: "chat"`. The plugin's
review sends every item with its decision (`/resolve` with one entry per item).

A decision covers all spellings of the value. It can be changed or deleted (`reset`) at any
time. A review screen takes a review once (`/attend`); the request then waits for the
decision, and nobody polls. If no screen takes it within `PII_VAULT_GRACE` seconds (headless
run), the value is masked without a decision and asked about with the next request. A chat whose
last review nobody took waits only `PII_VAULT_GRACE_UNATTENDED` seconds from then on, so a headless
run does not pay the full wait at every step; the review is still announced each time, and a screen
that takes one makes the chat attended again.

## Confidentiality markings

`/v1/anonymize` first looks for markings that say a text must not leave the house: "streng
vertraulich", "streng geheim", "strictly confidential", "top secret" — whole words, any case,
also with a hyphen or a line break between the words. They are looked for in what the user
wrote or attached and in tool results (items in mode `full` or `fast`), not in system prompts
or model output. On a hit nothing is processed; the answer is
`{"texts": [], "review": null, "confidential": [{marker, source, context}]}` and the caller
must not send the request to a cloud model. `"confidential": false` in the request skips the
check. Set your own list with `PII_VAULT_CONFIDENTIAL_MARKERS` (comma separated; `off`
switches the check off).

## Install (macOS, launchd)

```sh
./install.sh --host 0.0.0.0 --port 8765      # venv, Presidio, both spaCy models, launchd agents
```

It creates `~/.pii-vault/` (mode 700) with `vault.db`, `token` (the access key, mode 600)
and the logs, starts `dev.piivault.server` and schedules `dev.piivault.purge` (Sundays 03:00,
chats without activity for 30 days). Run it again to update; data and token are kept.

**Give a client the key** without copying it by hand:

```sh
./vault_ctl.py open-pairing                                          # on the service's machine
python3 vault_ctl.py --url http://<host>:8765 pair ~/.config/opencode/piivault.key   # on the client
```

`/pair` answers once and closes again.

## Interface

Every route except `/health` and `/pair` needs `Authorization: Bearer <key>`. Two keys open
the service (since 1.2.0):

- a **user key** `lru-…` from the LLM router's user management. The service asks the router's
  `GET /v1/identity` who it belongs to (`PII_VAULT_ROUTER_URL`) and remembers the answer for
  `PII_VAULT_IDENTITY_TTL` seconds. A chat belongs to the first user who works in it; any other
  user gets 403 for it. The service keeps no users of its own.
- the service's own **token** (`~/.pii-vault/token`): administration. It reaches every chat, the
  whole diary and `POST /v1/sessions/purge`, and needs no router.

`GET /v1/me` tells a caller who the service takes it for.

**Whom a decision holds for (since 1.3.0).** What a user decides ("confirmed", "false_positive")
holds for that user; "once" and "once_false_positive" for the chat; with the service's token for all. The narrowest wins:
chat, user, team, all. A user's false positive is a vote: two users of one team make it a rule
for the team, two who share no team a rule for all, unless somebody concerned wants the value
masked (`PII_VAULT_RISE_TEAM`, `PII_VAULT_RISE_ALL`, never for the types in `PII_VAULT_NO_RISE`).
A rule falls when a vote is taken back; the administration can lift one for good in the web GUI.
A decision for a whole table column is kept as one rule for the column (known again by its
header and the headers of its table), not as a decision per value; column rules never rise.
Details in German: [`../docs/pii-schutz.md`](../docs/pii-schutz.md), section 7.1.

| Route | Purpose |
|---|---|
| `GET /v1/types` (service token) | every type with its state (`on`, `columns`, `off`), the states it can take and whether the administration set it (1.10.0) |
| `PUT /v1/types` `{states: {TYPE: state}}` (service token) | sets the state of some types; at once for new requests; 400 for an unknown type or a state it cannot take |
| `POST /v1/anonymize` `{session_id, items: [{text, mode, source, format}], interactive, confidential, keep}` | masked texts; with `interactive` and undecided values also `review: {id, count}`; `confidential` hits instead when a marking is found; `format: "json"` see [Structured data](#structured-data); `keep` see [Names of files and folders](#names-of-files-and-folders) |
| `POST /v1/review/{id}/attend` | a review screen takes the review and gets its findings; the request then waits for the decision |
| `POST /v1/review/{id}/wait?timeout=25` | blocks until `resolved`, `unattended` or `timeout`; `waiting` means call again |
| `GET /v1/review/pending?session_id=` | open reviews (for inspection) |
| `POST /v1/review/{id}/resolve` `{decisions: [{index, decision}], default}` | decide a whole review in one call |
| `POST /v1/deanonymize` `{session_id, texts}` | placeholders back to values |
| `GET /v1/sessions/{id}/tokens` | placeholder → value, every one of the chat |
| `POST /v1/sessions/{id}/tokens` | `{tokens: [...]}` → only these placeholders with their values (since 1.4.0). The plugin asks for the ones its request to the model carried: a chat with a large table holds tens of thousands |
| `GET /v1/sessions/{id}/findings` | every value of the chat with rating and spellings, and why: `reason` (`chat`, `user`, `team`, `all`, `column`), `by` (the team), `origin` (`bestand`, `rule`, `admin`). Since 1.4.0 for large chats: `limit` and `offset` give one page, sorted with undecided values first (`total` is the length before the cut, `values` and `open` count the whole chat); `columns=group` leaves the values a column rule decided out of the list and counts them in `groups` (one entry per type and rating with `count` and three `examples`); `columns=only&type=PERSON` lists just those. Since 1.5.0 each value carries `how` (see `/ui/api/chats`); findings that never got a placeholder are not values and are not listed here. Since 1.9.0, in a chat »Automatisch schützen«, a value (and a group) masked without a decision carries `auto: true` and `auto` counts them; `rating` stays `open` and `open` still counts them (older clients show »offen« as before; the plugin since 0.25.0 shows »automatisch geschützt«) |
| `GET/POST/DELETE /v1/decisions` | list, set (`confirmed`, `once`, `false_positive`, `reset`), delete. A user's list holds her chats' (`level: "session"`) and her own (`level: "user"`, `scope_id: "GLOBAL"`) decisions and, since 1.5.6 and only when `limit` is given (older plugins ask without it), those of her teams (`level: "team"`, `name` = team) and for all (`level: "global"`); each item has `own` (true only for session/user: what she may reset). Since 1.5.6 `limit` (max 500), `offset`, `q`, `level` (repeat or comma list), `decision`, `entity_type`, `sort` (`created_at`, `text`, `entity_type`, `decision`, `reach`) and `order` give one page as `{decisions, total, counts}` (`counts` per level, without the level filter); without `limit` the whole list as before (a user: her own ones only) |
| `POST /v1/decisions/reset-matching` `{q, level, decision, entity_type}` | since 1.5.6, users only: resets the user's own decisions (session, user) matching the filter → `{reset, kept}` (`kept`: matching team/global ones, untouched) |
| `GET /v1/column-rules`, `DELETE /v1/column-rules/{id}` | rules for whole table columns (a user: her own, `own: true`; since 1.5.6 with `all=1` also those of her teams and for all, `own: false`; she deletes only her own) |
| `GET /v1/sessions` | chats that hold values, with counts |
| `GET /v1/sessions/{id}/export`, `DELETE /v1/sessions/{id}`, `POST /v1/sessions/purge?older_than_days=` | audit and retention |
| `GET /v1/events` | the diary: requests with timings, reviews, decisions, errors |
| `POST /v1/prepare` | `{items: [{ref, text}]}` (or `{texts}`): texts that will be read later (a project's files) are searched in the background; answers at once with `{queued, refused, waiting}`. With a `ref` the findings are kept while the file is held, without one for 30 days after their last use |
| `POST /v1/prepare/release`, `GET /v1/prepare/refs?prefix=` | `{refs}` or `{prefix}`: files no longer held; the references that are held |
| `GET /v1/stats` | counts and cache figures |

`vault_ctl.py` wraps the admin routes (`events`, `stats`, `sessions`, `decisions`, `set-decision`, `reset-decision`,
`export`, `delete-session`, `purge`, since 1.11.0 `erase-user <id>` and `search <term> …`).

**Data protection (since 1.11.0, `pii_vault/datenschutz.py`, `pii_vault/auftraege.py`):**
deleting a chat also deletes its diary lines at once. `POST /v1/admin/erase-user/{id}` deletes a
person: all their chats, their decisions and column rules (their votes) – rules derived from the
votes are worked out anew without them –, their row in `people` and the diary lines naming them.
`POST /v1/admin/search {"begriffe": [...]}` lists where terms stand (values of chats, remembered
decisions, the detection cache) with kind, chat, owner, date and hits per term – never the value;
case, umlauts (ä = ae) and spaces do not count, a term with 6+ digits is also found by its digits.
With `PII_VAULT_ROUTER_TOKEN` (the router's »Zugang für den PII-Dienst«) the service fetches jobs
from the router every minute (`GET /v1/pii/auftraege`, answer `POST /v1/pii/auftraege/{id}`):
`nutzer-loeschen`, `dsgvo-suche`, `dsgvo-loeschen` (with a check afterwards). Without the key nothing
is fetched; a router without the channel (404) stays quiet.

## Web GUI

The service serves a page for watching chats and finding failures at `/ui/` (German). It shows
the overview (version, counts, open reviews, errors of the last 24 hours, request latency, cache),
the chats with their timeline and findings (every value found, masked or not, with how it was settled), errors and rejected requests with traceback, the
remembered decisions (change, delete), which types are found and protected (page »Arten«, since
1.10.0) and the whole diary with filters. The search box in the
header takes the request id the plugin shows to the user ("Vorgang abc123") or part of a chat id.

**Password.** The GUI has its own password, separate from the access token. There is no default;
until one is set, `/ui/` only says how to set it and the data routes answer 503.

```sh
./vault_ctl.py set-gui-password        # on the service's machine; asks twice, at least 12 characters
echo "$PW" | ./vault_ctl.py set-gui-password    # or from stdin
```

Only a salted scrypt hash is stored, in `~/.pii-vault/gui_password` (mode 600). A new password
takes effect at once and ends every open session. Delete the file to switch the GUI off.

**What protects it** (it is meant to be reachable through a tunnel):

- Session cookie `pii_vault_gui`: random, `HttpOnly`, `SameSite=Strict`, `Secure` when the request
  came over https (`X-Forwarded-Proto`). Sessions live in the process (a restart logs everybody
  out) and end 12 hours after the last action; the page's own refreshing does not extend them.
- Five wrong passwords from one address within 15 minutes lock that address for 15 minutes,
  doubling each time up to 12 hours; 50 wrong passwords from all addresses within 10 minutes pause
  every login for 10 minutes. Every wrong password costs one second. The address is taken from
  `CF-Connecting-IP`, then `X-Forwarded-For`, then the peer.
- Everything that changes or reveals something is a `POST` that needs the cookie **and** the header
  `X-PII-GUI: 1`, and an `Origin` that matches `Host` (or `X-Forwarded-Host`). `GET` changes nothing.
- `/ui/api/…` takes the cookie only, never the bearer token; `/v1/…` takes the bearer token only.
- No third-party scripts, fonts or styles. `Content-Security-Policy` without inline script,
  `X-Content-Type-Options`, `Referrer-Policy: no-referrer`, `frame-ancestors 'none'`,
  `Cache-Control: no-store`; data goes into the page as text, never as markup.
- Real values are hidden until asked for. Logins (also failed ones and lockouts), every reveal of
  real values and every action are written to the diary (`gui_login`, `gui_login_failed`,
  `gui_lockout`, `gui_logout`, `gui_reveal`, `gui_action`), without passwords and without values.

| Route | Purpose |
|---|---|
| `GET /` , `GET /ui` | redirect to `/ui/` |
| `GET /ui/`, `GET /ui/static/app.js`, `GET /ui/static/app.css` | the page; holds no data |
| `GET /ui/api/session`, `POST /ui/api/login` `{password}`, `POST /ui/api/logout` | login state, login, logout |
| `GET /ui/api/overview` | status, counts, open reviews, errors, latency (median, 95 %, longest), cache |
| `GET /ui/api/chats?q=` | chats with their findings (since 1.5.0: `findings` counts every value found in the chat, masked or not; `how` splits them into `open`, `auto` = masked without a decision, `known` = masked by an earlier decision or column rule, `user` = confirmed in this chat, `fp_known` = false positive by an earlier decision, `fp_user` = called a false positive in this chat; `placements` = the most placeholders one request of the chat carried), last activity, open review, errors |
| `GET /ui/api/chat?id=` | one chat: placeholders, types, ratings, `how` per finding; findings without a placeholder (false positives, open questions) come with an empty `token`; `finding_count`, `value_count`, `how`, `placements`; no real values |
| `POST /ui/api/chat/reveal` `{id}` | the same with the real spellings; written to the diary |
| `POST /ui/api/chat/delete` `{id}` | deletes the chat (through the engine) |
| `GET /ui/api/events?kind=&chat=&request_id=&problems=&no404=&since_minutes=&start=&end=&before=&after=&limit=` | the diary; `start`/`end` in Vienna time (`2026-11-29T10:15`) |
| `GET /ui/api/find?q=` | a request id (or its beginning) or part of a chat id |
| `GET /ui/api/decisions?scope=&entity_type=&q=` | remembered decisions without their texts; `scope`: `global`, `teams`, `users`, `chats` or a chat id; each with `scope`, `name` (team or user) and `origin` |
| `POST /ui/api/decisions/reveal` | the same with texts; written to the diary |
| `POST /ui/api/decisions/change` `{id, decision}`, `POST /ui/api/decisions/delete` `{id}` | `confirmed` or `false_positive`, always for all (decisions for all and for a chat only); delete resets (through the engine), lifts a derived rule (it stays lifted, `decision: "blocked"`) or deletes a user's vote |
| `GET /ui/api/column-rules`, `POST /ui/api/column-rules/delete` `{id}`, `POST /ui/api/column-rules/widen` `{id}` | rules for whole columns; `widen` makes one hold for all |

**Behind a tunnel.** For the web GUI forward only `/`, `/ui` and `/ui/*` to the service. `/pair`
(it hands the access token to the first caller while pairing is open) never belongs on the
internet. `/v1/*` and `/health` are needed only when the plugin is used from outside the home
network; the API is then on the internet, protected by the key alone. The tunnel must pass `Host` unchanged (or set `X-Forwarded-Host`) and set
`X-Forwarded-Proto: https`; Cloudflare does both and adds `CF-Connecting-IP`. Unauthenticated
requests leave a `rejected` line in the diary; a rate limit or an access policy in front keeps
scanners from filling it.

Limits: a failed request is written down without its chat (the diary has the path, not the body),
so the error count of a chat only includes requests whose path names the chat; the link "Was davor
und danach geschah" shows the diary around the failure instead. Deleting a chat leaves its diary
lines until the next purge.

## Diary: what the service writes down about itself

Every request is recorded in the table `events`, never with request texts or real values (values
appear as placeholders and types only):

- `anonymize` with counts, check levels and timings split into waiting for the lock, detection and
  masking, how many texts were new (the rest came from the caches), new placeholders, open findings;
- the life of a review (`review_opened`, `review_attended`, `review_resolved`, `review_closed` with
  the reason), `decision`, `confidential`;
- `deanonymize` with **placeholders that do not exist in the chat** (a model that invented or
  changed one is the usual reason for a tool call gone wrong);
- `error` with path, error class, message and traceback, `rejected` for refused requests.

Every response carries `x-pii-request-id`. A failing request answers "Interner Fehler im
PII-Dienst (Vorgang <id>)"; the plugin shows that in the chat, and the id finds the entry.

```sh
./vault_ctl.py events --kind error --limit 20
./vault_ctl.py events --session <chat id>
```

`GET /v1/events?session_id=&kind=&before=&limit=` returns the same. The weekly purge removes
entries older than its retention. The web GUI is the comfortable way to read it.

## Load

`tools/bench.py <url> <token> <users> [lines]` runs N concurrent chats against a **test instance**
(own `PII_VAULT_HOME` and port, never the live one). The service does not yet hold 70 concurrent
users; findings and the plan are in [`../docs/plan-last.md`](../docs/plan-last.md).

## Settings (environment)

| Variable | Default | |
|---|---|---|
| `PII_VAULT_HOME` | `~/.pii-vault` | database, token, logs |
| `PII_VAULT_ROUTER_URL` | – (launchd file: `http://127.0.0.1:8424`) | LLM router that manages the users; empty: only the service's token opens |
| `PII_VAULT_ROUTER_TOKEN` | – | key for the router's jobs (data protection, since 1.11.0); empty: no jobs fetched |
| `PII_VAULT_JOBS_EVERY` | `60` | seconds between two asks for jobs |
| `PII_VAULT_IDENTITY_TTL` | 120 | seconds an answer of the router is remembered |
| `PII_VAULT_RISE_TEAM` / `PII_VAULT_RISE_ALL` | 2 / 2 | users of one team / users who share no team that make a false positive a rule for the team / for all; 0 = never |
| `PII_VAULT_NO_RISE` | keys, DB access, IBAN, BIC, card, passport, social security and tax numbers | entity types whose false positives never rise |
| `PII_VAULT_GRACE` | `2` | seconds a new review waits for a review screen to take it |
| `PII_VAULT_GRACE_UNATTENDED` | `0.5` | the same for a chat whose last review nobody took |
| `PII_VAULT_CONFIDENTIAL_MARKERS` | see above | confidentiality markings, comma separated; `off` for none |
| `PII_VAULT_REVIEW_TIMEOUT` | `7200` | a held request ends after two hours |
| `PII_VAULT_MAX_FULL_CHARS` | `400000` | a text with more characters that were never searched gets `fast` instead of `full`; pieces whose names are known do not count |
| `PII_VAULT_DETECT_PROCESSES` | `2` | detection processes, each with the models loaded (about 0.75 GB); `0`: detection on threads of the server process |
| `PII_VAULT_DETECT_THREADS` | `3` (without detection processes `4`) | detections at once per detection process |
| `PII_VAULT_THREADS` | `256` | calls worked on at once |
| `PII_VAULT_CACHE_MB` | `512` | memory the caches may take, in MB of text: masked texts, tables, findings |
| `PII_VAULT_CHATS` | `300` | vaults of this many recently used chats stay in memory; others are read from the database when they come back |
| `PII_VAULT_MODEL_DE`, `PII_VAULT_MODEL_EN` | `de_core_news_md`, `en_core_web_md` | spaCy models |
| `PII_VAULT_EXTRA_ENTITIES` | | optional types on from the start: `URL`, `IP_ADDRESS` |
| `PII_VAULT_OFF_ENTITIES` | `LOCATION` | types neither found nor masked (1.9.0); empty: all on. Since 1.10.0 only the starting value: what is set in the web GUI holds |
| `PII_VAULT_COLUMN_ONLY_ENTITIES` | `ORGANIZATION` | types found only as a table column, never in free text (1.9.0); empty: everywhere. Since 1.10.0 only the starting value |

## Performance

A repeated history costs a hash lookup per text. What costs time is text nobody has seen:

- **Findings per piece of text** are kept in the database (table `detections`) for 30 days after
  their last use. A text is cut at line breaks into pieces whose ends depend on the content
  alone, and line numbers in front of the lines of a file that was read are left out: a file
  searched once – by any chat, or ahead of time through `POST /v1/prepare` – costs only masking
  from then on, whole or in part. Since 1.1.2 the line a reading tool writes in front
  (`Read file …, lines 1-538`) is a piece of its own and white space at the end of a piece does
  not count, so that every piece of a file read whole is the one that was searched ahead.
- **Masked texts** stay valid until a value or spelling the chat learned since can stand in
  them; a change of a value's state (false positive, reset) voids the chat's texts.
- **Masking** tries known values only where they can begin, so it does not grow with the number
  of values a chat holds.
- **Detection runs beside the lock** of the store, in processes of its own (`workers.py`, two with
  three threads each by default; the server process then loads no model), piece by piece; whoever has had the fewest turns goes first, so a short input passes
  a long document. One request is one transaction (WAL).

`full` handles about 60 KB per second on one thread (German text: only the German model runs)
and about 350 KB per second for all users together with the default of two processes. Figures and what is left to do:
`docs/pii-schutz.md` section 11 and `docs/plan-last.md`. One process: caches and the SQLite
connections live in it.

`tools/bench.py … --think 10` puts a pause between the requests of a chat (the model's answer);
`--prepare` sends the documents ahead and hands them to the chats the way `read` does.

## Limits

- The database holds the real values in clear text. It is readable by the owner only;
  put the machine's disk encryption (FileVault) underneath.
- The service speaks plain HTTP. Use it in a trusted network or behind a TLS proxy.
- NER makes mistakes in both directions. Names without a title in running text depend on
  it; that is what the review and the remembered decisions are for.
- Only text is searched. Images and binary attachments pass unseen.
- Names of files and folders sent as `keep` are not masked as persons, organisations or places.

## Tests

```sh
python3.12 -m venv .venv && .venv/bin/pip install -r requirements-dev.txt
.venv/bin/python -m spacy download de_core_news_md && .venv/bin/python -m spacy download en_core_web_md
.venv/bin/python -m pytest tests -q
```

`tests/test_presidio.py` runs the real detectors and is skipped when the models are missing.

- **1.10.0** (13.12.2026): every type on, only in table columns or off, set in the web GUI (page »Arten«) and stored in the vault (`type_states`); the environment gives the starting values. At once for new requests and in the detection processes (the settings travel with each piece), caches keyed by them, a chat's vault read anew after a switch. `GET`/`PUT /v1/types`, `states` in `/health`, every change in the diary (`type_state`). `URL` and `IP_ADDRESS` can be switched on there too.
- **1.9.0** (13.12.2026): places (`LOCATION`) off, organisations only in table columns – detection, masking of stored values, review and `/findings` (`PII_VAULT_OFF_ENTITIES`, `PII_VAULT_COLUMN_ONLY_ENTITIES`, `types` in `/health`); remembered findings per piece are kept per setting. `/findings` marks values masked without a decision in a chat »Automatisch schützen« (`auto`), so that no client lists them as open.
- **1.8.2** (13.12.2026): fixes 1.8.1 – noting a chat's request left a write open in the database when nothing was to be deleted; every request after it failed with »database is locked« (production outage 11:42–11:52, rolled back to 1.8.0).
