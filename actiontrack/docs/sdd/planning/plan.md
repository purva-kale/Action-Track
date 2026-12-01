# actiontrack — Implementation Plan (v0.2)

Status labels used here: **Confirmed** = in an approved SDD document or `CLAUDE.md`; **Recommendation** = my suggestion, not binding until you approve; **Question** = needs your decision before the affected task starts.
This plan changes no requirement, specification or architecture decision. It was checked against `CLAUDE.md`, `requirements.md` (v0.2), `spec.md` (v0.2), `arch.md` (v0.2, D-1…D-11 approved), `modules.md` and `test-cases.md`.

Change from v0.1: the 11 milestones were replaced by 48 small tasks in the 12 phases you specified. Gates, Definition of Done and the risk register were kept and updated.

## 1. How work proceeds (Confirmed, `CLAUDE.md` §2, §3, §12)
- Flow: Requirement → Specification → Task → Implementation → Test. One task at a time, sequentially, **no subagents, no parallel work**.
- Each task ends at an **approval checkpoint**: I report modified files and real test output, then stop and wait for you.
- Per task I: read the requirement and spec, state the approach briefly, implement only that scope, run `gofmt`, `go vet`, `go test -race ./...`, report honestly (including failures and skips).
- Never modify `notes/`. Tests copy fixtures into `t.TempDir()` and use temp databases and an injected clock, never `time.Now()` in tests.
- Third-party dependencies: only the three already approved in the architecture, each added in the task that first needs it: `modernc.org/sqlite` (D-1, TASK-004), `gopkg.in/yaml.v3` (D-4, TASK-017), `github.com/spf13/cobra` (D-3, TASK-030). Everything else is the standard library. No `go-cmp` unless you approve it (`CLAUDE.md` §5).
- `git init` is **not** run (`CLAUDE.md` §11); `.gitignore` is still written so it works if you initialise later.
- Stable IDs: `TASK-nnn` (this plan). Traceability uses the approved IDs: BR-n (requirements), FR-n / NFR-n (spec), AC-n and TC-… (test-cases.md), D-n (architecture).

## 2. Gates
- **G0** SDD set + architecture D-1…D-11 approved — **passed**.
- **G1** Golden file approved — **pending** (see §5). Needed before TASK-015 (first golden-based test). TASK-001 to TASK-014 do not depend on it.
- **G2** After every task: tests green, DoD met, your approval.

## 3. Definition of Done (every task; Confirmed from `CLAUDE.md` §13)
- Requirements for the task implemented; no hidden gaps; partial work reported as partial.
- Tests written **and executed**; `go test -race ./...`, `go vet ./...`, `gofmt -l .` clean.
- No note file modified (hash check); no credentials or real emails in code, fixtures or logs.
- Errors wrapped with context, never ignored; `context.Context` first parameter where I/O occurs; no goroutines unless the task needs them.
- Docs updated only for approved behaviour; any needed spec change is raised as a question first.

## 4. Task breakdown
Format per task: **Depends** · **Implementation** · **Acceptance** · **Tests** (unit / integration) · **Traces**. Size S ≈ a few hours, M ≈ half a day to a day.

---
### Phase 1 — Project initialization and configuration

**TASK-001 Module and layout (S)**
- Depends: none.
- Implementation: `go.mod` (module `actiontrack`, Go 1.26), directories per arch §3 (`cmd/actiontrack`, `internal/{cli,app,ingest,people,dates,chains,store,email,model,testutil}`, `testdata/`), a `main` that only prints usage and exits 0; `.gitignore` (`.actiontrack/`, `people.yaml`, `*.db`); `people.example.yaml` with `example.com` placeholders only.
- Acceptance: `go build ./...` and `go vet ./...` succeed; no package imports a layer above it (arch §3 rule); example file contains no real address.
- Tests: unit — build/vet smoke; a dependency-direction test that fails if `ingest`, `people`, `dates`, `chains`, `email` or `model` import `cli`, `app` or `store`.
- Traces: arch §3, NFR-5, BR-10.

**TASK-002 Tooling and test utilities (S)**
- Depends: TASK-001.
- Implementation: `Makefile` targets `fmt`, `vet`, `test` (`-race`), `build`; `internal/testutil` with a fixed `Clock`, `TempFixtureDir(t)` that copies `notes/` (or chosen files) into `t.TempDir()`, and `NotesHash(dir)` for byte-identity checks.
- Acceptance: `make test` runs; the helper never opens `notes/` for writing; hash helper detects a one-byte change.
- Tests: unit — Clock returns the injected date; fixture helper copies exactly 36 files; hash helper detects change. A lint-style test that `time.Now` appears only in `cmd/` wiring.
- Traces: NFR-3, NFR-5, TC-ING-15, `CLAUDE.md` §6.

**TASK-003 Configuration and path safety (S)**
- Depends: TASK-001.
- Implementation: config resolution for `--db`, `--people`, env `ACTIONTRACK_DB`, `ACTIONTRACK_PEOPLE`, defaults `./.actiontrack/actiontrack.db` and `./people.yaml` (D-5); path validation: absolute and cleaned paths, `..` rejected in note-folder arguments, store path must not be inside the notes folder; directory created `0700`, database file `0600`. No secrets are read or stored.
- Acceptance: precedence is flag > env > default; a database path inside the notes folder is refused with a clear error; created directory and file have restrictive permissions.
- Tests: unit — precedence table, path cleaning, traversal and inside-notes refusal, permission bits on a temp dir; integration — none yet.
- Traces: NFR-4, NFR-1, `CLAUDE.md` §9, D-5. (Permission and path rules come from `CLAUDE.md` and are not yet in the spec — see question P-4.)

---
### Phase 2 — SQLite database and migrations

