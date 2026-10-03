CREATE TABLE classes (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    name             varchar(50) NOT NULL,            -- bebas, ditentukan sekolah
    grade_level      smallint    NOT NULL,            -- tingkat baku: 10, 11, 12
    homeroom_user_id uuid,                            -- wali kelas (opsional)
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT classes_grade_check CHECK (grade_level BETWEEN 1 AND 13),
    CONSTRAINT ux_classes_scope UNIQUE (id, school_id, academic_year_id),   -- target FK gabungan
    CONSTRAINT ux_classes_id_school UNIQUE (id, school_id),                 -- target FK peserta ujian
    CONSTRAINT fk_classes_year FOREIGN KEY (academic_year_id, school_id)
        REFERENCES academic_years (id, school_id) ON DELETE RESTRICT,
    -- wali kelas harus user dari sekolah yang sama (dilewati bila NULL)
    CONSTRAINT fk_classes_homeroom FOREIGN KEY (homeroom_user_id, school_id)
        REFERENCES users (id, school_id)
);

-- nama kelas unik per sekolah per tahun pelajaran (tanpa membedakan huruf besar/kecil)
CREATE UNIQUE INDEX ux_classes_name ON classes (school_id, academic_year_id, lower(name));
CREATE INDEX ix_classes_year ON classes (academic_year_id, grade_level);

CREATE TRIGGER trg_classes_updated_at BEFORE UPDATE ON classes
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
