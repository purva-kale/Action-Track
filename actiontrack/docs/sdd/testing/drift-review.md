# Drift review and final checks (TASK-048)

**Status: for your approval.** No approved document was edited. Every item below is a proposal; each needs your decision (Accept = change the document / Reject = change the code / Defer).

## 1. What was checked, and how

| Source | Depth |
|---|---|
| `spec.md` v0.2 | read in full, compared with the code and the acceptance run |
| `modules.md` v0.1 | read in full, compared with the actual package APIs |
| `arch.md` §3, §5–§10 | read; §1–§2 and §4 only skimmed |
| `requirements.md` | searched (goals, counts, chains, NFRs); **not** re-read line by line |
| `test-cases.md` | §3.4 and §4 checked; the rest not re-read |
| Code | package APIs and flags read or searched; not every function re-read |

This is a good-faith drift check, not a proof of consistency. It found the items in §3.

## 2. Mechanical results (run for this task)

| Check | Result |
|---|---|
| `gofmt -l .` | clean (no files listed) |
| `go vet ./...` | clean |
| `go test -count=1 ./...` | all 13 packages with tests pass |
| `go test -race ./...` | **NOT RUN.** `-race` needs cgo and there is no C compiler (`gcc`) on this machine. Install `build-essential`, then run it. |
| `make` targets | **NOT RUN.** `make` is not installed here, so the `Makefile` is untested. |
| Acceptance run (`acceptance-report.md`) | 18 PASS, 0 FAIL, 1 SKIPPED (AC15, needs Gmail), 1 NOT RUN (TC-NFR-03) |
| Notes folder | 36 files, none newer than `go.mod`; the acceptance run also compares a hash before and after |
| Secrets scan | no matches for key/secret/password/token assignments, `AKIA…` keys, private-key headers or `ya29.` tokens in the repository (test files that hold the patterns are excluded) |
| Email scan | no address other than `@example.com` in the repository |
| Dependency audit | direct dependencies are exactly `modernc.org/sqlite v1.64.0`, `gopkg.in/yaml.v3 v3.0.1`, `github.com/spf13/cobra v1.10.2`. Nothing else is approved or present. |
| Gmail | no Gmail tool was called in any task. TASK-044 (the manual draft check) is **not run**: it needs your go-ahead and a test address (S-4). |

## 3. Drift found

### 3.1 Already known

| # | Where | Drift | Proposal |
|---|---|---|---|
| D-01 | `spec.md` header and §1 | Calls the architecture "proposed"; D-1 to D-11 are approved. | Reword to "approved". |
| D-02 | `spec.md` §7 | AC1–AC17 are "as proposed earlier"; they are defined only in `test-cases.md` §4. | Copy the AC list into the spec, or point to `test-cases.md` §4 as the definition. |
| D-03 | `test-cases.md` §3.4 | TC-DUE-24 to TC-DUE-28 have three columns; the table has four (meeting date missing). | Add the meeting-date column to those five rows. |
| D-04 | `CLAUDE.md` §0 and §11 | Says no SDD documents, code or skills exist, and the folder is not a git repository. All exist now. A `.git` directory with no commits also now exists in the parent folder (`notes (1)/.git`, created at 17:56 during this session). **It was not created by this task**, and CLAUDE.md §11 says not to `git init` without asking. | Update §0 on your request. Please confirm whether the `.git` folder is yours; nothing was committed. |
| D-05 | `CLAUDE.md` §8 | Mentions `update_draft`; the spec does not. The implementation leaves it unused and denied (P-5). | Add one line to the spec saying `update_draft` is unused and denied. |
| D-06 | `plan.md` TASK-011 | "line 10 (code fence)": the 2026-10-09 fence block is lines 8–11 and line 10 is the checkbox inside it. The 2026-09-21 blockquote starts at line 8; the trap item is line 9. | Correct the wording. The code is right. |
| D-07 | `arch.md` §6, `plan.md` TASK-045 | A second `followup` for the same hash is "refused". The command prints "already recorded as <id>" and exits 0. | Accept the code behaviour and change the wording, or specify a non-zero exit. |
| D-08 | `spec.md` FR-6.4, `modules.md` §5 | "Due date of the latest item". The golden file and the code use the latest member **with a resolved due date**. | Reword FR-6.4. |
| D-09 | `arch.md` §3, `modules.md` | `internal/config` (path precedence, path safety, permissions) is not in the layout. It is registered in `arch_test.go` provisionally. | Approve the package and add it to arch §3 and modules, or merge it into `cli`. |
| D-10 | `spec.md` FR-1.2, `modules.md` §1 | Extra skip reason `symlink_outside`; the golden file uses two flag spellings (`unresolved_date`, `weekday_checked`) that differ from the plan. The code accepts both; the golden file was partly renamed (see D-24). | Add the reason to FR-1.2; settle the flag names at G1. `weekday_checked` is a passed check, not `weekday_mismatch`. |
| D-11 | `spec.md` FR-8 (`summary`) | Lists "unresolved" per owner. An unresolved owner has no owner to count under, so the command prints unresolved-owner and unassigned chains as two separate lines. | Reword FR-8 to match. |
| D-12 | `plan.md` TASK-039 | Draft recording flags: the code and the skill use the arch §6 form `--record-draft --hash H --draft-id ID`. | Make the plan match arch §6. |
| D-13 | `modules.md` §8–§9 | The CLI has no clock (`time.Now` is only in `cmd/`). `--record-draft` stores the **as-of date at midnight UTC** as the creation time. | Add a clock to the CLI state so the record shows the real time (my recommendation), or accept. |

