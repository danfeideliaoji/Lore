CREATE TABLE story_events (
    sequence INTEGER PRIMARY KEY CHECK (sequence > 0),
    kind TEXT NOT NULL,
    record BLOB NOT NULL CHECK (length(record) BETWEEN 1 AND 16777216)
) STRICT;

-- Detect lost suffixes even when the remaining chain is valid.
CREATE TABLE story_head (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    revision INTEGER NOT NULL,
    hash TEXT NOT NULL
) STRICT;
INSERT INTO story_head VALUES (1, 0, '');
PRAGMA user_version = 1;
