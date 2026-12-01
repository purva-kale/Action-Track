# actiontrack — Test Strategy and Test Cases (v0.1)

Fixed as-of date for all dataset tests: **2026-10-15** unless stated. Dataset: `notes/` (read-only, 36 files). Expected values below were derived by hand from the notes and must be confirmed in the golden-file review (plan M0).

## 1. Test levels
| Level | Scope |
|---|---|
| Unit | dates, ingest parser, people resolver, chains, email renderer (table-driven) |
| Golden | Full `notes/` ingest vs `testdata/golden/items.json` |
| Integration | CLI commands on a temp store; re-ingest/idempotency; complete/resolve persistence |
| Property/Fuzz | Parser and dates never panic on arbitrary input |
| Safety | No send path, no secrets, notes unmodified |
| Manual | Skill dry run: one draft to a test address, verified in Gmail Drafts, **not sent** |

## 2. Dataset expectations (file-level)
| Expectation | Value |
|---|---|
| Files scanned `.md` | 35 (the `.txt` is ignored by FR-1.1) |
| Skipped with warning | `2026-09-09-notes-final-v2.md` (empty), `scratch.md` (binary); `.txt` file reported as non-md |
| Items extracted (true candidates) | 119 (incl. 2 from `untitled.md`; 1 table row + 1 `ACTION:` in the offsite note) |
| Done on ingest | 13 (`[x]`/`[X]`) |
| False positives that must NOT appear | blockquote refund line (09-21), code-fence template (10-09), HTML-commented hardware tokens (10-09) |
| Per-file counts | 09-01:4 · 09-02:2 · 09-03:4 · 09-08:4 · 09-09-qa:2 · 09-10:4 · 09-14:4 · 09-15:4 · 09-16:2 · 09-17:4 · 09-18:5 · 09-21:4 · 09-22:4 · 09-23:2 · 09-24:4 · 09-25:2 · 09-28:4 · 09-29:4 · 09-30-offsite:9 · 09-30-standup:2 · 10-01:4 · 10-02:4 · 10-03:2 · 10-05:4 · 10-06:4 · 10-07:2 · 10-08:4 · 10-09:4 · 10-10:3 · 10-12:4 · 10-13:4 · 10-14:4 · untitled:2 |

## 3. Test cases

Format: ID · Scenario · Input · Expected · Traces to.

### 3.1 Ingestion (FR-1, FR-2)
| ID | Scenario | Expected | Traces |
|---|---|---|---|
| TC-ING-01 | Ingest whole `notes/` | Exit 0, no panic, run report lists 3 non-ingested files with reasons | AC1, AC2 |
| TC-ING-02 | Empty `.md` | Skipped, warning `empty` | FR-1.2 |
| TC-ING-03 | Binary file named `.md` (`scratch.md`) | Skipped, warning `binary` | FR-1.2 |
| TC-ING-04 | `.txt` with checkbox | Not scanned / reported non-md; no items | FR-1.1 |
| TC-ING-05 | `untitled.md` no header/date/attendees | 2 items, meeting `date_unknown`, title = filename; `Priya … by Friday` due unresolved | FR-1.3 |
| TC-ING-06 | Header `Date: sometime last week` (10-03) | Date falls back to filename 2026-10-03, flag `header_date_fallback` | FR-2.2 |
| TC-ING-07 | Date formats | `2026-09-01`, `9 September 2026`, `Monday, 14 September 2026`, front-matter `date:` all parse | FR-2.2 |
| TC-ING-08 | Front-matter attendees list `[A, B]` | Attendees parsed | FR-2.3 |
| TC-ING-09 | Missing attendees (09-23) | Attendees empty, no error | FR-2.3 |
| TC-ING-10 | Folder has no `.md` / folder missing | Clear error, exit 1, no store changes | FR-1 |
| TC-ING-11 | `--recursive` | Subfolder notes included only with flag | FR-1.1 |
| TC-ING-12 | Re-ingest unchanged | Identical stored state (row counts, IDs) | FR-1.4, AC10 |
| TC-ING-13 | Edit a due date / tick a box in a copy of a note, re-ingest | Item updated in place, no duplicate | FR-7.1 |
| TC-ING-14 | Delete an item line in a copy, re-ingest | Item `source_removed`, not listed as open | FR-1.6 |
| TC-ING-15 | Read-only guarantee | All note files byte-identical (hash) after every command | NFR, §2 |