### 3.2 Found in this review

| # | Where | Drift | Proposal |
|---|---|---|---|
| D-14 | `modules.md` §8, `CLAUDE.md` §5 and §10 | `internal/app` has only `Ingest` and `List`. The modules doc also lists `Complete`, `Resolve`, `Summary`, `Followup` and `RecordDraft`. Those commands call the store and the email package directly from `internal/cli`, and the per-owner counting in `summary` lives in the CLI. That conflicts with "business logic independent of the CLI". | Move these into `app` in a follow-up task (my recommendation), or accept and edit the modules doc. |
| D-15 | `modules.md` §1–§7 | Names and shapes differ from the code: no single `ParseNote` (it is `ParseMeta`, `ScanLines`, `ExtractItems`); `ParseMeetingDate` is `ResolveMeetingDate`; `Render` is `email.Build` with its own `ChainView` input; the `Store` interface is `PersistIngest`, `Chains`, `Chain`, `MarkComplete`, `SaveOwnerDecision`, `OwnerDecisions` (the draft methods are on `*store.DB` but not on the interface); `Flag.Code` is a typed `FlagCode`. | Update modules.md to the real signatures. It describes itself as sketches. |
| D-16 | `spec.md` FR-5 | "No year → year of the meeting date". The code and TC-DUE-26 roll a year-less date to the next year when it is more than 183 days before the meeting (`by 5 Jan` in December). The 183-day cutoff is not specified anywhere. | Add the rule and the cutoff to FR-5, or drop it. |
| D-17 | `spec.md` FR-8 | Flags beyond the spec: `list --due-after`, `--chain`, `--source`; `ingest --json`; `ingest --seed-registry` (arch D-4 has this one). | Approve them or remove them. |
| D-18 | `arch.md` D-11 | `ingest --strict` counts skipped files as warnings, so `--strict` on the sample notes always exits 3. | Confirm, or make `--strict` fail only on parse problems. |
| D-19 | `spec.md` FR-4.5 | `resolve` stores the decision only; it takes effect at the next `ingest`. The spec is silent. | Say so in FR-4.5, or apply it at once (a larger store change). |
| D-20 | `spec.md` FR-6.5, requirements §4.1 | A manual `complete` always wins over a later unchecked reappearance. The spec only covers the `[x]` case. | State the rule. |
| D-21 | `spec.md` FR-8 (`followup`) | "writes a draft payload". The command prints the payload with `--json`; it writes no file. | Reword (arch §6 already says "prints"). |
| D-22 | `CLAUDE.md` §9, `plan.md` P-4 | Path validation, `0700`/`0600` permissions and "store not inside `notes/`" are implemented but were never approved as NFR-6. | Approve NFR-6 in the spec. |
| D-23 | `arch.md` D-9 | Says `log/slog`. The code has no logging at all (nothing logs emails, which is the point). | Reword D-9 to "no logging in v1". |
| D-24 | `testdata/golden/items.json` | G1 is not formally approved. Provisional edits: the two `untitled.md` items now carry `low_confidence` (OQ-2); the Lena "for November" flag was renamed to `date_unresolved`. The `_meta` flag list still names the old spellings. A backup of the original exists in the session scratchpad (not in the repository). | Review the golden file (G1). |
| D-25 | `modules.md` §6 | Schema: migration 002 adds `meeting_flags` and `counters` (meeting-level flags; chain IDs that are never reused). The column layout of all tables was designed during TASK-005, not specified. | Review `001_init.sql` and `002_…sql`, then update §6. |
| D-26 | `spec.md` FR-10.3 | `.claude/settings.json` denies 28 Gmail tools including read-only ones (`get_message`, `search_threads`, `list_drafts`…), stricter than "send / reply / forward / message-modify". Only `create_draft` is allowed. | Confirm. Side effect: the skill cannot read Gmail at all. |
| D-27 | `SKILL.md` | The `create_draft` argument names (`to`, `subject`, `body`) were not checked against the connector's schema, because that would load a Gmail tool. The skill uses `go run ./cmd/actiontrack …`, which needs the Go toolchain present. | Confirm during TASK-044. |
| D-28 | `acceptance-report.md` | Test files cannot report `-race` or the formatter state, so TC-NFR-03 is "NOT RUN" in the report; the real results are in §2 above. | None. |

