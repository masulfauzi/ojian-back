-- Identitas dan metadata soal. Isi soal ada di question_versions.
CREATE TABLE questions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id          uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    type_code          varchar(30)  NOT NULL REFERENCES question_types(code),
    subject_id         uuid         NOT NULL,
    created_by         uuid         NOT NULL,
    status             varchar(10)  NOT NULL DEFAULT 'draft',
    visibility         varchar(10)  NOT NULL DEFAULT 'private',
    grade_level        smallint,                       -- tingkat kelas sasaran
    difficulty         smallint,                       -- 1 mudah, 2 sedang, 3 sulit
    cognitive_level    varchar(10),                    -- contoh: C1..C6 atau L1..L3
    topic              varchar(200),                   -- materi atau tujuan pembelajaran
    tags               text[]       NOT NULL DEFAULT '{}',
    search_text        text         NOT NULL DEFAULT '',   -- teks polos soal untuk pencarian, diisi service
    current_version_id uuid,                           -- versi aktif, diisi setelah versi 1 dibuat
    copied_from_id     uuid REFERENCES questions(id) ON DELETE SET NULL,
    created_at         timestamptz  NOT NULL DEFAULT now(),
    updated_at         timestamptz  NOT NULL DEFAULT now(),
    deleted_at         timestamptz,
    CONSTRAINT questions_status_check CHECK (status IN ('draft', 'active', 'archived')),
    CONSTRAINT questions_visibility_check CHECK (visibility IN ('private', 'school')),
    CONSTRAINT questions_grade_check CHECK (grade_level IS NULL OR grade_level BETWEEN 1 AND 13),
    CONSTRAINT questions_difficulty_check CHECK (difficulty IS NULL OR difficulty BETWEEN 1 AND 3),
    CONSTRAINT ux_questions_scope UNIQUE (id, school_id, type_code),   -- target FK gabungan
    CONSTRAINT fk_questions_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_questions_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_questions_list ON questions (school_id, subject_id, status) WHERE deleted_at IS NULL;
CREATE INDEX ix_questions_creator ON questions (school_id, created_by) WHERE deleted_at IS NULL;
CREATE INDEX ix_questions_tags ON questions USING gin (tags);
CREATE INDEX ix_questions_search ON questions USING gin (to_tsvector('simple', search_text));

CREATE TRIGGER trg_questions_updated_at BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
