# actiontrack — Architecture (v0.2 — APPROVED by you: D-1 to D-11)

All decisions below were approved as written ("approve"); wherever the text says "Proposed" read "Approved". Changes need your approval and a version bump. Go toolchain available locally: go1.26.0.

## 1. Architectural principles
1. One Go module, one binary, no services. Problem size: ~36 files, ~120 items.
2. Pure functions at the core (parse, resolve dates/owners, link chains, render email). I/O only at the edges (filesystem, store, CLI).
3. Time is injected (`--as-of`), never read inside core logic.
4. The core has no network access. Only the Claude Code skill talks to Gmail.
5. Never guess: every resolver returns a value **or** an explicit "unresolved" with reasons.

## 2. System context

```
 notes/*.md ──► [ actiontrack CLI ] ──► local store (items, chains, decisions, drafts)
                    │  ▲                       ▲
   people.yaml ─────┘  │                       │ complete / resolve / record-draft
   (registry, gitignored emails)               │
                       │ followup --json       │
                       ▼                       │
              Claude Code skill (followup-draft) ──► Gmail MCP: create_draft ONLY ──► Gmail Drafts ──► human sends
```

## 3. Layered view

```
cmd/actiontrack          main(): wiring only
internal/cli             commands, flags, output formatting (table/json/csv)
internal/app             use cases: Ingest, List, Complete, Resolve, Followup, Summary, RecordDraft
internal/ingest          folder scan, file classification, note parsing → RawItem
internal/people          registry load, alias + attendee-based owner resolution
internal/dates           meeting-date + due-phrase resolution
internal/chains          normalization, similarity, chain linking, status derivation
internal/store           persistence interface + implementation
internal/email           follow-up selection, ordering, rendering, payload + hash
internal/model           shared types (Meeting, Item, Chain, Person, Flag…)
.claude/skills/followup-draft/SKILL.md   draft-creation skill
.claude/settings.json                    deny rules for send-capable Gmail tools
```
Dependency rule: `cli → app → {ingest, people, dates, chains, email, store} → model`. Domain packages never import `cli`, `app` or `store` implementations.

## 4. Key flows

**Ingest:** scan → classify file (ok / empty / binary / non-md) → parse metadata → scan lines with state machine (skip fences, comments, blockquotes) → build RawItems → resolve owners (people) → resolve dates (dates) → compute identity key → upsert items in one transaction → relink chains → emit run report.

**Follow-up:** select chains for owner (open/overdue, resolved owner, not source_removed) → order → render deterministic body → compute payload hash → print (dry run) or emit JSON payload. Skill shows it, waits for approval, calls `create_draft`, then calls `followup --record-draft`.

## 5. Decisions

### D-1 Storage engine — Proposed: **SQLite via `modernc.org/sqlite` (pure Go, no CGO)**
| Option | Pros | Cons |
|---|---|---|
| **SQLite (recommended)** | Transactions → safe idempotent upserts; filtering/joins natural; single file; easy to inspect; scales if the team grows | One dependency; SQL layer to write |
| JSON file | Zero deps; trivially inspectable; enough for ~120 items | Hand-rolled atomic writes, locking, and filtering; harder with chains/history; two-process writes risk corruption |
| BoltDB/bbolt | Embedded KV, transactional | Awkward queries; little gain over SQLite |
Store sits behind an interface, so changing the engine later is local.

### D-2 Note parsing — Proposed: **hand-written line scanner with a small state machine**
Tracks fenced code, HTML comments, blockquotes, current heading/section, front-matter. Pipe-split for tables. Gives exact line numbers. Alternative: `goldmark` AST (robust Markdown, but needs extensions for tables, loses raw line detail, and `ACTION:` lines are not Markdown anyway). Trade-off accepted: we own the edge cases, covered by tests.

### D-3 CLI framework — Proposed: **`spf13/cobra`**
Six commands with flags, help, completion. Alternative: stdlib `flag` + manual subcommands (no dependency, a bit more boilerplate).

