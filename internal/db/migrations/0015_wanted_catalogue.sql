ALTER TABLE wanted ADD COLUMN catalogue TEXT NOT NULL DEFAULT 'missing';
UPDATE wanted SET catalogue = CASE WHEN reason = 'lossy only' THEN 'lossy' ELSE 'needs_session' END WHERE lossy_in_catalogue = 1;
ALTER TABLE wanted DROP COLUMN lossy_in_catalogue;
