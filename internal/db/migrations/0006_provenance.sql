ALTER TABLE jobs ADD COLUMN origin TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN wanted_key TEXT NOT NULL DEFAULT '';
ALTER TABLE wanted ADD COLUMN origin TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS playlist_tracks (
    playlist TEXT NOT NULL,
    pos      INTEGER NOT NULL,
    key      TEXT NOT NULL,
    title    TEXT NOT NULL,
    artists  TEXT NOT NULL DEFAULT '',
    path     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (playlist, pos)
);

CREATE INDEX IF NOT EXISTS playlist_tracks_key ON playlist_tracks (key);

CREATE TABLE IF NOT EXISTS provisional (
    path     TEXT PRIMARY KEY,
    added_at INTEGER NOT NULL,
    kept_at  INTEGER
);