### 3.2 Extraction (FR-3)
| ID | Scenario | Expected | Traces |
|---|---|---|---|
| TC-EXT-01 | Bullets `-`, `*`, `+` | All extracted (e.g. 10-02, 09-30 offsite) | FR-3.1 |
| TC-EXT-02 | `[x]` and `[X]` | Both done (10-02 `[X]`) | FR-3.5 |
| TC-EXT-03 | Nested sub-item (offsite Karan under Meera) | Extracted as separate item | FR-3.4 |
| TC-EXT-04 | Table row `Anita \| Refresh the brand kit \| 2026-10-09` | Item: owner Anita Desai, due 2026-10-09, open | FR-3.1 |
| TC-EXT-05 | `ACTION: Karan to circulate the offsite summary tomorrow` | Item, owner Karan Joshi, due 2026-10-01 | FR-3.1 |
| TC-EXT-06 | Items outside "Action items" (offsite) | Extracted with `low_confidence` flag; items in "Action items" are high | FR-3.2 |
| TC-EXT-07 | Blockquoted checkbox (09-21 refund) | Not extracted; the real "Karan to refund…" under Action items is | FR-3.3, AC3 |
| TC-EXT-08 | Fenced code item (10-09) | Not extracted | FR-3.3 |
| TC-EXT-09 | HTML-commented item (10-09), also multi-line comment | Not extracted | FR-3.3 |
| TC-EXT-10 | Per-file item counts | Match §2 table | AC4 |
| TC-EXT-11 | Item text with em dash `Priya N. … — by Friday` | Owner, text, due split correctly | FR-3 |
| TC-EXT-12 | Fuzz arbitrary bytes / Markdown | No panic | NFR-2 |

### 3.3 Owners (FR-4)
| ID | Scenario | Expected | Traces |
|---|---|---|---|
| TC-OWN-01 | Bare `Priya` with only Priya Nair attending (09-01) | Priya Nair | FR-4.3 |
| TC-OWN-02 | Bare `Rahul` with only Rahul Verma attending (09-03) | Rahul Verma | FR-4.3 |
| TC-OWN-03 | Bare `Priya` with both Priyas attending (09-17, 10-08) | `unresolved`, candidates Nair + Shah, flag | FR-4.4, AC7 |
| TC-OWN-04 | `Priya N.` / `Priya S.` (09-29) | Nair / Shah | FR-4.3 |
| TC-OWN-05 | `@anita` (09-18) | Anita Desai | FR-4.1 |
| TC-OWN-06 | `Anita & Rahul` (09-18; attendees Rahul Mehta only) | One item, owners Anita Desai + Rahul Mehta | FR-4.6 |
| TC-OWN-07 | `Lena (with Priya)` | Owner Lena Fischer; helper Priya recorded, not owner | FR-4.6 |
| TC-OWN-08 | `Everyone`, `Team`, `Someone`, `TBD`, no owner | `unassigned`; excluded from emails; shown by `list --unassigned` | FR-4.7 |
| TC-OWN-09 | Offsite bare `Priya`, `Rahul` (nine attendees) | Both unresolved | FR-4.4 |
| TC-OWN-10 | 10-07 `Rahul to review Anita's PR` (both Rahuls) | Unresolved | FR-4.4 |
| TC-OWN-11 | 09-23 no attendees: `Sam` unique in registry; `Rahul` ambiguous | Sam Okafor (resolved); Rahul unresolved | FR-4.3a |
| TC-OWN-12 | `resolve AT-… --owner "Rahul Verma"` | Item assigned; decision persists after re-ingest | FR-4.5 |
| TC-OWN-13 | Resolve with name not in registry | Error, no change | FR-4.5 |
| TC-OWN-14 | Same first name, different last initials (Gauravi S./K. style, synthetic) | Kept distinct | Q3 requirement |
| TC-OWN-15 | Owner not an attendee but unique in registry | Resolved + `owner_not_attendee` | FR-4.3a |
| TC-OWN-16 | Registry seeding | 9 distinct people from attendees; existing entries preserved | FR-4.2 |

