-- Administrasi: struktur kurikulum, pembagian tugas mengajar, tugas tambahan (rencana SaaS §4).

-- Pengaturan Administrasi per sekolah (dibuat lazy oleh service). Ambang beban mengajar dan data
-- penandatangan SK diatur sekolah, tidak dikodekan dari regulasi.
CREATE TABLE admin_settings (
    school_id        uuid PRIMARY KEY REFERENCES schools(id) ON DELETE CASCADE,
    min_weekly_hours smallint     NOT NULL DEFAULT 24,   -- di bawah ini: kurang (syarat sertifikasi)
    max_weekly_hours smallint     NOT NULL DEFAULT 40,   -- di atas ini: berlebih
    principal_name   varchar(150),
    principal_nip    varchar(30),
    sk_city          varchar(100),                       -- kota penetapan SK
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT as_min_check CHECK (min_weekly_hours BETWEEN 0 AND 80),
    CONSTRAINT as_max_check CHECK (max_weekly_hours BETWEEN min_weekly_hours AND 80)
);

CREATE TRIGGER trg_admin_settings_updated_at BEFORE UPDATE ON admin_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Struktur kurikulum: alokasi JP per minggu per mapel per tingkat pada satu tahun pelajaran.
-- Kelas belum punya kolom jurusan, sehingga alokasi per tingkat saja.
CREATE TABLE curriculum_allocations (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    grade_level      smallint    NOT NULL,
    subject_id       uuid        NOT NULL,
    hours_per_week   smallint    NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ca_grade_check CHECK (grade_level BETWEEN 1 AND 13),
    CONSTRAINT ca_hours_check CHECK (hours_per_week BETWEEN 1 AND 40),
    CONSTRAINT ux_ca_year_grade_subject UNIQUE (academic_year_id, grade_level, subject_id),
    CONSTRAINT fk_ca_year FOREIGN KEY (academic_year_id, school_id)
        REFERENCES academic_years (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ca_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ca_school_year ON curriculum_allocations (school_id, academic_year_id, grade_level);

CREATE TRIGGER trg_curriculum_allocations_updated_at BEFORE UPDATE ON curriculum_allocations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Pembagian tugas mengajar per semester: guru × kelas × mapel × JP/minggu.
CREATE TABLE teaching_assignments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    semester_id      uuid        NOT NULL,
    teacher_id       uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    subject_id       uuid        NOT NULL,
    hours_per_week   smallint    NOT NULL,
    role             varchar(10) NOT NULL DEFAULT 'main',   -- main | team (team teaching)
    notes            text,
    created_by       uuid        NOT NULL,
    updated_by       uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ta_hours_check CHECK (hours_per_week BETWEEN 1 AND 40),
    CONSTRAINT ta_role_check CHECK (role IN ('main', 'team')),
    CONSTRAINT ta_notes_check CHECK (notes IS NULL OR length(notes) <= 500),
    CONSTRAINT ux_ta_assignment UNIQUE (semester_id, teacher_id, class_id, subject_id),
    CONSTRAINT ux_ta_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_ta_semester_school FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ta_semester_year FOREIGN KEY (semester_id, academic_year_id)
        REFERENCES semesters (id, academic_year_id) ON DELETE RESTRICT,
    -- kelas harus satu sekolah dan satu tahun pelajaran dengan semester
    CONSTRAINT fk_ta_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ta_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ta_teacher FOREIGN KEY (teacher_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ta_created_by FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ta_updated_by FOREIGN KEY (updated_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

-- paling banyak satu guru utama per mapel-kelas dalam satu semester; sisanya team teaching
CREATE UNIQUE INDEX ux_ta_main ON teaching_assignments (semester_id, class_id, subject_id) WHERE role = 'main';
CREATE INDEX ix_ta_teacher ON teaching_assignments (semester_id, teacher_id);
CREATE INDEX ix_ta_school  ON teaching_assignments (school_id, semester_id);

CREATE TRIGGER trg_teaching_assignments_updated_at BEFORE UPDATE ON teaching_assignments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Preset tugas tambahan per sekolah (mis. Wali Kelas = 2 JP). Ekuivalensi ditentukan sekolah.
CREATE TABLE duty_types (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id                uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    name                     varchar(100) NOT NULL,
    default_equivalent_hours numeric(4,1) NOT NULL DEFAULT 0,
    is_active                boolean      NOT NULL DEFAULT true,
    created_at               timestamptz  NOT NULL DEFAULT now(),
    updated_at               timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT dt_name_check CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    CONSTRAINT dt_hours_check CHECK (default_equivalent_hours BETWEEN 0 AND 40),
    CONSTRAINT ux_dt_id_school UNIQUE (id, school_id)
);

CREATE UNIQUE INDEX ux_dt_name ON duty_types (school_id, lower(name));

CREATE TRIGGER trg_duty_types_updated_at BEFORE UPDATE ON duty_types
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Tugas tambahan guru per semester dengan ekuivalensi JP.
CREATE TABLE additional_duties (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid         NOT NULL,
    semester_id      uuid         NOT NULL,
    teacher_id       uuid         NOT NULL,
    duty_type_id     uuid,                                -- preset asal (opsional)
    name             varchar(100) NOT NULL,
    equivalent_hours numeric(4,1) NOT NULL,
    notes            text,
    created_by       uuid         NOT NULL,
    updated_by       uuid,
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ad_name_check CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    CONSTRAINT ad_hours_check CHECK (equivalent_hours BETWEEN 0 AND 40),
    CONSTRAINT ad_notes_check CHECK (notes IS NULL OR length(notes) <= 500),
    CONSTRAINT fk_ad_semester FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ad_teacher FOREIGN KEY (teacher_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ad_duty_type FOREIGN KEY (duty_type_id, school_id)
        REFERENCES duty_types (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ad_created_by FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ad_updated_by FOREIGN KEY (updated_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

-- satu guru tidak memegang tugas bernama sama dua kali dalam satu semester
CREATE UNIQUE INDEX ux_ad_teacher_name ON additional_duties (semester_id, teacher_id, lower(name));
CREATE INDEX ix_ad_school ON additional_duties (school_id, semester_id);

CREATE TRIGGER trg_additional_duties_updated_at BEFORE UPDATE ON additional_duties
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
