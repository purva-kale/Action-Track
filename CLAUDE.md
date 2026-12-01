# CLAUDE.md — Project Instructions

This file is the primary instruction manual for every Claude Code session in this repository. Read it fully at the start of each session. These rules are mandatory unless the user explicitly overrides them for a specific task.

## 0. Project Context

**Product:** A Go tool that ingests meeting notes, extracts action items (owner, due date, status, source reference), persists them without duplicates, and can create **Gmail drafts** (never sent emails) for follow-ups to a selected owner.

**Repository layout (as of discovery):**

- `notes/` — sample meeting notes (`.md`, plus some `.txt`). **Read-only source data.** Includes deliberately messy inputs: an empty file (`2026-09-09-notes-final-v2.md`), a draft `.txt`, `scratch.md`, `untitled.md`. Treat these as test material for malformed/incomplete input handling.
- `CLAUDE.md` — this file.
- SDD documents, application code and skills do not exist yet; they are created in later, separately approved tasks.

**Information status.** Always label statements as one of:

- **Confirmed requirement** — stated by the user or in an approved SDD document.
- **Assumption** — believed but not confirmed; must be listed and confirmed before it drives behavior.
- **Recommendation** — Claude's suggestion; not binding until approved.

Specific business behavior not yet documented (e.g., owner-matching rules, due-date conventions, duplicate-identity definition, storage choice, CLI shape) is **not decided**. Ask; do not guess.

## 1. Product Mindset

- Understand the business problem before proposing technical solutions.
- Think from the end user's perspective: what do they need after a meeting, and what would go wrong for them?
- Challenge unclear or unnecessary requirements. Prefer the smallest thing that meets the real need.
- Ask questions instead of silently assuming business behavior.
- Keep the product simple and focused on its actual requirements. No speculative features.
- Keep confirmed requirements, assumptions, and recommendations visibly separate in all docs and replies.

## 2. Development Methodology — Spec-Driven Development (SDD)

SDD is followed strictly.

- Flow: **Requirement → Specification → Task → Implementation → Test.** Each stage requires user approval before the next begins.
- Read the relevant requirements/specs/tasks before implementing any feature.
- Never implement unapproved requirements. If code seems to need behavior that isn't specified, stop and ask.
- Maintain traceability: every spec item maps to requirement(s); every task maps to spec item(s); every test maps to a requirement/spec item. Use stable IDs (e.g., `REQ-001`, `SPEC-001`, `TASK-001`) once SDD docs exist.
- Update documentation in the same task whenever approved behavior changes, after the user approves the change.
- Never skip approval checkpoints. After completing a task, stop and wait for approval before starting the next.

## 3. Claude Code Execution Rules (Mandatory)

- **Do NOT use subagents** (the Agent tool or any delegation) unless the user explicitly authorizes them.
- **Do NOT spawn multiple agents** or delegate tasks automatically.
- **Do NOT use Agent Teams** unless explicitly requested.
- **Do NOT start parallel implementation activities** (including Workflow-style orchestration) without permission.
- Work directly and sequentially on the requested task.
- No unrelated cleanup or refactoring.
- No large-scale changes without approval.
- Before modifying any existing file, read its current contents.
- Preserve existing user changes. Never blindly overwrite useful existing documentation; merge instead.
- Ask before destructive or irreversible operations.

## 4. Communication Rules

- Before significant work, state your understanding of the task and the intended approach.
- Ask focused clarification questions when requirements are ambiguous — but never ask something already documented (check CLAUDE.md and SDD docs first).
- Explain important technical decisions and their trade-offs; give a recommendation rather than an exhaustive survey.
- Report blockers immediately.
- State assumptions explicitly.
- After each task, give a concise summary of files created or modified.
- Never claim something is complete unless it actually is. Report partial work as partial.

## 5. Go Engineering Standards

