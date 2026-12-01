# actiontrack

A local command-line tool that reads Markdown meeting notes, extracts action items (owner, due date, status, source file and line), stores them in a local SQLite database, links repeated commitments across meetings into one **chain**, and builds follow-up emails per owner. It never sends email. It contacts Gmail only when you ask it to create a **draft** (`followup --create-draft`).

- Parsing is deterministic (no LLM).
- Your notes are read-only. The tool never modifies, renames or deletes them.
- Intended for one person or a small team. There is no authentication.

## Build

Requires Go 1.26.

```
go build -o actiontrack ./cmd/actiontrack
go test ./...
```

Dependencies: `modernc.org/sqlite` (pure Go, no cgo), `gopkg.in/yaml.v3`, `github.com/spf13/cobra`.

## Where things live

| What | Default | Override |
|---|---|---|
| Database | `./.actiontrack/actiontrack.db` | `--db` or `ACTIONTRACK_DB` |
| People registry | `./people.yaml` | `--people` or `ACTIONTRACK_PEOPLE` |

Flag beats environment variable beats default. The store directory is created with mode 0700 and the database with 0600. A database path inside the notes folder is refused. `.actiontrack/`, `people.yaml` and `*.db` are gitignored.

## Notes folder conventions

- Only `*.md` files are read, in sorted order. Sub-folders are skipped unless you pass `--recursive`.
- A note normally starts with `# Meeting: <title>`, then `Date:` (ISO, `9 September 2026` or `Monday, 14 September 2026`) and `Attendees:` (comma-separated). A YAML-style front-matter block (`title`, `date`, `attendees: [..]`) is also accepted. If there is no usable date, the date in the filename is used.
- Action items are checkbox lines (`- [ ]` / `- [x]`), table rows and `ACTION:` lines. Items outside an "Action items" section are kept but flagged `low_confidence`.
- Blockquotes, fenced code and HTML comments are ignored. They are listed in the run report as informational lines (file, line, reason) and never extracted.
- Empty files, binary files and non-`.md` files are skipped with a reason in the report.

## People registry

Copy `people.example.yaml` to `people.yaml` and edit it. It lists each person, optional aliases and an email address. Emails are needed only for `followup`.

```
people:
  - name: Priya Nair
    aliases: [Priya N.]
    email: priya.nair@example.com
```

Names and emails must be unique, and an alias may belong to only one person. `ingest --seed-registry` adds attendee names that are missing (without an email) and saves the file with mode 0600.

Owners are resolved in this order and are never guessed: exact name or alias, then initial-qualified (`Priya N.`), then a bare first name narrowed by the meeting's attendees, then a name that is unique in the registry. Otherwise the owner stays unresolved.

## Commands

Global flags: `--db`, `--people`, `--as-of YYYY-MM-DD` (treat this date as today), `--strict`.

### ingest

```
actiontrack ingest <folder> [--recursive] [--seed-registry] [--json]
```

Reads the folder, stores the items and prints a run report: files seen, ingested and skipped (with reasons), warnings, ignored lines and a "Stored" line. Re-running is idempotent: no duplicates, and completed status is kept. Output on the sample notes:

```
Registry: added 9 people without email.
Files seen: 36  ingested: 33  skipped: 3
Skipped files:
  2026-09-09-notes-final-v2.md: empty (file is empty)
  2026-09-19-offsite-draft.txt: non_md (not a .md file)
  scratch.md: binary (contains NUL bytes or invalid UTF-8)
...
Stored: 119 items in 96 chains; 2 possible duplicates flagged.
```

### list

```
actiontrack list [--status open|done|overdue] [--owner NAME] [--unassigned]
                 [--due-before DATE] [--due-after DATE] [--flagged]
                 [--chain ID] [--source TEXT] [--json | --csv]
```

