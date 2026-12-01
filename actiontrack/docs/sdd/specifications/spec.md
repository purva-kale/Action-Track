# actiontrack — Functional Specification (v0.2 — decisions S-1…S-9 approved, pending final sign-off of the SDD set)

Status legend: **[C]** confirmed by you. Items still tagged **[R]** (recommended) or **[A]** (assumption) were in the v0.1 spec you approved with "yes to all", so they are treated as approved; the tags are kept for traceability.
Architecture is NOT decided here; see `../architecture/arch.md` (proposed). Related: `../requirements/requirements.md`, `../testing/test-cases.md`.

---

## 1. Purpose and scope

`actiontrack` is a local, single-user (small-team) Go CLI that reads Markdown meeting notes from a folder, extracts action items with owner and due date, stores them persistently, lets the user list / filter / complete them, and prepares owner-specific follow-up emails as **Gmail drafts only**.

**In scope [C]:** ingest, extract, store, list, complete, resolve ambiguous owners, follow-up draft generation, draft creation via a Claude Code skill.
**Out of scope [C]:** authentication/authorization, sending email, editing the source notes, LLM-based parsing, microservices, GUI.

## 2. Users and inputs

- Primary user: one person; possibly a small team sharing one machine/store. No login. [C]
- Input: a user-provided folder; only `*.md` files are scanned. [C]
- Sample/fixture data: `notes/` (36 files). It is **read-only**; tests never modify it. [C]
- The tool **never writes to the notes folder**, including completion status. [C]

## 3. Functional requirements

### FR-1 Ingestion
- FR-1.1 Scan the folder for `*.md` files; non-recursive by default, `--recursive` flag to descend. [C, S-9]
- FR-1.2 Skip and warn for: empty files, binary/non-UTF-8 content, non-`.md` files. Warnings are listed in a run report with the reason. Never crash. [C]
- FR-1.3 Keep notes whose date is unknown; mark `date_unknown`. Relative due dates in such notes stay unresolved. [C]
- FR-1.4 Ingestion is idempotent: re-running on unchanged files yields identical stored state; on edited files it updates existing items rather than duplicating them. [C]
- FR-1.5 Each stored item keeps a reference to its source file and line. [C]
- FR-1.6 Items whose source line disappears from an edited note are marked `source_removed` (not deleted). [R]

### FR-2 Meeting metadata
- FR-2.1 Title: first `# Meeting:` heading, else front-matter `title`, else filename. [R]
- FR-2.2 Date, in priority order: `Date:` line (ISO, `9 September 2026`, `Monday, 14 September 2026`), front-matter `date`, date in filename. A header date that cannot be parsed (e.g. "sometime last week") falls back to the filename date and raises a warning. No usable date → `date_unknown`. [R]
- FR-2.3 Attendees: `Attendees:` line or front-matter list. May be absent. [C]

### FR-3 Action-item extraction
- FR-3.1 Extract checkbox items (`- [ ]`, `* [ ]`, `+ [ ]`, `[x]`, `[X]`), Markdown table rows with Owner/Action/Due columns, and `ACTION:` lines. [C]
- FR-3.2 Items inside an "Action items" section: confidence **high**. Items elsewhere: confidence **low**, flagged in output. [C]
- FR-3.3 Never extract from blockquotes (`>`), fenced code blocks, or HTML comments. [R]
- FR-3.4 Nested checkbox items are extracted as independent items. [A]
- FR-3.5 `[x]`/`[X]` → done; `[ ]` → open. Table and `ACTION:` items are open. [R]

### FR-4 Owner identification
- FR-4.1 Owner is the subject before "to" (`Karan to …`), `@name`, or the table Owner cell.
- FR-4.2 A **people registry** (local file) maps full name → email and aliases (`Priya N.`, `@anita`). Registry starts seeded from attendee names; emails added by the user. [C]
- FR-4.3 Resolution order: exact full name / alias → initial-qualified (`Priya N.`) → bare first name narrowed by the meeting's attendees → else `unresolved`. [C]
- FR-4.3a A bare first name that is unique in the whole registry resolves to that person even when the note has no attendee list or the person is not listed as an attendee; in the latter case the item is flagged `owner_not_attendee`.
- FR-4.4 If a bare first name matches more than one registered person among the attendees (or the note has no attendees and the name is ambiguous), the item is `owner = unresolved` with the candidates listed. **The tool never guesses.** [C]
- FR-4.5 `resolve <id> --owner "Full Name"` assigns an owner and records the decision so the same ambiguity (same file + same text) is not asked again. [C]
- FR-4.6 Multi-owner (`Anita & Rahul`, `A, B and C`): one item with several owners, shown in each owner's list. "(with X)" marks X as a helper, not owner. [C for multi-owner; A for helper]
- FR-4.7 `Everyone`, `Team`, `TBD`, `Someone`, or no owner → `unassigned`; excluded from owner emails; visible via `list --unassigned`. [C]