### 3.4 Due dates (FR-5) — meeting date → phrase → expected
| ID | Meeting (weekday) | Phrase | Expected |
|---|---|---|---|
| TC-DUE-01 | 2026-09-01 (Tue) | `by Friday` | 2026-09-04 |
| TC-DUE-02 | 2026-09-01 | `by Thursday` | 2026-09-03 |
| TC-DUE-03 | 2026-09-01 | `by 2026-09-08` | 2026-09-08 |
| TC-DUE-04 | 2026-09-03 (Thu) | `by 10 Sep` | 2026-09-10 |
| TC-DUE-05 | 2026-09-03 | `by Monday` | 2026-09-07 |
| TC-DUE-06 | 2026-09-03 | `by end of next week` | 2026-09-11 (S-2) |
| TC-DUE-07 | 2026-09-08 (Tue) | `by Wed` | 2026-09-09 |
| TC-DUE-08 | 2026-09-10 (Thu) | `by tomorrow` / `by tomorrow` | 2026-09-11 |
| TC-DUE-09 | 2026-09-14 (Mon) | `by Wed 16 Sep` | 2026-09-16, no mismatch flag |
| TC-DUE-10 | 2026-09-14 | `by end of month` | 2026-09-30 |
| TC-DUE-11 | 2026-09-21 (Mon) | `by EOD tomorrow` | 2026-09-22 |
| TC-DUE-12 | 2026-09-30 (Wed) | `by Oct 3rd` | 2026-10-03 |
| TC-DUE-13 | 2026-09-30 | `by Friday` | 2026-10-02 |
| TC-DUE-14 | 2026-09-30 | `by mid-October` | unresolved, raw kept |
| TC-DUE-15 | 2026-09-30 | `results due 15 October` | 2026-10-15 |
| TC-DUE-16 | 2026-10-02 (Fri) | `by Wednesday` | 2026-10-07 |
| TC-DUE-17 | 2026-10-05 (Mon) | `by next Tuesday` | 2026-10-13 (S-1) |
| TC-DUE-18 | 2026-10-06 (Tue) | `by tomorrow` / `by Thursday` | 2026-10-07 / 2026-10-08 |
| TC-DUE-19 | 2026-10-06 | `on 2026-10-14` | 2026-10-14 (S-3) |
| TC-DUE-20 | 2026-09-29 | `from 9 Oct` | no due; raw kept (S-3) |
| TC-DUE-21 | 2026-10-08 (Thu) | `by EOD` | 2026-10-08 |
| TC-DUE-22 | 2026-10-03 fallback date (Sat) | `by Friday` | 2026-10-09 |
| TC-DUE-23 | `untitled.md` (no date) | `by Friday` | unresolved |
| TC-DUE-24 | Friday meeting `by Friday` (synthetic) | Following Friday (strictly after) |
| TC-DUE-25 | Weekday/date mismatch (synthetic `Thu 16 Sep`) | Explicit date wins, flag `weekday_mismatch` |
| TC-DUE-26 | Year rollover (synthetic Dec meeting, `by 5 Jan`) | Next-year January |
| TC-DUE-27 | Leap/month-end (synthetic `end of month` in Feb 2028) | 2028-02-29 |
| TC-DUE-28 | No due phrase | Empty due, never overdue |

### 3.5 Status, overdue, filtering (FR-5.2, FR-8)
| ID | Scenario | Expected |
|---|---|---|
| TC-LST-01 | `list --status open --as-of 2026-10-15` | Matches golden open chains |
| TC-LST-02 | `list --status overdue` | Only open + resolved due < as-of; undated items excluded |
| TC-LST-03 | `list --status done` | Matches golden done chains |
| TC-LST-04 | Filter by owner (full name; ambiguous first name rejected with candidates) | Exact golden result |
| TC-LST-05 | `--due-before`, `--unassigned`, `--flagged` | Exact golden result |
| TC-LST-06 | `--json`, `--csv` | Valid, same data as table |
| TC-LST-07 | Due date equals as-of date | Not overdue (due today) |
| TC-LST-08 | `--as-of` omitted | Uses today's date |
| TC-LST-09 | `complete AT-…` then list | Chain done; persists after re-ingest and process restart |
| TC-LST-10 | Complete unknown/already-done ID | Clear error / no-op message, exit non-zero for unknown |
| TC-LST-11 | `summary` | Per-owner counts equal golden |

