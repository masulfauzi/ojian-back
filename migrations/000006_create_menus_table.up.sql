CREATE TABLE menus (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id  uuid REFERENCES menus(id) ON DELETE RESTRICT,
    code       varchar(50)  NOT NULL UNIQUE,     -- kunci tetap, dipakai backend dan frontend
    name       varchar(100) NOT NULL,            -- label yang tampil di sidebar
    type       varchar(10)  NOT NULL DEFAULT 'page',
    path       varchar(255),                     -- route frontend, NULL untuk grup
    icon       varchar(50),                      -- contoh: 'pi pi-users'
    sort_order integer      NOT NULL DEFAULT 0,
    is_active  boolean      NOT NULL DEFAULT true,
    is_system  boolean      NOT NULL DEFAULT false,
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT menus_code_format CHECK (code ~ '^[a-z][a-z0-9_.-]{1,49}$'),
    CONSTRAINT menus_type_check CHECK (type IN ('group','page')),
    CONSTRAINT menus_path_check CHECK (
        (type = 'group' AND path IS NULL) OR (type = 'page' AND path IS NOT NULL)
    ),
    CONSTRAINT menus_no_self_parent CHECK (parent_id IS NULL OR parent_id <> id)
);

CREATE INDEX ix_menus_parent ON menus (parent_id, sort_order);

CREATE TRIGGER trg_menus_updated_at BEFORE UPDATE ON menus
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
