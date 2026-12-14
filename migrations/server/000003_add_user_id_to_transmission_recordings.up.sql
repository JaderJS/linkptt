ALTER TABLE transmission_recordings
    ADD COLUMN user_id TEXT;

CREATE INDEX transmission_recordings_user_started_idx
    ON transmission_recordings (user_id, started_at DESC)
    WHERE user_id IS NOT NULL;