### FR-5 Due-date resolution (deterministic, relative to the meeting date)
Store both the raw phrase and the resolved ISO date. Unresolvable → date empty, raw phrase kept, never a guessed date. [C]

| Phrase | Rule |
|---|---|
| `2026-09-08`, `10 Sep`, `Oct 3rd`, `15 October`, `2 Oct` | Explicit date. No year → year of the meeting date. |
| `Wed 16 Sep` | Explicit date wins; warn if the weekday does not match. |
| `by Friday`, `by Wed` | First such weekday **strictly after** the meeting date. [C] |
| `tomorrow` | Meeting date + 1. |
| `EOD`, `today` | Meeting date. `EOD tomorrow` = meeting date + 1. |
| `end of month` / `end of the month` | Last day of the meeting's month. |
| `by next Tuesday` | That weekday in the **following** calendar week (Mon–Sun). Said Mon 2026-10-05 → 2026-10-13. [C, S-1] |
| `end of next week` | Friday of the following calendar week. [C, S-2] |
| `mid-October`, `before cutover`, `soon` | Unresolved; raw text kept. |
| `from 9 Oct` | Start date, not a deadline → no due date; raw text kept. [C, S-3] |
| `on 2026-10-14` | Event date; treated as the due date. [C, S-3] |

Unqualified `<weekday>` without "next" (e.g. `by Monday` said on a Thursday) = first such weekday strictly after the meeting date, even if that falls in the following calendar week.

- FR-5.1 Items with no due date are never overdue; they are only open. [C]
- FR-5.2 Overdue = open AND due date < as-of date. As-of defaults to today; override with `--as-of YYYY-MM-DD`. [C]

### FR-6 Duplicate detection and lifecycle ("chains")
- FR-6.1 The same commitment recurring across meetings is linked into one **chain** shown as one task in `list`, with its history preserved. [C]
- FR-6.2 Link rule: same resolved owner set AND high similarity of normalized action text (dates, stopwords, "to/the/a" removed). Moderate similarity → flagged "possible duplicate", not merged. Different owners, or unresolved owners, are never auto-merged. [R]
- FR-6.3 If any item in the chain is `[x]`, the whole chain is closed. [C]
- FR-6.4 For a chain still open, the due date is that of the latest item. [C]
- FR-6.5 A later unchecked appearance of an item whose chain was closed reopens it and is flagged. [C, S-6]
- FR-6.6 Exact duplicates within one file (same text twice) get an ordinal and are kept distinct. [A]

### FR-7 Stable identity and re-ingestion
- FR-7.1 Item identity = relative source file path + normalized item text (status marker and date phrase excluded) + ordinal. Changing only the due date or checkbox state updates the item in place. [R]
- FR-7.2 Each chain gets a short, stable, human-usable ID (e.g. `AT-0042`). [R]

### FR-8 Commands [C, from your "yes" to Q15]

| Command | Behaviour |
|---|---|
| `ingest <folder>` | Parse and store; prints run report (files read, skipped + reasons, items, flagged). |
| `list` | Filters: `--status open\|done\|overdue`, `--owner`, `--unassigned`, `--due-before`, `--flagged`; `--as-of`; output table, `--json`, `--csv`. |
| `complete <id>` | Marks the chain done in the store only. Survives re-ingest. |
| `resolve <id> --owner "Full Name"` | Assigns an unresolved owner. |
| `followup --owner <name>` | Dry run: prints the email and writes a draft payload. Never contacts Gmail. |
| `summary` | Per-owner counts of open / overdue / done / unresolved (Q16). |

Completion made via `complete` is stored in the tool's database, not in the notes. A later `[x]` in a note also closes the chain; `complete` is never undone by re-ingest. [C]

### FR-9 Follow-up email
- FR-9.1 One email per owner, containing that owner's open and overdue chains; **overdue first**, then open by due date, then undated. [C]
- FR-9.2 Each line: action text, due date (and raw phrase if unresolved), status, and source reference (meeting title, date, file name). [C]
- FR-9.3 Deterministic template; the email body is produced by the CLI, not by an LLM. [R]
- FR-9.4 `unassigned` and `unresolved` items are never included in an owner's email. [C]
- FR-9.5 Owners without a registry email cannot be drafted; the user is told which and why. [R]
- FR-9.6 The same owner + same item set does not produce a second draft (payload hash recorded after drafting). [C for dedup]
- FR-9.7 Recipient = owner only. No CC, no signature, no sender override in v1. [C, S-8]

