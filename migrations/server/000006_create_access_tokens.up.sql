
CREATE TABLE access_tokens (
    id TEXT PRIMARY KEY,

    user_id TEXT NOT NULL,
    name TEXT NOT NULL,

    token_hash BYTEA NOT NULL,
    token_prefix TEXT NOT NULL,

    created_by_user_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,

    CONSTRAINT access_tokens_name_not_empty
        CHECK (LENGTH(BTRIM(name)) > 0),

    CONSTRAINT access_tokens_hash_length
        CHECK (OCTET_LENGTH(token_hash) = 32),

    CONSTRAINT access_tokens_expiration_valid
        CHECK (expires_at IS NULL OR expires_at > created_at),

    CONSTRAINT access_tokens_revocation_valid
        CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE UNIQUE INDEX access_tokens_hash_idx
    ON access_tokens (token_hash);

CREATE INDEX access_tokens_user_active_idx
    ON access_tokens (user_id)
    WHERE revoked_at IS NULL;

CREATE INDEX access_tokens_prefix_idx
    ON access_tokens (token_prefix);


CREATE TABLE access_token_rooms (
    token_id TEXT NOT NULL,
    room_id TEXT NOT NULL,

    PRIMARY KEY (token_id, room_id),

    CONSTRAINT access_token_rooms_token_fk
        FOREIGN KEY (token_id)
        REFERENCES access_tokens(id)
        ON DELETE CASCADE,

    CONSTRAINT access_token_rooms_room_fk
        FOREIGN KEY (room_id)
        REFERENCES rooms(id)
        ON DELETE RESTRICT
);

CREATE INDEX access_token_rooms_room_idx
    ON access_token_rooms (room_id);
