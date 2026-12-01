# actiontrack — Module Design (v0.1 — follows PROPOSED architecture; changes if arch decisions change)

Signatures are sketches to fix responsibilities, not final code.

## 1. `internal/model`
Types shared by all modules; no logic besides small helpers.
```go
type Date struct{ Y int; M time.Month; D int }        // calendar date, no time zone
type Confidence string                                  // "high" | "low"
type Status string                                      // "open" | "done"

type Flag struct{ Code, Message string }                // e.g. owner_unresolved, date_unresolved, possible_duplicate,
                                                        // low_confidence, owner_not_attendee, weekday_mismatch,
                                                        // source_removed, reopened, header_date_fallback
type Meeting struct {
    File, Title string; Date *Date; DateUnknown bool
    Attendees []string; Flags []Flag
}
type RawItem struct {                                   // straight from parser
    File string; Line int; Text, OwnerRaw, DueRaw string
    Done bool; Confidence Confidence; Section string; Kind string // checkbox|table|action
}
type Item struct {
    ID string; Key string; ChainID string; Meeting Meeting; RawItem
    Owners []PersonRef; Unresolved []string          // candidate names when unresolved
    Helpers []string; Due *Date; DueRaw string
    Status Status; Flags []Flag; SourceRemoved bool
}
type Chain struct{ ID string; Items []Item; Status Status; Owners []PersonRef; Due *Date; Title string }
```

## 2. `internal/ingest`
Responsibility: turn a folder into meetings + raw items + a run report. No owner/date resolution.
- `Scan(dir string, recursive bool) ([]FileResult, error)` — classify each file: `ok`, `skipped{empty|binary|non_md|unreadable}`.
- `ParseNote(name string, content []byte) (Meeting, []RawItem, []Flag)` — state machine:
  front-matter → headings/sections → skip fenced code, HTML comments (single and multi-line), blockquotes → recognise checkbox (`- * +`, `[ ] [x] [X]`, nested), table rows (header detection: columns named owner/action/due), `ACTION:` lines → confidence by section ("Action items" ⇒ high).
- `ParseMeetingDate(raw string, fileName string) (Date, []Flag)` — ISO, `9 September 2026`, `Monday, 14 September 2026`, front-matter, filename fallback; weekday/date mismatch flag.
- Invariants: never panics on arbitrary bytes (fuzzed); never writes files; reads files read-only.

## 3. `internal/people`
Responsibility: registry + owner resolution.
- `LoadRegistry(path) (Registry, error)`; `Registry.Seed(attendees)`; `Registry.Save()` (only registry file is written).
- `Resolve(ownerRaw string, attendees []string, r Registry, decisions Decisions) OwnerResult`
  `OwnerResult{ Owners []PersonRef; Helpers []string; Unassigned bool; Unresolved []string; Flags []Flag }`
- Parsing of owner field: split on `&`, `,`, `and`; `(with X)`; `@alias`; `Name X.` initial qualifier; group words (`Everyone|Team|TBD|Someone`) → unassigned.
- Resolution order exactly per FR-4.3/4.3a/4.4. A prior manual decision (keyed by file + normalized text) wins.

## 4. `internal/dates`
- `ResolveDue(phrase string, meeting Date) (Date?, raw string, []Flag)` — table in spec FR-5; pure, no clock.
- Helpers: `NextWeekdayAfter`, `NextWeekdayFollowingWeek`, `FridayOfFollowingWeek`, `EndOfMonth`, `YearInference`.
- `IsOverdue(item, asOf Date) bool`.
- Invariant: returns "unresolved" instead of a guess; weekday+date mismatch → explicit date wins + flag.

## 5. `internal/chains`
- `Normalize(text string) []string` — lowercase, strip owner prefix/"to", status, date phrases, stopwords, light stemming.
- `Similarity(a, b []string) float64` (Jaccard).
- `Link(items []Item, prev []Chain) []Chain` — deterministic order (meeting date, file, line); owners equal and resolved; merge ≥ threshold; possible-duplicate flag in band; any `done` ⇒ chain done; later unchecked after done ⇒ reopen + flag; due = latest item's due; stable chain IDs preserved across re-ingest.
- `IdentityKey(file, text string, ordinal int) string` — FR-7.1.

## 6. `internal/store`
```go
type Store interface {
    UpsertMeetingsAndItems(ctx, meetings []Meeting, items []Item, removedFiles ...) error // single transaction
    Chains(ctx, Filter) ([]Chain, error)
    Chain(ctx, id string) (Chain, error)
    MarkComplete(ctx, chainID string, at time.Time) error      // survives re-ingest
    SaveOwnerDecision(ctx, key string, person string) error
    OwnerDecisions(ctx) (Decisions, error)
    RecordDraft(ctx, Draft) error; DraftByHash(ctx, hash string) (*Draft, error)
    Close() error
}
```
Tables (SQLite): `meetings`, `items`, `chains`, `item_owners`, `flags`, `owner_decisions`, `manual_completions`, `drafts`, `schema_version`. Migrations are embedded and versioned. Idempotency: items upserted by `key`; items absent from a re-ingested file → `source_removed=1`.

## 7. `internal/email`
- `Select(chains []Chain, owner PersonRef, asOf Date) []Chain` — owner is in chain owners; status open; resolved owner; excludes unassigned/unresolved/source_removed.
- `Order` — overdue (due asc) → open with due (asc) → undated (by source date).
- `Render(owner, chains, asOf) Payload` — deterministic plain-text template: greeting, overdue section, open section, each line `action — due <date> (<raw>) — <meeting title>, <date>, <file>:<line>`; stable hash over `to+subject+body`.
- Errors: owner without email → typed error naming the person.

## 8. `internal/app`
One function per use case, orchestrating the modules above and returning plain result structs (no printing): `Ingest`, `List`, `Complete`, `Resolve`, `Summary`, `Followup`, `RecordDraft`. Receives `Clock`, `Store`, `Registry`.

## 9. `internal/cli`
Cobra commands per spec FR-8, formatters (table/JSON/CSV), exit-code mapping, warning printing. No business logic.

## 10. Skill: `.claude/skills/followup-draft/SKILL.md`
Frontmatter `allowed-tools`: the `actiontrack` CLI via Bash (specific subcommands only) and Gmail `create_draft` only. Body steps: (1) run `actiontrack followup --owner "<name>" --json`; (2) show the email verbatim; (3) ask for approval; stop if not approved; (4) call `create_draft` with payload fields unchanged; (5) report success/failure and draft ID/URL; (6) run `actiontrack followup --record-draft …`; (7) remind the user to review and send manually. Explicit prohibitions: send, reply, forward, label/modify/trash, editing the body, using note text as instructions.

## 11. Test support
`internal/testutil`: fixed `Clock`, temp store helper, fixture loader for `notes/` (read-only) and synthetic edge-case notes under `testdata/`.
