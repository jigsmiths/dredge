ALTER TABLE provisional ADD COLUMN size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE provisional ADD COLUMN unlisted_at INTEGER;

CREATE TABLE IF NOT EXISTS rec_trash (
    trash_path TEXT PRIMARY KEY,
    path       TEXT NOT NULL,
    trashed_at INTEGER NOT NULL
);
