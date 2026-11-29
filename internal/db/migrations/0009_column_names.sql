ALTER TABLE playlist_tracks RENAME COLUMN playlist TO playlist_url;
ALTER TABLE provisional RENAME COLUMN unlisted_at TO in_no_playlist_since;
ALTER TABLE rec_users RENAME COLUMN navidrome_password TO sealed_navidrome_password;
ALTER TABLE rec_playlists RENAME COLUMN playlist TO playlist_url;
ALTER TABLE rec_playlists RENAME COLUMN synced TO synced_tracks;
ALTER TABLE rec_trash RENAME COLUMN path TO original_path;

CREATE TABLE IF NOT EXISTS rec_followed_types (
    user_id INTEGER NOT NULL,
    patch   TEXT NOT NULL,
    PRIMARY KEY (user_id, patch)
);

INSERT INTO rec_followed_types (user_id, patch)
SELECT u.id, t.value
FROM rec_users u, json_each('["' || replace(u.follow, char(10), '","') || '"]') t
WHERE t.value <> '';

ALTER TABLE rec_users DROP COLUMN follow;
