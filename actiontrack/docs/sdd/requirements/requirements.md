# actiontrack — Business Requirements (v0.2)

Change from v0.1: dataset counts corrected against the actual `notes/` folder (v0.1 listed 38 files instead of 36); date-presence statistic corrected; precision/recall measurement method, duplicate handling and date handling clarified. No product decision changed and no feature added.

Audience: product owner / reviewers. Technical detail lives in `../specifications/spec.md` (FR-ids) and is traced from here.

## 1. Problem statement
Meeting commitments are written into Markdown notes in inconsistent formats. Nobody can quickly answer "what is still open, who owns it, what is overdue?", and follow-up emails are written by hand. Items also repeat across weekly meetings (reworded, new due date) so manual counting is unreliable.

## 2. Objective
Reduce the manual effort of tracking meeting commitments and preparing follow-ups, using a local CLI that reads notes, tracks items persistently, and prepares (never sends) Gmail drafts.

## 3. Users
| User | Need |
|---|---|
| Primary: individual (internal tool) | See open / overdue / done items, mark complete, prepare follow-ups |
| Secondary: small team sharing a machine | Per-owner views; owners with the same first name stay distinct (Priya Nair / Priya Shah, Rahul Mehta / Rahul Verma) |
No login or role model. [C]

## 4. Business requirements
| ID | Requirement | Spec |
|---|---|---|
| BR-1 | Process a folder of Markdown meeting notes without failing on bad files | FR-1 |
| BR-2 | Extract action items with owner, due date and source reference | FR-2, 3, 4, 5 |
| BR-3 | Never mis-assign: ambiguous owners / dates are flagged, not guessed (see §4.2) | FR-4.4, FR-5 |
| BR-4 | Collapse the same commitment repeated across meetings into one tracked task when the match is confirmed; flag uncertain matches for user review (see §4.1) | FR-6, 7 |
| BR-5 | List and filter by status (open / done / overdue), owner, due date | FR-8 |
| BR-6 | Mark items complete, persistently, without touching the notes | FR-8, §2 |
| BR-7 | Generate an owner-specific follow-up email, overdue first, with source references | FR-9 |
| BR-8 | Create it only as a Gmail draft, after explicit approval; a human sends it | FR-10 |
| BR-9 | Handle sensitive data safely (no credentials in code/logs; real emails not in the repo) | NFR-1 |
| BR-10 | Keep the solution simple: local, modular, no unnecessary services, deterministic parsing | NFR, §8 |

### 4.1 Duplicate handling (clarifies BR-4; no new behaviour)
| Situation | Required outcome |
|---|---|
| **Confirmed duplicate**: same resolved owner(s) and clearly the same commitment recurring in a later meeting (reworded, new due date, or ticked `[x]`) | Linked into **one tracked task**; every occurrence and its source reference is kept; a `[x]` in any occurrence closes the task; an open task shows the latest due date |
| **Uncertain match**: same owner but only partly similar wording | **Not merged.** Each item stays a separate task, marked `possible_duplicate`, visible to the user for review (`list --flagged`) |
| Different owners, or an unresolved owner | Never merged automatically |
| Different commitments that merely share words or an owner | Never merged |
Principle: a wrongly merged task hides work, so an uncertain match is flagged instead of merged. Success is measured as zero false merges (AC9).
Open question OQ-1: the approved commands do not include a way for the user to confirm or reject a flagged possible duplicate (see §10).

### 4.2 Date handling (clarifies BR-3; no new behaviour)
Every item is in exactly one of three states; they are never conflated:
| State | Meaning | Stored | Overdue? |
|---|---|---|---|
| **Missing** | The item has no due phrase at all | No date, no phrase | Never overdue; only open |
| **Resolved** | The phrase maps to exactly one calendar date by the approved rules (explicit date, weekday after the meeting, `tomorrow`, `EOD`, `end of month`, `next <weekday>`, `end of next week`, `on <date>`) | ISO date **and** the original phrase | Overdue if open and date < as-of date |
| **Ambiguous / unresolved** | A phrase exists but cannot yield a single deadline (e.g. `mid-October`, `before cutover`, `for November`, `from 9 Oct` which is a start not a deadline, or a relative phrase in a note whose meeting date is unknown) | **No date**, original phrase kept, flagged | Never overdue; shown as "date unresolved" |
Rules: the original phrase is always preserved as written; an unresolved date is never guessed or approximated; a meeting date taken from the filename because the header date is unreadable is flagged. Missing and ambiguous dates are reported separately so users can tell "nobody set a date" from "a date was mentioned but could not be understood".

