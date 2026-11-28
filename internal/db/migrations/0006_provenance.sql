ALTER TABLE jobs ADD COLUMN origin TEXT NOT NULL DEFAULT ''; -- 'recommendation', or empty for a job someone asked for
ALTER TABLE jobs ADD COLUMN wanted_key TEXT NOT NULL DEFAULT ''; -- the wanted entry a picked track job fetches
ALTER TABLE wanted ADD COLUMN origin TEXT NOT NULL DEFAULT ''; -- 'recommendation' while only recommendations want it

-- the tracks of each recommendation playlist, which outlive the job that fetched them
CREATE TABLE IF NOT EXISTS playlist_tracks (
    playlist TEXT NOT NULL, -- the playlist's link
    pos      INTEGER NOT NULL,
    key      TEXT NOT NULL, -- as wanted.key
    title    TEXT NOT NULL,
    artists  TEXT NOT NULL DEFAULT '',
    path     TEXT NOT NULL DEFAULT '', -- relative to the library root, empty until the library has the track
    PRIMARY KEY (playlist, pos)
);

CREATE INDEX IF NOT EXISTS playlist_tracks_key ON playlist_tracks (key);

-- files dredge downloaded only because a recommendation listed them
CREATE TABLE IF NOT EXISTS provisional (
    path     TEXT PRIMARY KEY, -- relative to the library root
    added_at INTEGER NOT NULL,
    kept_at  INTEGER -- set once a job someone asked for finds the file
);
