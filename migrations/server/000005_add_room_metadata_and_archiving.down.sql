ALTER TABLE rooms
    DROP CONSTRAINT IF EXISTS rooms_name_not_empty;

ALTER TABLE rooms
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS name;