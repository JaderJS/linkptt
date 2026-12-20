-- Consolida os vínculos antigos por sala e usuário.
-- Se qualquer sessão tinha um vínculo ativo, o vínculo consolidado
-- continua ativo. Só preserva a expulsão quando todas foram expulsas.

CREATE TABLE room_memberships_user_scope (
    room_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    kicked_at TIMESTAMPTZ,

    CONSTRAINT room_memberships_user_scope_pk
        PRIMARY KEY (room_id, user_id),

    CONSTRAINT room_memberships_user_scope_room_fk
        FOREIGN KEY (room_id)
        REFERENCES rooms(id)
        ON DELETE CASCADE,

    CONSTRAINT room_memberships_user_scope_user_id_not_empty
        CHECK (LENGTH(BTRIM(user_id)) > 0),

    CONSTRAINT room_memberships_user_scope_kicked_at_valid
        CHECK (
            kicked_at IS NULL OR
            kicked_at >= joined_at
        )
);

INSERT INTO room_memberships_user_scope (
    room_id,
    user_id,
    joined_at,
    kicked_at
)
SELECT
    room_id,
    user_id,
    MIN(joined_at),
    CASE
        WHEN BOOL_OR(kicked_at IS NULL) THEN NULL
        ELSE MIN(kicked_at)
    END
FROM room_memberships
GROUP BY room_id, user_id;

DROP TABLE room_memberships;

ALTER TABLE room_memberships_user_scope
    RENAME TO room_memberships;

ALTER TABLE room_memberships
    RENAME CONSTRAINT room_memberships_user_scope_pk
    TO room_memberships_pk;

CREATE INDEX room_memberships_active_user_idx
    ON room_memberships (user_id, room_id)
    WHERE kicked_at IS NULL;

CREATE INDEX room_memberships_active_room_idx
    ON room_memberships (room_id, user_id)
    WHERE kicked_at IS NULL;