## 4. Measured differences from the draft golden file (not hidden)

These came out of the acceptance run. They are open G1 questions, not defects the code can settle.

1. **Flag placement (Anita wireframes):** the pair scores 0.50 and is not merged, as in golden. The code flags the later item (`2026-09-15-quote-portal-weekly.md:10`); golden flags the earlier one (`2026-09-01-quote-portal-kickoff.md:11`). Recommendation: flag both sides.
2. **Lena quotes pair:** "publish the quotes" vs "collect 5 quotes" scores about 0.29, below the 0.5 flag threshold. Golden flags it (`2026-10-05-onboarding-retro.md:10`); the code does not. A lower flag threshold would also flag unrelated pairs.
3. **Extra flag (Priya Shah invoice rounding):** the pair scores 0.50 and the code flags it (`2026-09-29-billing-cutover-planning.md:9`); golden does not. They look like different tasks, so the 0.5 threshold may be slightly loose.
4. **"mid-October" (`2026-09-30-q4-offsite.md:12`):** the code gives `date_unresolved` plus `low_confidence` per the plan; golden has only `low_confidence`.
5. **Golden single-item chains:** golden lists no due date for its three single-item chains although their items have one.

## 5. Not done

- **TASK-044** (manual draft check with a real test address): not run; AC15 is SKIPPED.
- **`-race`**: not run (no C compiler).
- **`make`**: not run (not installed).
- **Gate G1** (golden file approval) and the decisions D-01 to D-28 above are waiting for you.

---

## SPEC-CHANGE-GMAIL-CLI (user-approved change; approved documents not yet updated)

The user decided that the **CLI itself creates Gmail drafts**. This supersedes the approved requirement "the CLI never contacts Gmail; draft creation goes only through a Claude Code skill" (spec FR-10, arch §6, CLAUDE.md §0 and §8 wording). Approved documents were **not** edited; they need the user's approval to be brought in line.

| Item | Change |
|---|---|
| New dependency | `golang.org/x/oauth2` (the only addition; no Google API client). Needs approval under CLAUDE.md §5. |
| New package | `internal/gmail`: `client.go` (one `POST /gmail/v1/users/me/drafts`, no retry, base64url RFC 2822, header-injection rejected) and `auth.go` (OAuth loopback with PKCE, token cache). Leaf package; registered in `arch_test.go`. |
| New command | `actiontrack gmail-auth` (browser login once; token at `<db dir>/gmail-token.json`, 0600 in a 0700 dir). |
| Changed command | `followup` gains `--create-draft`, `--yes`, `--gmail-credentials`; `--force` now also applies to `--create-draft`. `--record-draft` is unchanged. |
| New configuration | env `ACTIONTRACK_GMAIL_CREDENTIALS` (path to the Google client JSON, never in the repo). |
| New skill | `.claude/skills/followup-draft-cli/SKILL.md` (CLI path, no connector tools). The connector skill `followup-draft` and the deny rules in `.claude/settings.json` are unchanged. |
| Safety tests | `safety_test.go`: the Gmail API host and drafts path are allowed only in `internal/gmail/client.go`; new tests check the package is draft-only (one POST, no delivery vocabulary) and the CLI skill is restricted to the two CLI commands. `cmd_followup_test.go` source scan now allows the `internal/gmail` import but still bans send-capable and raw HTTP/OAuth code in `cmd_followup.go`. |
| Scope caveat | Google has no draft-only scope; `gmail.compose` is requested. The draft-only guarantee is enforced by code and tests, not by the token. To be accepted by the user. |
| Not verified | No call was ever made to the real Gmail API or Google's OAuth endpoints; everything was tested against `httptest` servers and fakes. `gmail-auth` was not run for real. TASK-044 (real draft, nothing in Sent) is still not run; AC15 stays SKIPPED. |