### 3.6 Chains (FR-6, FR-7)
Expected chains (golden review pending):
| ID | Chain (owner, text) | Occurrences | Expected |
|---|---|---|---|
| TC-CHN-01 | Priya Nair — send revised quote to Acme | 09-01, 09-08, 09-15 `[x]` | One chain, done |
| TC-CHN-02 | Rahul Mehta — set up staging environment | 09-01, 09-08 `[x]` | One chain, done |
| TC-CHN-03 | Sam Okafor — confirm cloud budget | 09-01, 09-15, 09-22 `[x]` | One chain, done |
| TC-CHN-04 | Karan Joshi — export last quarter invoices | 09-03, 09-17 `[x]` | One chain, done |
| TC-CHN-05 | Priya Nair — notify customers about maintenance window | 09-29, 10-08 `[x]` | One chain, done |
| TC-CHN-06 | Rahul Mehta — deploy beta to staging | 10-01, 10-06, 10-13 `[x]` | One chain, done |
| TC-CHN-07 | Anita Desai — finalise welcome-email copy | 09-14, 09-24, 10-05 `[x]` | One chain, done |
| TC-CHN-08 | Priya Shah — acceptance tests for signup flow | 09-14, 09-24 `[x]` | One chain, done |
| TC-CHN-09 | Karan Joshi — approve Q4 cloud spend | 09-30, 10-02 `[X]` | One chain, done |
| TC-CHN-10 | Meera Iyer — book renewal call with Acme's CTO | 09-10, 09-28, 10-14 `[x]` | One chain, done |
| TC-CHN-11 | Meera Iyer — send Acme the procurement form | 09-22, 10-01 `[x]` | One chain, done |
| TC-CHN-12 | Karan Joshi — freeze invoice edits from 9 Oct | 09-29, 10-08 (identical) | One chain, **open** (never ticked) |
| TC-CHN-13 | Rahul Verma — review schema mapping doc | 09-03, 09-17 | One chain, open |
| TC-CHN-14 | Rahul Mehta — fix the pagination bug | 09-15, 09-22 | One chain, open |
| TC-CHN-15 | Priya Nair — renewal one-pager | 09-28, 10-14 | One chain, open |
| TC-CHN-16 | Anita Desai — share (updated) wireframes | 09-15, 09-22 merged; 09-01 "first wireframes" | 09-15/09-22 merged; 09-01 either merged or flagged `possible_duplicate` — decide at golden review |
| TC-CHN-17 | Meera — "ask Acme for procurement contact" vs "send Acme the procurement form" | Must **not** merge | AC9 |
| TC-CHN-18 | Same text, different owners (Priya Nair vs Priya Shah) | Never merged | FR-6.2 |
| TC-CHN-19 | Unresolved owner items | Never auto-merged | FR-6.2 |
| TC-CHN-20 | Chain closed, later unchecked occurrence (synthetic) | Reopened + `reopened` flag | FR-6.5 |
| TC-CHN-21 | Due of open chain | Latest occurrence's due (e.g. staging deploy, wireframes) | FR-6.4 |
| TC-CHN-22 | Identical text twice in one file | Two items by ordinal, stable across re-ingest | FR-6.6 |
| TC-CHN-23 | Chain IDs stable across re-ingest and when notes are added | IDs unchanged | FR-7.2 |
| TC-CHN-24 | Zero false merges across dataset | 0 | AC9 |

### 3.7 Follow-up email (FR-9)
| ID | Scenario | Expected |
|---|---|---|
| TC-EML-01 | `followup --owner "Karan Joshi"` (dry run) | Prints email; exit 0; no payload sent anywhere |
| TC-EML-02 | Content | Only Karan's open + overdue chains; none of others'; no done items | AC13 |
| TC-EML-03 | Order | Overdue first (oldest due first), then open with due, then undated |
| TC-EML-04 | Line format | Action, due (and raw phrase if unresolved), meeting title/date, file name and line |
| TC-EML-05 | Unresolved/unassigned items | Excluded from every owner's email |
| TC-EML-06 | Owner has multiple owners on one item (Anita & Rahul) | Appears in both owners' emails |
| TC-EML-07 | Owner without registry email | Error naming owner; no payload |
| TC-EML-08 | Owner with nothing open | Message "no open items", no payload |
| TC-EML-09 | Ambiguous owner name argument (`--owner Priya`) | Error listing candidates |
| TC-EML-10 | Deterministic | Same input + as-of → same body and hash |
| TC-EML-11 | `--record-draft` then same payload again | Second request refused, shows existing draft; `--force` overrides |
| TC-EML-12 | Note text containing shell/markdown/prompt-like content | Rendered as plain text data; never executed |
| TC-EML-13 | Payload JSON | Contains to, subject, body, item_ids, hash, as_of; matches schema |

