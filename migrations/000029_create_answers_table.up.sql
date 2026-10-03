-- Jawaban siswa: satu baris per (percobaan, soal), dibuat saat pengerjaan dimulai sehingga autosave
-- selalu berupa UPDATE. Kolom yang sering berubah sengaja tidak diberi index (HOT update).
CREATE TABLE answers (
    attempt_id        uuid         NOT NULL,
    exam_question_id  uuid         NOT NULL,
    school_id         uuid         NOT NULL,
    position          smallint     NOT NULL,                -- urutan soal untuk siswa ini
    shuffle_seed      integer      NOT NULL,                -- seed pengacakan opsi, konsisten saat dimuat ulang
    max_score         numeric(7,2) NOT NULL,                -- bobot soal saat percobaan dimulai
    answer            jsonb,                                -- jawaban siswa; NULL = belum dijawab
    is_flagged        boolean      NOT NULL DEFAULT false,  -- ditandai ragu-ragu
    answered_at       timestamptz,
    grading_status    varchar(15)  NOT NULL DEFAULT 'pending',
    auto_score        numeric(7,2),
    manual_score      numeric(7,2),
    final_score       numeric(7,2) GENERATED ALWAYS AS (COALESCE(manual_score, auto_score)) STORED,
    grading_detail    jsonb,                                -- rincian penilaian per elemen atau rubrik
    graded_version_id uuid REFERENCES question_versions(id),-- versi soal yang dipakai untuk menilai
    graded_by         uuid REFERENCES users(id),
    graded_at         timestamptz,
    feedback          text,
    created_at        timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (attempt_id, exam_question_id),
    CONSTRAINT answers_status_check CHECK (grading_status IN ('pending', 'auto_graded', 'needs_review', 'graded')),
    CONSTRAINT answers_max_check CHECK (max_score >= 0),
    CONSTRAINT answers_manual_check CHECK (manual_score IS NULL OR manual_score BETWEEN 0 AND max_score),
    CONSTRAINT answers_auto_check CHECK (auto_score IS NULL OR auto_score <= max_score),
    CONSTRAINT fk_answers_attempt FOREIGN KEY (attempt_id, school_id)
        REFERENCES exam_attempts (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_answers_exam_question FOREIGN KEY (exam_question_id, school_id)
        REFERENCES exam_questions (id, school_id) ON DELETE RESTRICT
) WITH (fillfactor = 80);

CREATE INDEX ix_answers_question ON answers (exam_question_id);
CREATE INDEX ix_answers_review ON answers (exam_question_id) WHERE grading_status = 'needs_review';