### D-4 People registry format — Proposed: **YAML (`gopkg.in/yaml.v3`)**
```yaml
people:
  - name: Priya Nair
    email: ""          # filled locally; real addresses never committed
    aliases: ["Priya N.", "@priya.n"]
```
Location: configurable, default `./people.yaml`; `people.yaml` is gitignored, `people.example.yaml` is committed (placeholders only). Seeded by `ingest --seed-registry` from attendee names (does not overwrite existing entries). Alternative: JSON (no dependency, less hand-friendly).

### D-5 Store / registry / config location — Proposed
Default `./.actiontrack/actiontrack.db` and `./people.yaml`; override with `--db`, `--people` or env `ACTIONTRACK_DB`, `ACTIONTRACK_PEOPLE`. Gitignored. No secrets stored by the CLI at all.

### D-6 Gmail path — Decided by you (S-7): **Claude Code skill; CLI never talks to Gmail**
CLI ↔ skill contract is the JSON payload (§6). Safety layers: (1) skill `allowed-tools` limited to the CLI and Gmail `create_draft`; (2) `settings.json` deny rules for Gmail send / reply / forward and other mutating Gmail tools; (3) static test that fails if a send-capable tool name appears in the skill or Go code; (4) mandatory human approval step in the skill; (5) human sends manually from Gmail.

### D-7 Chain linking algorithm — Proposed: deterministic token similarity
Normalize (lowercase, strip status/date phrases, stopwords, simple stemming). Link only when owner sets are equal and resolved. Jaccard ≥ 0.75 → merge; 0.5–0.75 → "possible duplicate" flag (no merge). Thresholds are config constants, tuned against the golden file, and changed only with your approval.

### D-8 Time handling — Proposed
`Clock` interface; `--as-of` overrides; all date math in a fixed timezone-free calendar-date type (no time-of-day).

### D-9 Errors and logging — Proposed
Domain functions return `(value, []Flag)` rather than failing on bad data; only I/O and programmer errors return `error`. Standard library `log/slog`, human-readable by default; no PII beyond names; emails are never logged.

### D-10 Testing — Proposed
Table-driven unit tests per package, golden-file test for the full `notes/` dataset, CLI integration tests with temp store, fuzz test for the parser/dates (must not panic). Standard `testing` package; `go-cmp` optional.

### D-11 Output contract — Proposed
Human table by default; `--json` / `--csv` for list. Exit codes: 0 ok; 1 runtime failure; 2 usage error; 3 completed with warnings only when `--strict` is passed.

## 6. CLI ↔ skill contract (draft payload)
```json
{
  "owner": "Karan Joshi",
  "to": "karan@example.com",
  "subject": "Follow-up: 5 open action items (2 overdue) — as of 2026-10-15",
  "body": "…plain text…",
  "item_ids": ["AT-0007", "AT-0012"],
  "hash": "sha256:…",
  "as_of": "2026-10-15"
}
```
`followup --owner X` prints the body for review (dry run) and `--json` the payload. `followup --record-draft --hash H --draft-id ID` stores the draft; a second request with the same hash is refused with a message pointing at the existing draft (override with `--force`).

## 7. Data model (logical; physical schema in modules.md)
`Meeting` 1—n `Item`; `Chain` 1—n `Item`; `Item` n—n `Person` (owners); `OwnerDecision` (manual resolutions); `Draft` (owner, hash, draft id, created at); `Flag` attached to items/meetings.

## 8. Security
- No credentials in code, config, logs, skill, or output. Gmail auth is owned by the Claude Code connector.
- `people.yaml` and the database can contain real names/emails: gitignored; example file uses `example.com`.
- Notes are read-only (opened read-only; a test asserts byte-identical files after every command).
- Email body is generated from stored data only, so note content is never executed or interpolated into commands. The skill passes the payload verbatim and must treat note text as data.

## 9. Non-goals / things deliberately not built
Daemon, scheduler, web UI, plugin system, LLM calls, write-back to notes, network I/O in the CLI, multi-user permissions.

## 10. Approval status
D-1 to D-11 approved. D-7 thresholds (0.75 / 0.5) may be tuned against the golden file only with your approval.
