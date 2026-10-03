CREATE TABLE users (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id            uuid REFERENCES schools(id) ON DELETE RESTRICT,   -- NULL = pengguna level platform
    name                 varchar(150) NOT NULL,
    username             varchar(50)  NOT NULL,          -- unik global: NISN untuk siswa, NIP atau nama login lain
    email                varchar(255),                   -- opsional (siswa mungkin tidak punya)
    password_hash        varchar(255) NOT NULL,
    phone                varchar(30),
    avatar_url           text,
    is_active            boolean      NOT NULL DEFAULT true,
    must_change_password boolean      NOT NULL DEFAULT false,   -- true untuk akun yang dibuat admin
    last_login_at        timestamptz,
    created_at           timestamptz  NOT NULL DEFAULT now(),
    updated_at           timestamptz  NOT NULL DEFAULT now(),
    deleted_at           timestamptz,
    CONSTRAINT users_username_format CHECK (username ~ '^[A-Za-z0-9._-]{3,50}$'),
    CONSTRAINT users_email_lowercase CHECK (email IS NULL OR email = lower(email)),
    -- target foreign key gabungan (students, classes) agar data tetap dalam satu sekolah
    CONSTRAINT ux_users_id_school UNIQUE (id, school_id)
);

-- email unik secara global (untuk yang terisi dan belum dihapus)
CREATE UNIQUE INDEX ux_users_email ON users (email)
    WHERE email IS NOT NULL AND deleted_at IS NULL;

-- username unik global untuk semua sekolah (siswa memakai NISN)
CREATE UNIQUE INDEX ux_users_username ON users (lower(username))
    WHERE deleted_at IS NULL;

CREATE INDEX ix_users_school ON users (school_id) WHERE deleted_at IS NULL;

CREATE TRIGGER trg_users_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
