-- gen_random_uuid() bawaan PostgreSQL 13+, tidak perlu ekstensi pgcrypto.
CREATE TABLE IF NOT EXISTS users (
    id            UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name          VARCHAR(150) NOT NULL,
    email         VARCHAR(255) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    role          VARCHAR(20)  NOT NULL,
    is_active     BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at    TIMESTAMPTZ  NULL,
    CONSTRAINT users_role_check CHECK (role IN ('admin', 'teacher', 'student')),
    CONSTRAINT users_email_lowercase_check CHECK (email = LOWER(email))
);

-- Email unik hanya untuk user yang belum dihapus (soft delete).
CREATE UNIQUE INDEX IF NOT EXISTS users_email_active_unique ON users (email) WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS users_role_idx ON users (role);
CREATE INDEX IF NOT EXISTS users_deleted_at_idx ON users (deleted_at);
CREATE INDEX IF NOT EXISTS users_created_at_idx ON users (created_at DESC);