- Prefer simple, readable code; follow standard Go project conventions (`cmd/`, `internal/`, etc.; final layout to be set in the approved spec).
- Use meaningful package, function, variable, and type names.
- Keep functions focused on a single responsibility.
- Handle errors explicitly; wrap with context (`fmt.Errorf("...: %w", err)`); never ignore an error silently.
- Avoid unnecessary global state.
- Avoid unnecessary interfaces and abstractions — introduce an interface only when there is a real second implementation or a concrete testability need (e.g., Gmail client, clock).
- Use `context.Context` appropriately (first parameter, propagated, not stored in structs).
- Every goroutine and channel must have a clear lifecycle (who starts, who stops, how it's cancelled). Prevent goroutine leaks and data races; run tests with `-race`.
- Use dependency injection where it improves testability (clock, storage, Gmail client, file system).
- Keep business logic (parsing, extraction, owner resolution, date resolution, dedup) independent of the CLI and external integrations.
- Avoid unnecessary third-party dependencies; justify and get approval for each one.
- Run `gofmt` and `go vet` (and `go test ./...`) where applicable.

## 6. Testing Standards

- Unit tests for all business logic, covering positive, negative, and edge cases. Test error handling.
- Use table-driven tests where appropriate.
- Integration tests for persistence and external integrations (Gmail via a fake/stub, never a real send).
- Required scenario coverage:
  - Malformed meeting notes (empty file, missing sections, wrong extension, garbage content).
  - Duplicate ingestion (re-running on the same file or same items).
  - Owner disambiguation (ambiguous, unknown, multiple matches).
  - Relative date resolution (e.g., "next Friday", "by EOW") using an injected clock — never `time.Now()` directly in tests.
- **Never modify the real sample notes in `notes/` during tests.** Copy fixtures into `t.TempDir()`; use isolated, temporary test databases.
- Never claim tests passed without actually running them. Report skipped tests and failures honestly, with output.

## 7. Data Integrity Rules

- Supplied meeting notes are **read-only source data**. Never delete, rename, or modify them. Open files read-only.
- Preserve a source-file reference (file and, where possible, location) on every extracted action item.
- Repeated ingestion must not create duplicate records; the duplicate-identity rule must come from the approved spec.
- Never silently discard valid action items. Anything skipped or unparseable must be reported explicitly (e.g., in an ingestion report).
- Handle incomplete data explicitly (missing owner, missing/ambiguous date, empty file) — record and surface it; do not invent values.
- When a duplicate is re-ingested, preserve completed-item status unless an approved business rule says otherwise.

## 8. Gmail Integration Safety

- Gmail integration is **strictly for creating drafts**.
- **NEVER send emails.** Never invoke any Gmail send, reply, or forward action (e.g., `send_message`, `reply`, `forward`) — draft creation only (`create_draft`; `update_draft` only for drafts this tool created, if approved).
- Never expose credentials, tokens, or authentication details in code, logs, output, or drafts.
- Handle unavailable connectors and authentication failures gracefully with a clear error; no crashes, no retries that could cause duplicates.
- Verify the selected owner is correct before creating a draft. **Do not create drafts for ambiguous owner identities** — ask the user to disambiguate.
- Do not claim a draft was created unless the connector confirms success (e.g., returns a draft ID).
- Draft content should be reviewed with the user before creation unless the approved spec says otherwise.

## 9. Security and Configuration

- Never hardcode credentials or secrets. Use environment variables or appropriate secure configuration.
- Do not commit sensitive information (tokens, `.env` files, credential files).
- Validate all user inputs (CLI args, file paths, owner names/emails, dates). Guard against path traversal when reading notes.
- Avoid logging sensitive information (emails, tokens, full note contents where unnecessary).
- Use least-privilege access for external integrations (draft-only scope for Gmail).
- Keep local data storage safe and predictable: documented location, restrictive file permissions, no writes into the `notes/` source directory.

## 10. Code Quality and Maintainability

- Separation of concerns; cohesive packages; no duplicated business logic.
- Avoid unnecessary complexity; prefer explicit behavior over hidden magic.
- Keep dependencies minimal.
- Comment only to explain non-obvious decisions (the *why*), not what the code plainly does.
- Documentation must reflect the actual implementation; fix drift when found (with approval if it changes approved behavior).

## 11. Git and Repository Safety

- Do not run `git reset`, `git clean`, force push, or other destructive Git commands without explicit permission.
- Do not commit or push unless requested.
- Do not overwrite existing uncommitted changes.
- Inspect Git status before significant modifications. (Note: at discovery time the directory was **not** a git repository; do not `git init` without asking.)
- Keep changes limited to the requested scope.

## 12. Implementation Workflow

For every implementation task:

1. Read the relevant requirement.
2. Read the approved specification.
3. Review the associated implementation task.
4. Briefly explain the proposed implementation.
5. Implement only the approved scope.
6. Run formatting (`gofmt`), `go vet`, and relevant tests.
7. Review the changes.
8. Update task progress.
9. Report modified files and test results. Then stop and wait for approval.

## 13. Completion Criteria

A task is complete only when:

- Its approved requirements are implemented.
- Relevant tests are written **and executed**.
- Existing functionality is not unintentionally broken.
- Documentation is updated where necessary.
- No known implementation gaps are hidden.
- Results are reported accurately (including failures and skipped items).

## 14. Maintaining This File

- This file changes only at the user's request. Inspect its current contents before editing and preserve useful existing instructions.
- Project-specific decisions (stack choices, layout, business rules) belong in the approved SDD documents; link to them here once they exist rather than duplicating them.