One row per chain (ID, status, owner, due, flags, action, source `file:line`). The due column shows the date, `—` when no date phrase was written, or `date unresolved: <phrase>`. `--owner` takes a full name; an ambiguous first name such as `Priya` is rejected and the candidates are listed. `--unassigned` shows chains with no resolved owner (both unresolved and unnamed owners). JSON has no chain history. CSV values starting with `=`, `+`, `-` or `@` are prefixed with `'`.

```
actiontrack --as-of 2026-10-15 list --status overdue
```

### summary

```
actiontrack summary
```

Per-owner counts of open, overdue (a subset of open) and done chains, followed by the number of chains whose owner is unresolved and the number with no owner named. Example on the sample notes at `--as-of 2026-10-15`: Karan Joshi 10 open, 6 overdue, 3 done; 7 owner-unresolved; 5 unassigned.

### complete

```
actiontrack complete <chain-id>
```

Marks a chain done in the database only (notes are never edited). Completing an already-done chain says so and changes nothing. An unknown id exits 1. A manual completion is kept across re-ingests.

### resolve

```
actiontrack resolve <chain-id> --owner "Full Name"
```

Records the owner of a chain whose owner is unresolved. The name must match exactly one registry person; unknown or ambiguous names are rejected and nothing is stored. The decision is stored and **applies on the next `ingest`** (it is keyed on source file and item text, so it does not survive rewording that line).

### followup

```
actiontrack followup --owner <name> [--json]
actiontrack followup --record-draft --owner <name> --hash sha256:... --draft-id ID [--force]
```

Dry run: prints one email for one owner (overdue items first, then open ones, each with its source `file:line`; no CC, no signature) and a footer saying nothing was sent. `--json` prints the payload: `owner`, `to`, `subject`, `body`, `item_ids`, `hash`, `as_of`. The hash covers recipient, subject and body, and changes when the item set changes.

Refusals (exit 1): ambiguous owner (candidates listed by name), unknown owner, owner without an email in the registry. An owner with no open items gets a message only.

`--record-draft` stores that a draft was created. It requires a non-empty `--draft-id` and a `sha256:` hash, and refuses to record twice for the same owner and hash unless `--force` is given.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Runtime failure (missing folder, unknown id, ambiguous owner, owner without email, ...) |
| 2 | Usage error (unknown command or flag, invalid `--as-of`, bad argument combination) |
| 3 | With `--strict` only: the run completed but raised warnings. Skipped files count as warnings, so `ingest --strict` on the sample notes exits 3. |

## What gets flagged

| Flag | Why |
|---|---|
| `owner_unresolved` | The owner could not be determined (for example an ambiguous first name). Use `resolve`. |
| `owner_not_attendee` | The owner was matched but was not an attendee of that meeting. |
| `low_confidence` | The item is outside an "Action items" section, or the note has no header. |
| `possible_duplicate` | A similar item exists but is not similar enough to merge. Not merged; flagged for review (there is no command to confirm or reject it yet). |
| `reopened` | A chain was closed and a later occurrence is unchecked again. |
| `source_removed` | The item's line is no longer in its note. It is kept, never deleted. |
| `date_unresolved`, `event_relative`, `start_only`, `date_unknown` | The due phrase could not be turned into a date (for example "mid-October", "before the next review", "from 9 Oct"), or the meeting date is unknown. The raw phrase is always kept and the item is never treated as overdue. |
| `weekday_mismatch`, `header_date_fallback` | The weekday does not match the date, or the header date was unparseable and the filename date was used. |

Due dates are never guessed. "by Friday" means the first Friday strictly after the meeting date. Items with no due date are never overdue.

## Gmail drafts from the CLI (draft only)

`followup --owner "<name>" --create-draft` creates **one Gmail draft**. The tool never sends, answers or relays email: its only Gmail request is "create a draft". You review the draft in Gmail and send it yourself.

### One-time setup

