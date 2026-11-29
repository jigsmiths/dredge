CREATE TABLE IF NOT EXISTS rec_users (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    navidrome_user     TEXT NOT NULL UNIQUE,
    navidrome_password BLOB NOT NULL,
    listenbrainz_user  TEXT NOT NULL,
    follow             TEXT NOT NULL,
    created_at         INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS rec_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS rec_playlists (
    user_id      INTEGER NOT NULL,
    patch        TEXT NOT NULL,
    playlist     TEXT NOT NULL,
    name         TEXT NOT NULL DEFAULT '',
    navidrome_id TEXT NOT NULL DEFAULT '',
    synced       INTEGER NOT NULL DEFAULT 0,
    total        INTEGER NOT NULL DEFAULT 0,
    found_at     INTEGER NOT NULL,
    synced_at    INTEGER,
    PRIMARY KEY (user_id, patch)
);
