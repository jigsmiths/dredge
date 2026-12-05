CREATE TABLE IF NOT EXISTS rec_mixes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER NOT NULL,
    name       TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS rec_mix_tracks (
    mix_id      INTEGER NOT NULL,
    pos         INTEGER NOT NULL,
    title       TEXT NOT NULL,
    artists     TEXT NOT NULL,
    album       TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    isrc        TEXT NOT NULL DEFAULT '',
    source_id   TEXT NOT NULL DEFAULT '',
    artist_mbid TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (mix_id, pos)
);
