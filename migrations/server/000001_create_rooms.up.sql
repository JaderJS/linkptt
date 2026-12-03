CREATE TABLE rooms (
    id TEXT PRIMARY KEY,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT rooms_id_not_empty
        CHECK (LENGTH(BTRIM(id)) > 0)
);