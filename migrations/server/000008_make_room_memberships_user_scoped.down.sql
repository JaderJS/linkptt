-- O rollback restaura o formato antigo usando uma sessão legada.
-- Não é possível recuperar a distribuição original entre sessões.

DROP INDEX IF EXISTS room_memberships_active_user_idx;

ALTER TABLE room_memberships
    DROP CONSTRAINT room_memberships_pk;

ALTER TABLE room_memberships
    ADD COLUMN session_id TEXT;

UPDATE room_memberships
SET session_id = 'legacy-global-membership';

ALTER TABLE room_memberships
    ALTER COLUMN session_id SET NOT NULL;

ALTER TABLE room_memberships
    ADD CONSTRAINT room_memberships_session_id_not_empty
    CHECK (LENGTH(BTRIM(session_id)) > 0);

ALTER TABLE room_memberships
    ADD CONSTRAINT room_memberships_pk
    PRIMARY KEY (room_id, user_id, session_id);

CREATE INDEX room_memberships_active_session_idx
    ON room_memberships (user_id, session_id, room_id)
    WHERE kicked_at IS NULL;