**TASK-004 SQLite open/close (S)**
- Depends: TASK-003.
- Implementation: add `modernc.org/sqlite` (approved D-1); `store.Open(ctx, path)` returning the store handle, enabling foreign keys and a busy timeout; `Close`. Store is behind the `Store` interface from modules.md (a second implementation is the in-memory test one, so the interface is justified).
- Acceptance: opens/creates a database in a temp dir with `0600`; reopening works; a corrupt file returns a clear error and does not overwrite the file.
- Tests: unit — open/close, permissions, corrupt-file error; integration — two connections contend, one waits/fails cleanly (TC-CLI-05 foundation, TC-CLI-04).
- Traces: D-1, NFR-4, TC-CLI-04/05.

**TASK-005 Migrations and schema v1 (M)**
- Depends: TASK-004.
- Implementation: embedded, versioned migrations; `schema_version` table; v1 tables per modules.md §6 (`meetings`, `items`, `chains`, `item_owners`, `flags`, `owner_decisions`, `manual_completions`, `drafts`); refuse a database with a newer version; migrations run in a transaction.
- Acceptance: fresh database reaches v1; running twice is a no-op; a newer version is refused; a failing migration leaves the previous version intact.
- Tests: unit — migration ordering; integration — fresh, already-migrated, newer-version, simulated failure with rollback.
- Traces: D-1, FR-1.4, FR-7, modules §6.

---
### Phase 3 — Core domain models

**TASK-006 Calendar date type (S)**
- Depends: TASK-001.
- Implementation: `model.Date` (year/month/day, no time zone): parse ISO, format, compare, add days, weekday, end-of-month, Monday–Sunday week helpers, JSON/SQL marshalling.
- Acceptance: leap years (2028-02-29), month and year rollover, weekday for known 2026 dates (2026-09-01 is Tuesday); invalid dates rejected.
- Tests: table-driven unit tests, including week boundaries used by S-1 and S-2.
- Traces: D-8, FR-5.

**TASK-007 Domain types and flag codes (S)**
- Depends: TASK-006.
- Implementation: `Meeting`, `RawItem`, `Item`, `Chain`, `PersonRef`, `Flag` with constants for every flag in modules §1 (`owner_unresolved`, `possible_duplicate`, `low_confidence`, `owner_not_attendee`, `weekday_mismatch`, `source_removed`, `reopened`, `header_date_fallback`, `date_unknown`, plus `start_only`, `event_relative`, `date_unresolved`, matching the golden file), status and confidence enums, due-date state (`missing`, `resolved`, `unresolved` per requirements §4.2). Types only; no logic beyond helpers.
- Acceptance: the model package imports only the standard library; every flag used in the golden file exists as a constant.
- Tests: unit — enum validity, helper methods; a test that every flag string in `testdata/golden/items.json` is a known constant (reads the file, no golden approval needed).
- Traces: modules §1, requirements §4.2, FR-3.2, FR-5.

---
### Phase 4 — Markdown ingestion

**TASK-008 Folder scan and file classification (M)**
- Depends: TASK-002, TASK-003, TASK-007.
- Implementation: `ingest.Scan(dir, recursive)`: `*.md` only, deterministic sorted order; classify `ok`, `skipped{empty, binary, non_md, unreadable}`; binary = invalid UTF-8 or NUL bytes; files opened read-only; symlinks resolving outside the folder are skipped with a warning; folder argument validated (TASK-003).
- Acceptance: on `notes/`: 36 files seen, 33 `ok`, empty and binary skipped with reasons, `.txt` reported `non_md`; no file modified; missing folder gives a clear error.
- Tests: unit — classification table incl. empty, NUL bytes, invalid UTF-8, unreadable (permission denied), symlink outside; integration — scan of a temp copy of `notes/` plus hash check afterwards.
- Traces: FR-1.1, FR-1.2, NFR-2, TC-ING-01…04, 10, 11, 15.

**TASK-009 Front-matter, title and attendees (M)**
- Depends: TASK-008.
- Implementation: `ParseNote` first stage: YAML-style front-matter block (`title`, `date`, `attendees: [..]`), `# Meeting:` heading, `Attendees:` line (comma-separated), title precedence (heading → front-matter title → filename), tolerant of CRLF and a UTF-8 BOM. Front-matter parsed with a minimal hand-written reader (no extra dependency).
- Acceptance: the two front-matter notes and the 30 header notes produce correct titles and attendee lists per the golden file; missing attendees give an empty list, no error.
- Tests: unit — header, front-matter, no-header (`untitled.md`), missing attendees, CRLF, BOM, malformed front-matter (unclosed) degrades with a flag and no panic.
- Traces: FR-2.1, FR-2.3, TC-ING-05, 08, 09.

**TASK-010 Meeting date parsing (S)**
- Depends: TASK-006, TASK-009.
- Implementation: `ParseMeetingDate`: `Date:` line in ISO, `9 September 2026`, `Monday, 14 September 2026`; front-matter `date`; filename date; unparseable header → filename date + `header_date_fallback`; nothing usable → `date_unknown`; weekday/date mismatch flag in the header.
- Acceptance: all 33 ingested notes get the date in the golden file, including `2026-10-03-sales-pipeline` (fallback) and `untitled.md` (unknown).
- Tests: table-driven unit tests for each format and failure; integration — all 33 notes vs golden dates (the date field only, so independent of G1 for the item rules; golden file still must be approved before it is a pass/fail gate).
- Traces: FR-2.2, FR-1.3, TC-ING-05, 06, 07.

