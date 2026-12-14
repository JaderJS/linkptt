
CREATE TABLE organizations (
    id TEXT PRIMARY KEY,

    name TEXT NOT NULL,

    status TEXT NOT NULL DEFAULT 'active',

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT organizations_id_not_empty
        CHECK (LENGTH(BTRIM(id)) > 0),

    CONSTRAINT organizations_name_not_empty
        CHECK (LENGTH(BTRIM(name)) > 0),

    CONSTRAINT organizations_status_check
        CHECK (status IN ('active', 'suspended'))
);

CREATE TABLE organization_members (
    organization_id TEXT NOT NULL,

    user_id TEXT NOT NULL,

    role TEXT NOT NULL,

    status TEXT NOT NULL DEFAULT 'active',

    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT organization_members_pk
        PRIMARY KEY (organization_id, user_id),

    CONSTRAINT organization_members_organization_fk
        FOREIGN KEY (organization_id)
        REFERENCES organizations(id)
        ON DELETE CASCADE,

    CONSTRAINT organization_members_user_id_not_empty
        CHECK (LENGTH(BTRIM(user_id)) > 0),

    CONSTRAINT organization_members_owner_active_check
        CHECK (role <> 'owner' OR status = 'active'),

    CONSTRAINT organization_members_role_check
        CHECK (
            role IN (
                'owner',
                'admin',
                'operator',
                'viewer'
            )
        ),

    CONSTRAINT organization_members_status_check
        CHECK (status IN ('active', 'suspended'))
);

-- Cada organização pode ter no máximo um proprietário.
CREATE UNIQUE INDEX organization_members_single_owner_idx
    ON organization_members (organization_id)
    WHERE role = 'owner';

-- Facilita encontrar as organizações das quais um usuário participa.
CREATE INDEX organization_members_user_organization_idx
    ON organization_members (user_id, organization_id);

-- Facilita consultar membros ativos de uma organização.
CREATE INDEX organization_members_active_idx
    ON organization_members (organization_id, role)
    WHERE status = 'active';
