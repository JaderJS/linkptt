ALTER TABLE rooms
    ADD COLUMN name TEXT,
    ADD COLUMN description TEXT NOT NULL DEFAULT '',
    ADD COLUMN archived_at TIMESTAMPTZ;

-- Salas já existentes recebem o próprio ID como nome.
UPDATE rooms
SET name = id
WHERE name IS NULL;

ALTER TABLE rooms
    ALTER COLUMN name SET NOT NULL;

ALTER TABLE rooms
    ADD CONSTRAINT rooms_name_not_empty
    CHECK (LENGTH(BTRIM(name)) > 0);