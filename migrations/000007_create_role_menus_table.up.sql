-- Baris yang tidak ada berarti tidak punya akses.
CREATE TABLE role_menus (
    role_id    uuid        NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    menu_id    uuid        NOT NULL REFERENCES menus(id) ON DELETE CASCADE,
    can_view   boolean     NOT NULL DEFAULT true,
    can_create boolean     NOT NULL DEFAULT false,
    can_update boolean     NOT NULL DEFAULT false,
    can_delete boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role_id, menu_id),
    -- tidak boleh bisa membuat/mengubah/menghapus tanpa bisa melihat
    CONSTRAINT role_menus_view_required CHECK (can_view OR NOT (can_create OR can_update OR can_delete))
);

CREATE INDEX ix_role_menus_menu ON role_menus (menu_id);

CREATE TRIGGER trg_role_menus_updated_at BEFORE UPDATE ON role_menus
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
