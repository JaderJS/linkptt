CREATE TABLE transmission_recordings (
    id TEXT PRIMARY KEY,

    room_id TEXT NOT NULL,
    participant_id TEXT NOT NULL,
    lease_id TEXT NOT NULL,

    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,

    ptt_duration_ms BIGINT,
    audio_samples BIGINT NOT NULL DEFAULT 0,

    storage_key TEXT,
    file_size_bytes BIGINT NOT NULL DEFAULT 0,

    status TEXT NOT NULL DEFAULT 'recording',
    end_reason TEXT,
    failure_code TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT transmission_recordings_room_lease_unique
        UNIQUE (room_id, lease_id),

    CONSTRAINT transmission_recordings_status_check
        CHECK (
            status IN (
                'recording',
                'completed',
                'no_audio',
                'incomplete',
                'failed'
            )
        ),

    CONSTRAINT transmission_recordings_end_time_check
        CHECK (
            ended_at IS NULL
            OR ended_at >= started_at
        ),

    CONSTRAINT transmission_recordings_duration_check
        CHECK (
            (ptt_duration_ms IS NULL OR ptt_duration_ms >= 0)
            AND audio_samples >= 0
            AND file_size_bytes >= 0
        ),

    CONSTRAINT transmission_recordings_end_reason_check
        CHECK (
            (status = 'recording' AND end_reason IS NULL)
            OR
            (status <> 'recording' AND end_reason IS NOT NULL)
        ),

    CONSTRAINT transmission_recordings_state_check
        CHECK (
            (
                status = 'recording'
                AND ended_at IS NULL
                AND ptt_duration_ms IS NULL
                AND storage_key IS NULL
                AND file_size_bytes = 0
            )
            OR
            (
                status = 'completed'
                AND ended_at IS NOT NULL
                AND ptt_duration_ms IS NOT NULL
                AND audio_samples > 0
                AND storage_key IS NOT NULL
                AND LENGTH(BTRIM(storage_key)) > 0
                AND file_size_bytes > 0
            )
            OR
            (
                status = 'no_audio'
                AND ended_at IS NOT NULL
                AND ptt_duration_ms IS NOT NULL
                AND audio_samples = 0
                AND storage_key IS NULL
                AND file_size_bytes = 0
            )
            OR
            (
                status IN ('incomplete', 'failed')
                AND ended_at IS NOT NULL
                AND ptt_duration_ms IS NOT NULL
                AND failure_code IS NOT NULL
                AND LENGTH(BTRIM(failure_code)) > 0
            )
        )
);

CREATE INDEX transmission_recordings_room_started_idx
    ON transmission_recordings (room_id, started_at DESC);

CREATE INDEX transmission_recordings_participant_started_idx
    ON transmission_recordings (participant_id, started_at DESC);

CREATE INDEX transmission_recordings_started_idx
    ON transmission_recordings (started_at DESC);

CREATE INDEX transmission_recordings_status_idx
    ON transmission_recordings (status);