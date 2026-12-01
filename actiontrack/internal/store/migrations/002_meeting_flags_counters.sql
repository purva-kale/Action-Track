CREATE TABLE meeting_flags (
    file    TEXT NOT NULL REFERENCES meetings(file) ON DELETE CASCADE,
    code    TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (file, code)
);

-- Monotonic counters (e.g. chain IDs AT-0001...) so an ID is never reused
-- after a chain disappears.
CREATE TABLE counters (
    name  TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);
