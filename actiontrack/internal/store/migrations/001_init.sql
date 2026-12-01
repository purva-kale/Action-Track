CREATE TABLE meetings (
    file         TEXT PRIMARY KEY,
    title        TEXT NOT NULL DEFAULT '',
    date         TEXT,
    date_unknown INTEGER NOT NULL DEFAULT 0,
    attendees    TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE chains (
    id         TEXT PRIMARY KEY,
    title      TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL CHECK (status IN ('open', 'done'))
);

CREATE TABLE items (
    id             TEXT PRIMARY KEY,
    key            TEXT NOT NULL UNIQUE,
    chain_id       TEXT REFERENCES chains(id),
    file           TEXT NOT NULL REFERENCES meetings(file),
    line           INTEGER NOT NULL,
    text           TEXT NOT NULL,
    owner_raw      TEXT NOT NULL DEFAULT '',
    due_raw        TEXT NOT NULL DEFAULT '',
    due            TEXT,
    due_state      TEXT NOT NULL CHECK (due_state IN ('missing', 'resolved', 'unresolved')),
    done           INTEGER NOT NULL DEFAULT 0,
    confidence     TEXT NOT NULL CHECK (confidence IN ('high', 'low')),
    section        TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL CHECK (kind IN ('checkbox', 'table', 'action')),
    source_removed INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX items_chain ON items(chain_id);
CREATE INDEX items_file ON items(file);

CREATE TABLE item_owners (
    item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    person  TEXT NOT NULL,
    role    TEXT NOT NULL DEFAULT 'owner' CHECK (role IN ('owner', 'helper', 'candidate')),
    PRIMARY KEY (item_id, person, role)
);

CREATE TABLE flags (
    item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    code    TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (item_id, code)
);

CREATE TABLE owner_decisions (
    key    TEXT PRIMARY KEY,
    person TEXT NOT NULL
);

CREATE TABLE manual_completions (
    chain_id     TEXT PRIMARY KEY,
    completed_at TEXT NOT NULL
);

CREATE TABLE drafts (
    hash       TEXT PRIMARY KEY,
    owner      TEXT NOT NULL,
    draft_id   TEXT NOT NULL,
    created_at TEXT NOT NULL
);
