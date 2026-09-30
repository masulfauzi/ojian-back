CREATE TABLE user_roles (
    user_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id    uuid        NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    is_default boolean     NOT NULL DEFAULT false,   -- role awal saat login
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX ix_user_roles_role ON user_roles (role_id);

-- paling banyak satu role default per user
CREATE UNIQUE INDEX ux_user_roles_default ON user_roles (user_id) WHERE is_default;
