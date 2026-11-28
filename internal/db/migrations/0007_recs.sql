-- who gets recommendation playlists
CREATE TABLE IF NOT EXISTS rec_users (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    navidrome_user     TEXT NOT NULL UNIQUE,
    navidrome_password BLOB NOT NULL, -- encrypted with DREDGE_SECRET_KEY
    listenbrainz_user  TEXT NOT NULL,
    follow             TEXT NOT NULL, -- playlist types, one per line
    created_at         INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS rec_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- the current playlist of each type for each user
CREATE TABLE IF NOT EXISTS rec_playlists (
    user_id      INTEGER NOT NULL,
    patch        TEXT NOT NULL, -- the type, as ListenBrainz names it
    playlist     TEXT NOT NULL, -- its link, as in playlist_tracks
    name         TEXT NOT NULL DEFAULT '',
    navidrome_id TEXT NOT NULL DEFAULT '', -- the Navidrome playlist it is copied to
    synced       INTEGER NOT NULL DEFAULT 0, -- tracks in the Navidrome playlist
    total        INTEGER NOT NULL DEFAULT 0,
    found_at     INTEGER NOT NULL,
    synced_at    INTEGER,
    PRIMARY KEY (user_id, patch)
);