## 5. Scope
In: ingest, extract, store, list/filter, complete, resolve owners, follow-up payload, draft creation through a Claude Code skill.
Out: authentication/authorization, sending email, writing back to notes, LLM parsing, web UI, multi-machine sync, recurring-meeting scheduling, reminders/notifications.

## 6. Success criteria (summary; full list AC1–AC17 in `../testing/test-cases.md`)
1. All 36 files in the sample folder are processed without a crash; the 3 files that are not ingestable as notes (1 empty, 1 binary, 1 `.txt`) are reported as skipped, and the other 33 are ingested.
2. ≥ 98% precision and recall of the 119 true action items against the hand-labelled golden file (method in §7.1).
3. Zero wrong owner or date guesses; ambiguity is always surfaced.
4. Duplicate chains merged correctly with zero false merges; list / filter / complete are reliable and idempotent.
5. Owner drafts contain exactly that owner's open + overdue items; no send path exists.

## 7. Dataset-derived facts that drive the requirements
All figures below were re-checked against the files in `notes/` (not carried over from earlier drafts).

**Files: 36 in total** (v0.1 listed 32 + 1 + 2 + 1 + 1 + 1 = 38 because the two front-matter notes were counted twice, once as "standard" and once as "front-matter"; the correct standard count is 30).
| Category | Count | Files |
|---|---|---|
| Standard note with `# Meeting:` header | 30 | all other dated `2026-09-01` … `2026-10-14` `.md` files |
| YAML front-matter note | 2 | `2026-09-16-standup.md`, `2026-09-30-standup.md` |
| No header, date or attendees | 1 | `untitled.md` |
| Empty file | 1 | `2026-09-09-notes-final-v2.md` |
| Binary content named `.md` | 1 | `scratch.md` |
| Non-Markdown file | 1 | `2026-09-19-offsite-draft.txt` |
| **Total** | **36** | 30 + 2 + 1 + 1 + 1 + 1 |
Ingested as notes: 33 (30 + 2 + 1). Skipped with a warning: 3. Only `*.md` files are scanned, so the `.txt` is reported as non-Markdown.

**Action items: 119 true items** (counted in the files, then confirmed line by line in the golden file)
- 118 lines match a checkbox pattern in `*.md` files. One of them (`2026-10-09-security-review.md`, line 10) sits inside a fenced code block and is a false positive: 118 − 1 = 117 checkbox items.
- Plus 1 table row and 1 `ACTION:` line (both in `2026-09-30-q4-offsite.md`) = **119**.
- 13 are already ticked done (`[x]` or `[X]`).
- The 3 deliberate false positives that must not become tasks: the blockquoted refund line (`2026-09-21-incident-review.md`, line 9), the fenced-code line above (line 10 of the security review), and the HTML-commented item (`2026-10-09-security-review.md`, line 13). Only the code-fence line is inside the 118; the other two do not match the checkbox pattern because of their `>` and `<!--` prefixes.
- The checkbox in `2026-09-19-offsite-draft.txt` is outside the 118 and the 119 because `.txt` files are not scanned.
- 11 items are outside any "Action items" section (9 in `2026-09-30-q4-offsite.md`, 2 in `untitled.md`); 108 are inside one.

**People**
- Two Priyas and two Rahuls; owner forms: `Name`, `Name X.`, `@name`, `A & B`, `X (with Y)`, `Everyone/Team/Someone/TBD`.
- 7 items have an owner that cannot be determined from the note (bare Priya or Rahul where more than one person fits); 5 are for `Everyone`, `Team`, `Someone` or `TBD` and so have no owner.