1. In [Google Cloud Console](https://console.cloud.google.com/), create or pick a project and **enable the Gmail API**.
2. Configure the OAuth consent screen (type *External* is fine for personal use; add yourself as a test user).
3. Create credentials: **OAuth client ID**, application type **Desktop app**. Download the client JSON.
4. Keep that file **outside this repository** (it is a credential) and point the tool at it:
   ```bash
   export ACTIONTRACK_GMAIL_CREDENTIALS="$HOME/secrets/actiontrack-client.json"   # or pass --gmail-credentials <path>
   ```
5. Sign in once. This prints a URL, you open it in your browser and approve, and the tool listens on `127.0.0.1` (random port, 3-minute limit) for the redirect:
   ```bash
   go run ./cmd/actiontrack gmail-auth
   ```
   The token is cached next to the database as `.actiontrack/gmail-token.json` (file mode 0600, folder 0700, git-ignored) and refreshed automatically. Run `gmail-auth` again if Google revokes it.

### Create a draft

```bash
go run ./cmd/actiontrack followup --owner "Karan Joshi" --create-draft
```

It prints the full email, asks `Create Gmail draft? [y/N]` (only `y` or `yes` continues; anything else aborts with exit 0 and creates nothing), creates the draft and records it so the same email is not drafted twice. On success it prints `Draft created: <id>. Nothing was sent; review it in Gmail Drafts and send manually.` Success is claimed only when Gmail returned a draft id.

| Flag | Meaning |
|---|---|
| `--create-draft` | Create the Gmail draft after confirmation. Cannot be combined with `--json` or `--record-draft`. |
| `--yes` | Skip the confirmation prompt (the email is still printed first). |
| `--force` | Create another draft even though this exact email (same owner and hash) is already recorded. Without it the run is refused with exit 1. |
| `--gmail-credentials <path>` | Google client JSON (overrides `ACTIONTRACK_GMAIL_CREDENTIALS`). |

Exit codes: `0` draft created, or you declined the prompt, or there is nothing to send; `1` Gmail is not set up or not signed in (the message says which step to run), Gmail returned an error or no draft id, an owner refusal, or a refused duplicate; `2` usage error. A Gmail failure records nothing and is **not retried**, because a retry could create a second draft.

The owner rules are unchanged: an ambiguous name, an owner without an email address or an unknown owner is refused before any Gmail call.

### Scope caveat

Google offers no draft-only OAuth scope. The tool requests `https://www.googleapis.com/auth/gmail.compose`, the narrowest scope that allows creating drafts; it also technically permits other compose-type actions. The draft-only guarantee is enforced by this tool's code (one `POST` to the drafts collection, checked by tests that fail if any other Gmail call is added) and not by the token. Treat the client file and token like passwords, and revoke access at <https://myaccount.google.com/permissions> if you stop using the tool.

### Claude Code skills

Two skills do the same job with Claude Code in the loop (the email is shown and approval is asked before anything is created):

- `.claude/skills/followup-draft-cli/SKILL.md`: drives this CLI (`followup`, then `followup --create-draft --yes`). Allowed tools are only those two CLI commands.
- `.claude/skills/followup-draft/SKILL.md`: uses the Claude Code Gmail connector's draft tool instead of the CLI's own Gmail connection. `.claude/settings.json` denies every other Gmail connector tool.

## Troubleshooting

- `go test -race` fails with "-race requires cgo": install a C compiler (for example `build-essential`). Plain `go test ./...` works without one.
- `owner "..." has no email address`: add the address to `people.yaml`.
- `owner "Priya" is ambiguous`: use the full name.
- `ingest --strict` exits 3 on the sample notes because three files are skipped by design.

## Known limitations

- A flagged `possible_duplicate` cannot yet be confirmed or rejected from the CLI.
- `resolve` takes effect on the next `ingest`, not immediately.
- Chain linking is similarity-based and can miss or over-flag reworded commitments (for example it does not flag "publish the customer quotes" against "collect 5 customer quotes").
