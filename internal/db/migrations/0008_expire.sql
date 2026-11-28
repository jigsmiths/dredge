ALTER TABLE provisional ADD COLUMN size INTEGER NOT NULL DEFAULT 0; -- of the file as dredge wrote it
ALTER TABLE provisional ADD COLUMN unlisted_at INTEGER; -- since when no current playlist has it

-- files dredge moved out of the library, to be deleted for good later
CREATE TABLE IF NOT EXISTS rec_trash (
    trash_path TEXT PRIMARY KEY, -- relative to the library root
    path       TEXT NOT NULL, -- where it was
    trashed_at INTEGER NOT NULL
);