**Due dates (119 items)**
- 76 (64%) have a phrase that resolves to a date under the approved rules.
- 7 (6%) have a phrase that cannot yield a deadline (`before cutover`, `before the next review`, `mid-October`, `for November`, two `from 9 Oct`, and a `by Friday` in the note with no meeting date).
- 36 (30%) have no due phrase at all.
- v0.1 said "about half have no due date"; that was wrong. Phrases include absolute, weekday, relative and fuzzy forms.
- Many commitments recur across meetings; a later `[x]` is the only evidence an earlier item is closed. The golden file currently lists 21 chains: 18 with two or three occurrences (11 done, 7 still open) and 3 single-occurrence entries, two of which are flagged `possible_duplicate` for review and one of which must not be merged with a similar item.
- Notes contain **no email addresses**; a local people registry is required.

### 7.1 How precision and recall are established
The approved acceptance targets (AC4–AC9) are measured against the golden file `testdata/golden/items.json`, not against opinion or the parser's own output.
1. **Ground truth.** The golden file lists, by file and line, every one of the 119 true items with its expected owner(s) (or "unresolved" / "unassigned"), status, due date and original phrase, and chain. It also lists the 3 files to skip and the 3 false positives that must not be extracted. It was drafted from the notes and its internal consistency was checked by script (119 items, 13 done, line numbers and checkbox states agree with the files); **it is not yet reviewed by the product owner, and until it is approved the measurements below have no authority.**
2. **Matching.** An extracted item is a true positive when its file and line equal a golden item.
3. **Definitions.**
   - Precision = true positives ÷ all items extracted. Recall = true positives ÷ 119.
   - Extracted but not in the golden file = false positive (including any of the 3 planted traps); in the golden file but not extracted = false negative.
   - ≥ 98% of 119 means at most 2 false negatives and at most 2 false positives; the 3 planted traps have zero tolerance.
4. **Field accuracy is measured separately** for status, owner, due date and chain, each against the same file:
   - A field that the golden file marks as "unresolved" is correct only if the tool also reports it as unresolved.
   - A wrong guess counts as an error even if a lucky value would have matched; the target for wrong owner or date guesses is zero.
   - Chain correctness counts zero false merges as a hard requirement.
5. **Limits.** One dataset of 36 files proves the tool on this dataset, not on every future note format. The same author wrote the golden file and the tool design, so independent review of the golden file is the control for that bias.

## 8. Constraints
Go; CLI; local persistent storage; local execution; Gmail via the Gmail MCP connector, **draft creation only**; no hardcoded credentials; no LLM for parsing (LLM only if tests later show a gap, with your approval).

## 9. Assumptions and risks
| ID | Item | Mitigation |
|---|---|---|
| R-1 | Draft creation needs Claude Code + authorized Gmail connector; standalone CLI cannot draft | Accepted (S-7); CLI still produces the full email for copy/paste |
| R-2 | Hard ambiguities cannot be solved by parsing | `unresolved` state + `resolve` command + registry |
| R-3 | Chain linking could merge distinct tasks | Conservative thresholds, owner must match, "possible duplicate" flag instead of auto-merge |
| R-4 | Skill wording alone does not guarantee no send | Tool allow-list + deny rules + static test (FR-10.3) |
| R-5 | Test emails not yet supplied | Placeholders until provided (S-4) |
| R-6 | Overdue results depend on today's date; data ends Oct 2026 | `--as-of` flag; tests pin the date |
| R-7 | Golden file is drafted by the same party that designs the tool and is unreviewed | Product-owner review (gate G1) before it becomes the test oracle |

## 10. Open questions (decisions needed; nothing here has been implemented or assumed)
| ID | Question |
|---|---|
| OQ-1 | Flagged possible duplicates are visible via `list --flagged`, but no approved command lets the user confirm (merge) or reject one. Is "flag only" acceptable for v1, or do you want a way to act on it (a new feature that would need approval)? |
| OQ-2 | `untitled.md` has no "Action items" section, so under spec FR-3.2 its 2 items are low confidence; the golden file currently flags only the 9 offsite items as low confidence. Correct the golden file, or change the rule for notes without any section structure? (The golden file and spec were not changed in this task.) |