### 3.8 Gmail skill & safety (FR-10, AC14–16)
| ID | Scenario | Expected |
|---|---|---|
| TC-SAF-01 | Static check of `SKILL.md` allowed-tools | Contains `create_draft` and the CLI only; no send/reply/forward/trash/label tools |
| TC-SAF-02 | `.claude/settings.json` | Deny rules present for Gmail send, reply, forward and other mutating tools |
| TC-SAF-03 | Repo grep | No send-capable tool name or Gmail API call in Go code |
| TC-SAF-04 | Skill flow (manual) | Email shown first; without explicit approval nothing is created |
| TC-SAF-05 | Skill flow (manual) | After approval exactly one draft appears in Gmail Drafts for the test address; nothing in Sent |
| TC-SAF-06 | Draft failure (manual: e.g. connector unauthorized) | User told "failed" with reason; no `record-draft`; non-silent |
| TC-SAF-07 | Draft success reporting | Success message includes draft ID; `record-draft` called |
| TC-SAF-08 | Credential scan | No tokens/secrets/real emails in repo, logs, output, test fixtures |
| TC-SAF-09 | Log inspection | Emails never logged |
| TC-SAF-10 | Skill edits body (negative) | Review checks payload fields unchanged between CLI and `create_draft` |

### 3.9 CLI / non-functional
| ID | Scenario | Expected |
|---|---|---|
| TC-CLI-01 | Unknown command/flag | Usage message, exit 2 |
| TC-CLI-02 | Invalid `--as-of` | Error, exit 2 |
| TC-CLI-03 | Missing registry file | Helpful error / offers seeding |
| TC-CLI-04 | Corrupt/locked DB | Clear error, exit 1, no data loss |
| TC-CLI-05 | Concurrent ingest (two processes) | One waits or fails cleanly; no corruption |
| TC-NFR-01 | Ingest 36 files | < 2 s on a normal laptop (sanity bound, AC17) |
| TC-NFR-02 | Determinism | Two runs, same inputs → identical `list --json` |
| TC-NFR-03 | `go test -race ./...`, `go vet`, `gofmt -l` | Clean |

## 4. Acceptance criteria → test mapping
| AC | Covered by |
|---|---|
| AC1 no crash | TC-ING-01, TC-EXT-12 |
| AC2 skipped files reported | TC-ING-02/03/04 |
| AC3 false positives = 0 | TC-EXT-07/08/09 |
| AC4 recall/precision ≥ 98% | Golden test + TC-EXT-10 |
| AC5 done status 100% | TC-EXT-02, golden |
| AC6 owner ≥ 95%, 0 wrong guesses | TC-OWN-*, golden |
| AC7 ambiguity flagged | TC-OWN-03/09/10 |
| AC8 dates ≥ 95%, 0 wrong | TC-DUE-*, golden |
| AC9 chains, 0 false merges | TC-CHN-* |
| AC10 idempotent | TC-ING-12/13, TC-NFR-02 |
| AC11 filters exact | TC-LST-* |
| AC12 complete persists | TC-LST-09 |
| AC13 owner email content | TC-EML-02/05/06 |
| AC14 no send path | TC-SAF-01/02/03/05 |
| AC15 draft result reported | TC-SAF-06/07 |
| AC16 no secrets | TC-SAF-08/09 |
| AC17 performance | TC-NFR-01 |

## 5. Golden file (to be produced in plan M0)
`testdata/golden/items.json`: one record per true item — `file`, `line`, `kind`, `confidence`, `owner(s)` or `unresolved(candidates)`, `status`, `due` (or `unresolved`/none), `chain_id`; plus the list of expected skips and false positives. Drafted by me from the notes, reviewed by you (all unresolved owners, all chains, and a sample of dates) before it becomes the test oracle.
