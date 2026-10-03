-- Data kesiswaan, satu-satu dengan users (akun login). Nama siswa tetap di users.name.
-- NISN wajib dan sama dengan users.username (siswa login dengan NISN, unik global).
CREATE TABLE students (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id         uuid        NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    user_id           uuid        NOT NULL,
    nis               varchar(20) NOT NULL,           -- Nomor Induk Siswa (lingkup sekolah)
    nisn              varchar(10) NOT NULL,           -- Nomor Induk Siswa Nasional (= users.username)
    gender            char(1),                        -- 'L' atau 'P'
    birth_place       varchar(100),
    birth_date        date,
    admission_date    date,                           -- tanggal diterima
    status            varchar(15) NOT NULL DEFAULT 'active',
    status_changed_at timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    deleted_at        timestamptz,
    CONSTRAINT students_nis_format CHECK (nis ~ '^[A-Za-z0-9._-]{1,20}$'),
    CONSTRAINT students_nisn_format CHECK (nisn ~ '^[0-9]{10}$'),
    CONSTRAINT students_gender_check CHECK (gender IS NULL OR gender IN ('L', 'P')),
    CONSTRAINT students_status_check CHECK (status IN ('active', 'graduated', 'transferred', 'dropped_out')),
    CONSTRAINT ux_students_id_school UNIQUE (id, school_id),         -- target FK gabungan
    -- FK gabungan: akun harus milik sekolah yang sama (akun platform otomatis ditolak)
    CONSTRAINT fk_students_user FOREIGN KEY (user_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX ux_students_user ON students (user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_students_nis  ON students (school_id, nis) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_students_nisn ON students (school_id, nisn) WHERE deleted_at IS NULL;
CREATE INDEX ix_students_school_status ON students (school_id, status) WHERE deleted_at IS NULL;

CREATE TRIGGER trg_students_updated_at BEFORE UPDATE ON students
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
