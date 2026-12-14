DROP INDEX IF EXISTS transmission_recordings_user_started_idx;

ALTER TABLE transmission_recordings
    DROP COLUMN IF EXISTS user_id;