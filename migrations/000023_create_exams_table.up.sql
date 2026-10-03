-- Paket ujian: kumpulan soal (versi terkunci) yang bisa dijadwalkan berkali-kali.
CREATE TABLE exams (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id      uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    subject_id     uuid         NOT NULL,
    title          varchar(200) NOT NULL,
    description    text,                                   -- petunjuk pengerjaan untuk siswa (HTML)
    grade_level    smallint,
    sections       jsonb        NOT NULL DEFAULT '[]',     -- judul dan petunjuk tiap bagian
    status         varchar(10)  NOT NULL DEFAULT 'draft',
    question_count smallint     NOT NULL DEFAULT 0,        -- diisi trigger saat dipublikasikan
    total_points   numeric(8,2) NOT NULL DEFAULT 0,        -- diisi trigger saat dipublikasikan
    published_at   timestamptz,
    created_by     uuid         NOT NULL,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    CONSTRAINT exams_status_check CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT exams_published_check CHECK (status = 'draft' OR published_at IS NOT NULL),
    CONSTRAINT exams_sections_check CHECK (jsonb_typeof(sections) = 'array'),
    CONSTRAINT exams_grade_check CHECK (grade_level IS NULL OR grade_level BETWEEN 1 AND 13),
    CONSTRAINT ux_exams_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_exams_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_exams_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_exams_list ON exams (school_id, subject_id, status) WHERE deleted_at IS NULL;
CREATE INDEX ix_exams_creator ON exams (school_id, created_by) WHERE deleted_at IS NULL;

CREATE TRIGGER trg_exams_updated_at BEFORE UPDATE ON exams
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
