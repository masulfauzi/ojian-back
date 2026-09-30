CREATE TABLE roles (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id   uuid REFERENCES schools(id) ON DELETE RESTRICT,   -- NULL = role sistem
    code        varchar(50)  NOT NULL,
    name        varchar(100) NOT NULL,
    description text,
    is_system   boolean      NOT NULL DEFAULT false,
    is_active   boolean      NOT NULL DEFAULT true,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT roles_code_format CHECK (code ~ '^[a-z][a-z0-9_]{1,49}$'),
    CONSTRAINT roles_system_scope CHECK (NOT is_system OR school_id IS NULL)
);

-- kode unik dalam lingkupnya masing-masing
CREATE UNIQUE INDEX ux_roles_code_system ON roles (code) WHERE school_id IS NULL;
CREATE UNIQUE INDEX ux_roles_code_school ON roles (school_id, code) WHERE school_id IS NOT NULL;

CREATE TRIGGER trg_roles_updated_at BEFORE UPDATE ON roles
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
