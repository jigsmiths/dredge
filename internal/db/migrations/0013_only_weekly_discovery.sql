INSERT OR IGNORE INTO rec_followed_types (user_id, patch)
SELECT id, 'weekly-discovery' FROM rec_users;

DELETE FROM rec_followed_types WHERE patch IN ('weekly-exploration', 'weekly-jams', 'daily-jams');
DELETE FROM rec_playlists WHERE patch IN ('weekly-exploration', 'weekly-jams', 'daily-jams');