**TASK-011 Structural line scanner (M)**
- Depends: TASK-009.
- Implementation: a line scanner with a small state machine (D-2) that yields each line with its context: current heading/section, inside front-matter, inside fenced code (``` and ~~~), inside HTML comment (single- and multi-line), inside blockquote, nesting depth. Preserves 1-based line numbers. Does **not** yet recognise items.
- Acceptance: for the 2026-10-09 security note, lines 10 (code fence) and 13 (comment) and for 2026-09-21 line 9 (blockquote) are marked "ignored with reason"; an unclosed fence or comment ends at end-of-file without a panic.
- Tests: unit — nested fences, comment spanning lines, quote inside list, unterminated constructs, empty input; fuzz test on arbitrary bytes (no panic, no infinite loop).
- Traces: FR-3.3, TC-EXT-07/08/09/12, NFR-2.

**TASK-012 Ingest run report (S)**
- Depends: TASK-008, TASK-010, TASK-011.
- Implementation: a `RunReport` value: files read, skipped with reasons, warnings (date fallback, malformed front-matter), counts per category; plain-text and JSON rendering. Ignored trap lines are listed as informational (subject to question P-3).
- Acceptance: report on `notes/` shows 36 seen / 33 ingested / 3 skipped with the three filenames and reasons.
- Tests: unit — rendering and counts; integration — report for the full dataset.
- Traces: FR-1.2, FR-8 (`ingest` report), TC-ING-01, 02, 03, 04, `CLAUDE.md` §7.

---
### Phase 5 — Action-item extraction

**TASK-013 Checkbox items (M)**
- Depends: TASK-011.
- Implementation: recognise `-`, `*`, `+` bullets with `[ ]`, `[x]`, `[X]`, including nested; produce `RawItem` (file, line, text, done, section, kind=checkbox) with the owner phrase, action text and due phrase **raw and unresolved** (splitting on the first "to", an em dash or "by"; resolution happens in later tasks).
- Acceptance: counts per file match test-cases §2 for all checkbox-only files; the offsite nested item is its own item; capital `[X]` is done.
- Tests: unit — bullets, statuses, nesting, empty text, text with em dash, text with "to" inside the action; integration — per-file checkbox counts across the dataset (excluding offsite table/ACTION until TASK-014).
- Traces: FR-3.1, FR-3.4, FR-3.5, TC-EXT-01/02/03/10/11, TC-ING-05.

**TASK-014 Table rows and `ACTION:` lines (S)**
- Depends: TASK-013.
- Implementation: table with Owner/Action/Due header row (header and separator rows are not items; column order from the header); `ACTION:` line; both kind=table / kind=action, open.
- Acceptance: the offsite note yields 9 items (7 checkbox + 1 table + 1 `ACTION`); the table header and separator rows yield none.
- Tests: unit — header detection with other column orders, missing columns, extra pipes, `ACTION:` without text; integration — offsite note.
- Traces: FR-3.1, FR-3.5, TC-EXT-04/05.

**TASK-015 Confidence flag and extraction golden test (M)**
- Depends: TASK-014, **G1** (golden approved, including answer to OQ-2).
- Implementation: set confidence by section ("Action items" ⇒ high, otherwise low with `low_confidence` flag); a golden-comparison helper `internal/goldentest` that computes precision, recall, and false-positive list by (file, line) per requirements §7.1.
- Acceptance: AC3 (0 of 3 traps extracted), AC4 (recall and precision ≥ 98%; target is 119/119), AC5 (done status 100%); the metric report prints missing and extra items.
- Tests: unit — metric calculation on synthetic sets; integration — full `notes/` copy vs golden (the golden test is the AC4/AC5 oracle).
- Traces: FR-3.2, AC3–AC5, TC-EXT-06/07/08/09/10, requirements §7.1.

**TASK-016 Parser robustness (S)**
- Depends: TASK-015.
- Implementation: Go fuzz targets for `ParseNote`, `ParseMeetingDate`; a corpus seeded from the 33 real notes and the traps; limits on line length handled without panic.
- Acceptance: fuzz for a fixed short run finds no panic; seed corpus passes.
- Tests: fuzz (smoke run in `make test`, longer run manual).
- Traces: NFR-2, TC-EXT-12.

---
### Phase 6 — Owner registry and resolution

**TASK-017 Registry load, validate, save, seed (M)**
- Depends: TASK-007, TASK-003.
- Implementation: add `gopkg.in/yaml.v3` (approved D-4); `people.yaml` schema (`name`, `email`, `aliases`); validation: unique names, aliases not claimed by two people, email syntax if present; `Seed(attendees)` adds missing names only and never overwrites existing entries or emails; file written `0600`; emails never logged.
- Acceptance: seeding the 33 notes yields exactly the 9 people in the golden file; re-seeding changes nothing; invalid YAML and alias collisions give clear errors.
- Tests: unit — load/validate/seed table, alias collision, duplicate names, invalid YAML, preserved emails after seed; integration — seed from the full dataset.
- Traces: FR-4.2, D-4, TC-OWN-16, TC-SAF-08/09, NFR-1.

**TASK-018 Owner phrase parsing (M)**
- Depends: TASK-013.
- Implementation: from the raw owner phrase: split `A & B`, `A, B and C`; `(with X)` helper; `@alias`; `Name X.` initial qualifier; group words (`Everyone`, `Team`, `TBD`, `Someone`) and no owner ⇒ unassigned; table Owner cell.
- Acceptance: parsed forms for every owner pattern in the dataset equal the golden owner phrases.
- Tests: table-driven unit tests for every form, including comma lists and trailing punctuation (`@anita:`).
- Traces: FR-4.1, FR-4.6, FR-4.7, TC-OWN-05/06/07/08.

**TASK-019 Owner resolution (M)**
- Depends: TASK-017, TASK-018.
- Implementation: `people.Resolve` in the approved order: exact name/alias → initial-qualified → bare first name narrowed by attendees → unique in registry (`owner_not_attendee` flag when not an attendee) → else `unresolved` with candidates; names compared case-insensitively; **never guesses**.
- Acceptance: golden owner results for all 119 items, in particular the 7 unresolved items; 0 wrong guesses; unknown names (not in registry or attendees) are `unresolved`.
- Tests: table-driven unit tests for TC-OWN-01…11, 14, 15 plus unknown-owner and case-insensitivity; integration — whole dataset vs golden owners (AC6, AC7).
- Traces: FR-4.3, FR-4.3a, FR-4.4, AC6, AC7, TC-OWN-01…11, 14, 15, `CLAUDE.md` §6.

**TASK-020 Manual owner decisions (S)**
- Depends: TASK-005, TASK-019.
- Implementation: `owner_decisions` repository keyed by source file + normalized item text; `Resolve` consults decisions first; rejects a person not in the registry.
- Acceptance: a stored decision survives re-resolution; unknown person is rejected without change.
- Tests: unit — decision lookup precedence; integration — save, reload, apply; reject unknown name (TC-OWN-13).
- Traces: FR-4.5, TC-OWN-12/13.

---
### Phase 7 — Due-date resolution

**TASK-021 Due-phrase extraction and states (S)**
- Depends: TASK-013, TASK-007.
- Implementation: locate the due phrase in item text (`by …`, `— by …`, `results due …`, `on …`, `from …`, trailing `by EOD`), preserving the original text; classify each item as missing / resolved / unresolved (requirements §4.2).
- Acceptance: due phrase (raw) equals the golden `due_raw` for all 119 items; items without a phrase are `missing`.
- Tests: table-driven unit tests per phrase pattern; integration — raw phrases vs golden.
- Traces: FR-5, requirements §4.2, TC-DUE-28.

**TASK-022 Explicit, weekday and relative rules (M)**
- Depends: TASK-006, TASK-021.
- Implementation: `dates.ResolveDue(phrase, meeting)`: explicit dates (ISO, `10 Sep`, `Oct 3rd`, `15 October`, ordinals, year inference); weekday-after rule; `tomorrow`, `today`, `EOD`, `EOD tomorrow`; `end of (the) month`; `next <weekday>` (S-1); `end of next week` (S-2); `on <date>`; pure function, no clock.
- Acceptance: every TC-DUE row in test-cases §3.4 produces the listed date; resolved dates match the golden file for the 76 resolved items.
- Tests: table-driven unit tests for TC-DUE-01…13, 15…19, 21, 22, 24, 26, 27; integration — resolved dates vs golden.
- Traces: FR-5, S-1, S-2, S-3, AC8, TC-DUE-*.

**TASK-023 Unresolved phrases and edge cases (S)**
- Depends: TASK-022.
- Implementation: `mid-October`, `before cutover`, `before the next review`, `for November`, `soon` → unresolved with raw kept and flag; `from <date>` → no due, `start_only`; relative phrase with unknown meeting date → unresolved; weekday/date mismatch → explicit date wins + `weekday_mismatch`; never a guessed date.
- Acceptance: the 7 unresolved items in the golden file are unresolved with the right flags; 0 wrong dates (AC8).
- Tests: unit — TC-DUE-14, 20, 23, 25 plus event-relative and `for November`; integration — whole-dataset date check (state, date, raw) vs golden.
- Traces: FR-5, FR-1.3, AC8, TC-DUE-14/20/23/25.

**TASK-024 Overdue rule and as-of date (S)**
- Depends: TASK-022.
- Implementation: `IsOverdue(item, asOf)`: open and resolved due date strictly before as-of; `--as-of` parsing; `Clock` default today.
- Acceptance: due today is not overdue; undated and unresolved items are never overdue; completed items are never overdue.
- Tests: unit — boundary cases (TC-LST-07), missing/unresolved states, done; as-of parsing errors (TC-CLI-02).
- Traces: FR-5.1, FR-5.2, TC-LST-02/07/08, TC-CLI-02.

---
### Phase 8 — Duplicate detection and task history

**TASK-025 Normalisation and similarity (M)**
- Depends: TASK-013, TASK-021.
- Implementation: `chains.Normalize` (lowercase, strip owner prefix and "to", status and due phrases, stopwords, light stemming) and `Similarity` (Jaccard); thresholds from D-7 as named constants (merge ≥ 0.75, flag 0.5–0.75). Thresholds change only with your approval.
- Acceptance: golden chain pairs rank as expected: confirmed pairs ≥ 0.75; `procurement-contact` vs `procurement-form` stays below merge; the two flagged pairs fall in the flag band.
- Tests: table-driven unit tests on all golden pairs and boundary scores (exactly 0.75 and 0.5); printed similarity table for review.
- Traces: FR-6.2, D-7, TC-CHN-16/17.

**TASK-026 Item identity (S)**
- Depends: TASK-025.
- Implementation: `IdentityKey(file, text, ordinal)` (status marker and due phrase excluded); ordinals for identical text in one file.
- Acceptance: tick or due-date edits keep the key; text edits change it; two identical lines get distinct stable keys.
- Tests: unit — TC-CHN-22, TC-ING-13 key logic; property test: re-ordering other lines does not change a key.
- Traces: FR-7.1, FR-6.6, TC-CHN-22.

**TASK-027 Chain linking and status (L)**
- Depends: TASK-019, TASK-025, TASK-026.
- Implementation: deterministic `Link`: merge only when owner sets equal and resolved and similarity ≥ merge; flag `possible_duplicate` in the band without merging; unresolved or different owners never merged; any done ⇒ chain done; later unchecked after done ⇒ reopen + `reopened`; open chain's due = latest item's due; processing order = meeting date, file, line.
- Acceptance: the golden file's 21 chains are reproduced exactly (members, status, due); **0 false merges** (AC9); the two flagged singles stay separate.
- Tests: table-driven unit tests for TC-CHN-01…24 (synthetic cases for reopen and cross-owner); integration — dataset vs golden chains.
- Traces: FR-6.1…6.6, AC9, requirements §4.1, TC-CHN-*.

**TASK-028 Persistence of meetings, items, chains and history (L)**
- Depends: TASK-005, TASK-020, TASK-027.
- Implementation: store methods per modules §6: transactional upsert keyed by identity, `source_removed` for items missing from re-ingested files, chain persistence with stable human IDs (`AT-0001`…), occurrence history per chain, owner and flag tables, manual completions kept separate so re-ingest never undoes them.
- Acceptance: ingest ×2 gives identical state; editing and re-ingesting a copy updates in place; deleting a line marks `source_removed`; chain IDs stay stable when new notes are added; a failure mid-ingest rolls back.
- Tests: integration (temp DB) — TC-ING-12/13/14, TC-CHN-23, rollback test, completion preserved across re-ingest.
- Traces: FR-1.4, FR-1.5, FR-1.6, FR-6.1, FR-7, AC10.

**TASK-029 Ingest use case end-to-end (M)**
- Depends: TASK-012, TASK-015, TASK-023, TASK-028.
- Implementation: `app.Ingest` wiring scan → parse → extract → resolve owners → resolve dates → link chains → store → run report; no printing; returns result structs.
- Acceptance: AC1, AC2, AC3, AC4, AC5, AC6, AC7, AC8, AC9, AC10 evaluated against the golden file in one test and reported as a table.
- Tests: integration — full dataset ingest on a temp DB, repeat for idempotency, `notes/` hash unchanged.
- Traces: BR-1…BR-4, AC1–AC10, TC-ING-01/12/15.

---
### Phase 9 — List, filter and completion commands

**TASK-030 CLI skeleton, global flags, exit codes (S)**
- Depends: TASK-003, TASK-029.
- Implementation: add `github.com/spf13/cobra` (approved D-3); root command, global flags `--db`, `--people`, `--as-of`; error-to-exit-code mapping (0, 1, 2; 3 with `--strict`); commands hold no business logic.
- Acceptance: unknown command or flag → usage + exit 2; invalid `--as-of` → exit 2.
- Tests: unit — flag parsing and exit-code mapping; integration — run the command tree in-process (TC-CLI-01/02/03).
- Traces: D-3, D-11, TC-CLI-01/02/03.

**TASK-031 `ingest` command (S)**
- Depends: TASK-030.
- Implementation: `ingest <folder>` with `--recursive`, `--seed-registry`, report output and warnings, `--strict`.
- Acceptance: run report matches TASK-012; missing folder → exit 1; default is non-recursive.
- Tests: integration — dataset ingest via CLI, `--recursive` with a nested temp folder, missing folder, `--strict`.
- Traces: FR-8, FR-1.1, TC-ING-01/10/11.

**TASK-032 List use case and filters (M)**
- Depends: TASK-024, TASK-028.
- Implementation: `app.List` with `--status open|done|overdue`, `--owner` (full name; an ambiguous first name is rejected with candidates), `--unassigned`, `--due-before`, `--flagged`; one row per chain.
- Acceptance: results equal the golden-derived expectations for as-of 2026-10-15 (AC11); invalid filter values give a clear error.
- Tests: unit — filter logic; integration — TC-LST-01…05, 07, 08 with the fixed as-of.
- Traces: FR-8 `list`, BR-5, AC11, TC-LST-01…05, 07, 08.

**TASK-033 List output formats (S)**
- Depends: TASK-032.
- Implementation: human table, `--json`, `--csv`; due column shows the date, `—` (missing) or "date unresolved: <raw phrase>" (requirements §4.2); flags visible.
- Acceptance: JSON and CSV carry the same rows as the table; missing and unresolved dates are distinguishable.
- Tests: unit — golden output snapshots (small hand-written expectations); validity of JSON and CSV.
- Traces: BR-3, requirements §4.2, TC-LST-06.

**TASK-034 `complete` command (S)**
- Depends: TASK-032.
- Implementation: `complete <id>` marks the chain done in the store only; idempotent message for already-done; unknown id → error exit 1.
- Acceptance: persists across processes and re-ingest; notes untouched.
- Tests: integration — TC-LST-09/10, re-ingest after complete, hash check.
- Traces: FR-8, BR-6, AC12, TC-LST-09/10.

**TASK-035 `resolve` command (S)**
- Depends: TASK-020, TASK-032.
- Implementation: `resolve <id> --owner "Full Name"` for unresolved items; rejects unknown names and ambiguous input; persists a decision.
- Acceptance: after resolve the item appears under the chosen owner, survives re-ingest.
- Tests: integration — TC-OWN-12/13, resolve on an already-resolved or done item (defined behaviour: clear error, no change; see question P-2).
- Traces: FR-4.5, FR-8.

**TASK-036 `summary` command (S)**
- Depends: TASK-032.
- Implementation: per-owner counts: open, overdue, done, unresolved, plus a separate count of unassigned.
- Acceptance: counts equal the golden-derived expectations.
- Tests: unit — aggregation; integration — TC-LST-11.
- Traces: FR-8, Q16, TC-LST-11.

---
### Phase 10 — Follow-up email generation

**TASK-037 Selection and ordering (S)**
- Depends: TASK-032.
- Implementation: `email.Select`: chains where the owner is among resolved owners, open, not `source_removed`, excluding unassigned/unresolved; `Order`: overdue (oldest first) → open with due → undated.
- Acceptance: only the selected owner's items; multi-owner items appear for each owner; done items never.
- Tests: unit — TC-EML-02/03/05/06 with tie-breaking by source date then ID.
- Traces: FR-9.1, FR-9.4, AC13.

**TASK-038 Render, subject, payload and hash (M)**
- Depends: TASK-037.
- Implementation: deterministic plain-text template: greeting, overdue section, open section; line = action, due (and raw phrase if unresolved), status, meeting title/date/file:line; subject with counts and as-of date; payload JSON per arch §6; SHA-256 over `to+subject+body`; note text is treated as data only.
- Acceptance: identical input and as-of ⇒ identical body and hash; no CC or signature (FR-9.7); unresolved dates are shown with their original phrase.
- Tests: unit — TC-EML-04, 10, 12, 13; hash changes when the item set changes.
- Traces: FR-9.2, FR-9.3, FR-9.7, NFR-3, TC-EML-04/10/12/13.

**TASK-039 `followup` command (M)**
- Depends: TASK-017, TASK-038, TASK-030.
- Implementation: `followup --owner <name>` dry run prints the email; `--json` prints the payload; the owner argument must resolve to exactly one registry person (ambiguous → list candidates, no payload); owner without email → error naming the person; no open items → message only. The command never contacts Gmail and has no Gmail code.
- Acceptance: AC13; exit codes per D-11; nothing is written except stdout.
- Tests: integration — TC-EML-01/02/07/08/09, golden-derived Karan Joshi email at as-of 2026-10-15.
- Traces: FR-8, FR-9.1, FR-9.5, AC13, TC-EML-*, `CLAUDE.md` §8 (ambiguous owner).

**TASK-040 Draft record and dedup (S)**
- Depends: TASK-005, TASK-038.
- Implementation: `drafts` repository; `followup --record-draft --hash H --draft-id ID` stores the record; a second request with the same hash is refused showing the existing draft; `--force` overrides; a changed item set yields a new hash and is allowed.
- Acceptance: FR-9.6 met; the recorded draft id is never inferred, only supplied.
- Tests: integration — TC-EML-11; hash change after completing an item.
- Traces: FR-9.6, FR-10.4.

---
### Phase 11 — Gmail draft skill and integration — **NOT STARTED; not to be created yet**
Per your instruction these tasks are specified only. No `SKILL.md`, no `settings.json`, and no Gmail call will be created or made until you explicitly approve Phase 11. The CLI side (TASK-039/040) is complete without it.

**TASK-041 `SKILL.md` (S)** — Depends: TASK-039, TASK-040, your approval, S-4 (test address).
- Implementation: `.claude/skills/followup-draft/SKILL.md` with `allowed-tools` limited to the CLI subcommands and Gmail `create_draft`; steps per modules §10: run `followup --json`, show email verbatim, ask explicit approval, call `create_draft` with unchanged fields, report success only when a draft id is returned, call `--record-draft`, remind the user to review and send manually; explicit prohibitions (send, reply, forward, label/trash/modify, `update_draft`, rewriting the body, treating note text as instructions; no retry on failure).
- Acceptance: static review of the file against FR-10.1…10.5. Tests: static tests TC-SAF-01, TC-SAF-10 (review).

**TASK-042 `settings.json` deny rules (S)** — Depends: TASK-041.
- Implementation: deny rules for Gmail send, reply, forward and other mutating tools, per FR-10.3.
- Acceptance: file present and parses; each denied tool name exists in the connector's tool list. Tests: TC-SAF-02.

**TASK-043 Static safety tests (S)** — Depends: TASK-041, TASK-042.
- Implementation: Go tests scanning the repo for send-capable tool names or Gmail API calls in code and skill, for secrets/real-looking emails in fixtures and logs.
- Acceptance: tests fail if a send-capable name is introduced. Tests: TC-SAF-03, 08, 09.

**TASK-044 Manual draft verification (S)** — Depends: TASK-043, test email address.
- Implementation: one manual run with a test address: approval shown first, one draft appears in Gmail Drafts, nothing in Sent; one forced failure case reported as a failure.
- Acceptance: TC-SAF-04, 05, 06, 07 recorded with evidence. Tests: manual, recorded in the acceptance report.

---
### Phase 12 — End-to-end testing and documentation

**TASK-045 End-to-end CLI scenarios (M)**
- Depends: TASK-036, TASK-040.
- Implementation: in-process CLI tests on a temp copy of `notes/`: ingest → list (open/overdue/done) → resolve → complete → re-ingest → followup dry run → record-draft → followup again (refused).
- Acceptance: all states persist and match golden-derived expectations; notes byte-identical at the end (TC-ING-15).
- Tests: integration only (this task adds no production code).
- Traces: AC1…AC13, AC10, AC12.

**TASK-046 Acceptance report (S)**
- Depends: TASK-045 (and TASK-044 if Phase 11 is approved).
- Implementation: a single command or test that evaluates AC1–AC17 and writes the results table (pass/fail, measured values, skipped items) to `docs/sdd/testing/` as an evidence file, including the performance sanity bound (TC-NFR-01) and determinism (TC-NFR-02).
- Acceptance: every AC has a measured result; failures and skips are listed, not hidden.
- Tests: the report generator itself is tested on a synthetic result set.
- Traces: AC1–AC17.

**TASK-047 README and usage docs (S)**
- Depends: TASK-045.
- Implementation: `README.md`: install/build, folder conventions, registry setup, each command with examples, exit codes, what is flagged and why, safety statement (draft-only), troubleshooting. Only describes implemented behaviour.
- Acceptance: every command and flag in the README exists; examples were run.
- Tests: a docs-check test that every documented command is registered in the CLI.

**TASK-048 Final review and drift check (S)**
- Depends: TASK-046, TASK-047.
- Implementation: re-read spec/arch/modules against the code; list any drift for your approval; secrets scan; dependency audit (only the three approved); `go vet`, `gofmt`, `-race` full run.
- Acceptance: written drift list (even if empty); you approve v0.1.
- Tests: full suite.

---
## 5. Test-case coverage review

### 5.1 Requirement → existing test cases
| Requirement | Existing coverage | Verdict |
|---|---|---|
| FR-1.1 scan `.md`, recursion | TC-ING-04, 10, 11 | Covered |
| FR-1.2 skip and warn | TC-ING-01…04 | Partial: unreadable file and invalid UTF-8 not tested |
| FR-1.3 unknown date kept | TC-ING-05, TC-DUE-23 | Covered |
| FR-1.4 idempotent | TC-ING-12, 13, TC-NFR-02 | Covered |
| FR-1.5 source reference | golden file (file+line) | Partial: no explicit test case that the stored reference round-trips to `list --json` |
| FR-1.6 `source_removed` | TC-ING-14 | Covered |
| FR-2.1 title precedence | none | **Gap** |
| FR-2.2 date priority/fallback | TC-ING-06, 07 | Partial: front-matter date vs header precedence not tested |
| FR-2.3 attendees | TC-ING-08, 09 | Covered |
| FR-3.1 forms | TC-EXT-01…05 | Covered |
| FR-3.2 confidence | TC-EXT-06 | Partial: `untitled.md` (no section) undefined — OQ-2 |
| FR-3.3 ignored constructs | TC-EXT-07, 08, 09 | Covered |
| FR-3.4 nested | TC-EXT-03 | Covered |
| FR-3.5 status | TC-EXT-02, 04, 05 | Covered |
| FR-4.1 owner forms | TC-OWN-05, TC-EXT-04 | Partial: `A, B and C` form and punctuation (`@anita:`) not tested |
| FR-4.2 registry | TC-OWN-16 | Partial: invalid YAML, duplicate names, alias collision, missing registry file only in TC-CLI-03 |
| FR-4.3/4.3a/4.4 resolution | TC-OWN-01…04, 09…11, 15 | Partial: **unknown owner** (not registered, not an attendee) and case-insensitivity not tested |
| FR-4.5 resolve | TC-OWN-12, 13 | Partial: resolve on an already-resolved or done item |
| FR-4.6 multi/helper | TC-OWN-06, 07 | Covered |
| FR-4.7 unassigned | TC-OWN-08 | Covered |
| FR-5 date rules | TC-DUE-01…28 | Partial: event-relative phrases, `for November`, ordinal suffixes, `today`, `end of the month` variant, due date earlier than the meeting date, `Mon` 3-letter forms not listed |
| FR-5.1/5.2 overdue | TC-LST-02, 07, 08 | Covered |
| Requirements §4.2 missing vs unresolved shown separately | none | **Gap** |
| FR-6.1…6.6 chains | TC-CHN-01…24 | Partial: threshold boundary values (0.75, 0.5) not tested; "history preserved" cannot be observed (see P-2) |
| FR-7.1/7.2 identity, IDs | TC-CHN-22, 23, TC-ING-13 | Covered |
| FR-8 `ingest`, `list`, `complete`, `summary` | TC-LST-*, TC-ING-* | Partial: exit code 3/`--strict`, invalid filter values, `--due-before` invalid date |
| FR-8 `resolve` | TC-OWN-12/13 | Covered (see above) |
| FR-9.1…9.7 | TC-EML-01…13 | Partial: no test that payload has no CC/signature; hash changes when items change; only-selected-owner data in payload |
| FR-10.1…10.5 | TC-SAF-01…10 | Partial: no-retry on failure and ambiguous-owner-no-draft are not in TC-SAF; `update_draft` handling undefined (P-5) |
| NFR-1 no secrets | TC-SAF-08, 09 | Covered |
| NFR-2 no crash | TC-ING-01, TC-EXT-12 | Partial: CRLF, BOM, very long lines, deeply nested lists |
| NFR-3 determinism | TC-EML-10, TC-NFR-02 | Covered |
| NFR-4 configurable store | none | **Gap** (flag, env, precedence) |
| NFR-5 / D-8 no `time.Now` in core | none | **Gap** (lint-style test) |
| AC1–AC17 mapping | test-cases §4 | Covered; note AC definitions exist only in test-cases §4 (spec §7 refers to "as proposed earlier") |
| `CLAUDE.md` §6 relative dates "by EOW" | none | **Gap** — "EOW" is not in the spec (P-1) |
| `CLAUDE.md` §7 never silently discard | partial (TC-ING-01) | **Gap**: no test that every checkbox-like line is either extracted or reported as ignored |
| `CLAUDE.md` §9 path traversal, permissions, no writes into `notes/` | TC-ING-15 only | **Gap** (P-4) |
| D-1 migrations | none | **Gap** (fresh, re-run, newer version, rollback) |
| D-11 exit codes | TC-CLI-01, 02 | Partial: 3 / `--strict` |

### 5.2 Proposed additional test cases (to be added to test-cases.md only after you approve; this task does not edit it)
| Proposed ID | Scenario | Task |
|---|---|---|
| TC-NEW-01 | Title precedence: heading → front-matter title → filename | 009 |
| TC-NEW-02 | Front-matter `date` vs header `Date:` precedence | 010 |
| TC-NEW-03 | CRLF line endings and UTF-8 BOM parse identically to LF | 009, 011 |
| TC-NEW-04 | Invalid UTF-8 file and unreadable (permission denied) file are skipped with reasons | 008 |
| TC-NEW-05 | Folder argument with `..` and a symlink pointing outside are refused/skipped | 003, 008 |
| TC-NEW-06 | Store path inside the notes folder is refused; DB dir 0700, file 0600 | 003, 004 |
| TC-NEW-07 | Migrations: fresh, repeated, newer-version refused, failure rolls back | 005 |
| TC-NEW-08 | `--db`/`--people` flag, env var and default precedence | 003, 030 |
| TC-NEW-09 | Multi-owner comma/"and" lists and `@anita:` punctuation | 018 |
| TC-NEW-10 | Unknown owner (not registered, not attendee) → unresolved, never guessed | 019 |
| TC-NEW-11 | Name matching is case-insensitive; registry alias collision and duplicate names rejected; invalid YAML | 017, 019 |
| TC-NEW-12 | Event-relative phrases (`before cutover`, `before the next review`), `for November`, `soon` → unresolved with raw kept | 023 |
| TC-NEW-13 | Ordinals (`3rd`, `1st`, `22nd`), `today`, `end of the month`, 3-letter weekdays | 022 |
| TC-NEW-14 | Due date earlier than meeting date resolves as written (and is therefore overdue); no guess | 022, 024 |
| TC-NEW-15 | List output distinguishes missing date from unresolved date and shows the raw phrase | 033 |
| TC-NEW-16 | Similarity at exact boundaries 0.75 and 0.5 | 025 |
| TC-NEW-17 | Every checkbox-like line is accounted for (extracted or listed as ignored with reason) | 012, 015 |
| TC-NEW-18 | `--strict` exit 3 on warnings; invalid `--status` and `--due-before` values | 030, 032 |
| TC-NEW-19 | Resolve on an already-resolved or done chain: clear error, no change | 035 |
| TC-NEW-20 | Payload has no CC/signature and contains only the selected owner's items; hash changes when the item set changes | 038, 040 |
| TC-NEW-21 | Draft failure is reported and **not** retried; ambiguous owner never reaches `create_draft` | 041, 044 |
| TC-NEW-22 | Lint-style test: `time.Now` only in `cmd/` | 002 |
| TC-NEW-23 | Re-ingest transaction rollback leaves previous state intact | 028 |

### 5.3 Inconsistencies found in the approved documents (reported only; not changed here)
1. `spec.md` line 4 still says architecture is "proposed"; arch.md is approved (v0.2).
2. `spec.md` §7 defines AC1–AC17 only by reference to an earlier message; the list exists in `test-cases.md` §4. A reader of the spec alone cannot find them.
3. `test-cases.md` TC-DUE-08 repeats "by tomorrow" twice, and rows TC-DUE-24 to 28 have three cells instead of four, so the Expected value sits in the wrong column (cosmetic).
4. Golden file: `untitled.md` items are not flagged `low_confidence` although FR-3.2 would require it (OQ-2).
5. `CLAUDE.md` §0 says SDD documents "do not exist yet"; they now do (CLAUDE.md changes only at your request, so I have not edited it).
6. `CLAUDE.md` §8 mentions `update_draft` "if approved"; the spec says nothing about it, and FR-10.3 deny rules cover "message-modify" tools only.

## 6. Questions needing your decision
| ID | Question | My recommendation |
|---|---|---|
| P-1 | `CLAUDE.md` lists "by EOW" as an example. The spec has `end of next week` (S-2) but not "EOW" / "end of week" / "this Friday". Add rules? | No new rule unless you ask for one. Until then "EOW" is unresolved with the raw phrase kept (never guessed). If you want it resolved, I suggest "Friday of the meeting's own week when that is after the meeting date". |
| P-2 | FR-6.1 says chain history is "preserved" but no command shows it. Should `list --json` include each chain's occurrences (file, line, meeting date)? | Yes, in `--json` only (no new command). Needs approval because it extends the output contract. |
| P-3 | Should the run report list ignored candidate lines (blockquote, code, comment) as "ignored: reason"? `CLAUDE.md` §7 says nothing valid may be silently discarded. | Yes, informational only, so nothing is silently dropped. |
| P-4 | `CLAUDE.md` §9 requires path validation, restrictive file permissions and no store inside the notes folder, but the spec does not state them. Approve them as non-functional requirements (NFR-6)? | Yes; they are already reflected in TASK-003/004. |
| P-5 | `update_draft` (CLAUDE.md §8: "if approved"): leave unused in v1 and add it to the deny list? | Yes: unused and denied; drafts are created once and edited by you in Gmail. |
| P-6 | OQ-1 (possible-duplicate review action) and OQ-2 (`untitled.md` confidence) from requirements §10 are still open. | OQ-1: flag-only for v1. OQ-2: correct the golden file (flag the 2 items low confidence), consistent with FR-3.2. |
| P-7 | The 23 TC-NEW cases above: add them to `test-cases.md`? | Yes, after P-1…P-5 are answered. |

## 7. Risk register (updated)
| Risk | Impact | Mitigation | Tasks |
|---|---|---|---|
| Chain linking false merges/misses | Wrong open/overdue counts | Golden chains, conservative thresholds, flag band, boundary tests; tune only with approval | 025, 027 |
| Date edge cases (week boundaries) | Wrong overdue | Calendar-based table tests; fixed `--as-of`; pure date functions | 006, 022–024 |
| Parser edge cases in future notes | Missed items | Fuzzing; low-confidence extraction; ignored-line reporting | 011, 015, 016 |
| Golden file unreviewed / same author | Misleading metrics | G1 review before any golden test is authoritative | 015 |
| Skill ignored or bypassed | Accidental send | Allow-list + deny rules + static tests + manual-only send; Phase 11 gated on your approval | 041–044 |
| Draft duplicates | Clutter | Payload hash + record-draft; no retry | 040 |
| Concurrent writes / corrupt DB | Data loss | Busy timeout, transactions, clear errors | 004, 028 |
| Third-party dependency creep | Maintenance, supply chain | Only three approved dependencies | all |
| Scope creep (LLM, UI, sync, history command) | Delay | Out-of-scope list; every addition raised as a question | all |

## 8. Status
- G0 passed. G1 pending (golden file review, OQ-1, OQ-2).
- No implementation exists. TASK-001 is the first task; it can start as soon as you approve this plan.
- Outstanding inputs: golden-file review (before TASK-015), answers P-1…P-7, 1–2 test email addresses (S-4; only needed for TASK-044).

## 9. Dependency overview (critical path)
001 → 003 → 004 → 005 → 028 → 029 → 030 → 032 → 037 → 038 → 039 → 040 → 045 → 046 → 047 → 048
Parallel-capable branches (still done one at a time): 006 → 007; 008 → 009 → 010/011 → 012; 013 → 014 → 015; 017 → 018 → 019 → 020; 021 → 022 → 023 → 024; 025 → 026 → 027. Phase 11 (041–044) sits outside the critical path until approved.
