CREATE TABLE room_credentials (
    room_id TEXT PRIMARY KEY,

    password_hash TEXT NOT NULL,

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT room_credentials_room_fk
        FOREIGN KEY (room_id)
        REFERENCES rooms(id)
        ON DELETE CASCADE,

    CONSTRAINT room_credentials_hash_not_empty
        CHECK (LENGTH(BTRIM(password_hash)) > 0),

    CONSTRAINT room_credentials_argon2id
        CHECK (password_hash LIKE '$argon2id$%')
);


CREATE TABLE room_memberships (
    room_id TEXT NOT NULL,

    user_id TEXT NOT NULL,

    session_id TEXT NOT NULL,

    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    kicked_at TIMESTAMPTZ,

    CONSTRAINT room_memberships_pk
        PRIMARY KEY (room_id, user_id, session_id),

    CONSTRAINT room_memberships_room_fk
        FOREIGN KEY (room_id)
        REFERENCES rooms(id)
        ON DELETE CASCADE,

    CONSTRAINT room_memberships_user_id_not_empty
        CHECK (LENGTH(BTRIM(user_id)) > 0),

    CONSTRAINT room_memberships_session_id_not_empty
        CHECK (LENGTH(BTRIM(session_id)) > 0),

    CONSTRAINT room_memberships_kicked_at_valid
        CHECK (
            kicked_at IS NULL OR
            kicked_at >= joined_at
        )
);


-- Busca as salas autorizadas de uma sessão.
CREATE INDEX room_memberships_active_session_idx
    ON room_memberships (user_id, session_id, room_id)
    WHERE kicked_at IS NULL;


-- Busca os usuários autorizados em uma sala.
CREATE INDEX room_memberships_active_room_idx
    ON room_memberships (room_id, user_id)
    WHERE kicked_at IS NULL;