### FR-10 Gmail draft creation via Claude Code skill [C: your Q7]
- FR-10.1 A project skill `.claude/skills/followup-draft/SKILL.md` instructs Claude Code to: run `actiontrack followup --owner X`, show the full email to the user, **wait for explicit approval**, then call only the Gmail `create_draft` tool, and report success or failure with the draft ID.
- FR-10.2 The skill never calls any send, reply or forward tool, and never auto-approves. The draft sits in Gmail until the user reviews and sends manually. [C]
- FR-10.3 Technical enforcement in addition to wording: skill `allowed-tools` limited to the draft tool and the CLI; project `settings.json` deny rules for Gmail send / reply / forward / message-modify tools. [R]
- FR-10.4 After a successful draft, the skill calls the CLI to record the draft (hash + draft ID) for FR-9.6. [R]
- FR-10.5 The skill must paste the CLI's email verbatim and may not rewrite, add or drop items. [R]
- Consequence to note: draft creation requires Claude Code with the Gmail connector authorized. The standalone CLI cannot create drafts by itself. Claude is used only as the tool-caller, not for parsing or for authoring text, which keeps your Q14 decision intact. [A, see S-7]

## 4. Non-functional requirements
- NFR-1 No credentials in code, config examples, logs or output. Real emails live only in a gitignored local registry. [C]
- NFR-2 Never crash on malformed input; every skipped or ambiguous case is reported. [C]
- NFR-3 Deterministic output for identical input and as-of date. [R]
- NFR-4 Local persistence; the store location is configurable. [C]
- NFR-5 Idiomatic Go, modular, table-driven tests, no network access in the core (only the skill talks to Gmail). [R]

## 5. Business rules summary
1. Never guess owners or dates. Unresolved is a valid state.
2. Never modify source notes.
3. Never send email.
4. An item is overdue only if open and it has a resolved due date before the as-of date.
5. A completed item in any occurrence closes the chain.
6. Not every checkbox is a task: quoted, fenced, or commented content is ignored.

## 6. Edge cases (to be turned into test cases)
Empty file; binary file named `.md`; `.txt` file with a checkbox; no header/date/attendees; header date "sometime last week"; front-matter notes; `[X]` capital; `*`/`+` bullets; nested items; table row; `ACTION:` line; blockquoted item; fenced-code item; HTML-commented item; `Priya N.` / `@anita` / `Anita & Rahul` / `Lena (with Priya)`; `Everyone`/`Team`/`Someone`/`TBD`; two Priyas and two Rahuls; no attendees; weekday + date mismatch; meeting on a Friday with "by Friday"; due date earlier than meeting date; same text twice in one file; re-ingest of an edited note; deleted line; owner without email; same owner re-drafted; Gmail failure.

## 7. Acceptance criteria
As proposed earlier (AC1–AC17), with these changes after your answers:
- AC14 becomes: the skill's allowed tools contain no send/reply/forward tool; deny rules exist; a static test fails if any send-capable tool name appears in the skill or in code; a draft is only created after an explicit approval in the session.
- AC6/AC8/AC9 are measured against a hand-labelled **golden file** (per-item expected owner, status, due date, chain), which we create together after you approve this spec.
- AC15 reworded: success or failure of draft creation is reported in the Claude Code session (replacing "popup"), and the failure is not silent.

## 8. Notes on the dataset and the LLM decision
Rule-based extraction covers every syntactic variant seen in the 36 files. The hard cases (two Rahuls, two Priyas, "mid-October", "TBD") cannot be fixed by an LLM either; they need the registry and `resolve`. LLM parsing is **not** used. [C]

## 9. Decision log (all approved)

| ID | Decision |
|---|---|
| S-1 | "next <weekday>" = that weekday in the following Mon–Sun week |
| S-2 | "end of next week" = Friday of the following week |
| S-3 | `from <date>` → no due date; `on <date>` → due date |
| S-4 | Test emails: you will supply 1–2 addresses; until then `example.com` placeholders; real addresses only in the gitignored registry. **Still outstanding: the actual addresses.** |
| S-5 | Project lives in `actiontrack/` beside `notes/` |
| S-6 | Later unchecked appearance reopens a closed chain and is flagged |
| S-7 | Drafting works only via Claude Code (tool-caller only) |
| S-8 | No CC / signature / sender in v1 |
| S-9 | Recursion off by default, `--recursive` flag |
