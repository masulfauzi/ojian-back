-- Administrasi: pengumpulan perangkat pembelajaran (rencana SaaS §4.2 butir 6, §4.3).

-- Berkas perangkat pembelajaran disimpan di media_files dengan purpose 'learning_doc'.
ALTER TABLE media_files DROP CONSTRAINT media_files_purpose_check;
ALTER TABLE media_files ADD CONSTRAINT media_files_purpose_check
    CHECK (purpose IN ('question', 'answer', 'selfie', 'leave_proof', 'learning_doc'));

-- Jenis perangkat per sekolah (mis. Modul Ajar, ATP, Prota). scope menentukan satuan kewajiban:
--   subject: satu dokumen per guru × mapel × tingkat (mis. Prota untuk Matematika kelas X)
--   class:   satu dokumen per guru × mapel × kelas
CREATE TABLE learning_doc_types (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id   uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    code        varchar(30)  NOT NULL,
    name        varchar(100) NOT NULL,
    description text,
    scope       varchar(10)  NOT NULL DEFAULT 'subject',
    is_required boolean      NOT NULL DEFAULT true,
    sort_order  smallint     NOT NULL DEFAULT 0,
    is_active   boolean      NOT NULL DEFAULT true,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ldt_code_check CHECK (code ~ '^[A-Za-z0-9_-]{1,30}$'),
    CONSTRAINT ldt_name_check CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    CONSTRAINT ldt_description_check CHECK (description IS NULL OR length(description) <= 1000),
    CONSTRAINT ldt_scope_check CHECK (scope IN ('subject', 'class')),
    CONSTRAINT ux_ldt_id_school UNIQUE (id, school_id)
);

CREATE UNIQUE INDEX ux_ldt_code ON learning_doc_types (school_id, lower(code));

CREATE TRIGGER trg_learning_doc_types_updated_at BEFORE UPDATE ON learning_doc_types
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Pengaturan per semester: batas pengumpulan dan pengecualian. Tanpa baris = mengikuti jenis
-- (wajib bila is_required, tanpa batas waktu); is_active = false = tidak diminta pada semester itu.
CREATE TABLE learning_doc_requirements (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id   uuid        NOT NULL,
    semester_id uuid        NOT NULL,
    doc_type_id uuid        NOT NULL,
    due_date    date,
    is_active   boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ux_ldr_semester_type UNIQUE (semester_id, doc_type_id),
    CONSTRAINT fk_ldr_semester FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ldr_type FOREIGN KEY (doc_type_id, school_id)
        REFERENCES learning_doc_types (id, school_id) ON DELETE CASCADE
);

CREATE INDEX ix_ldr_school ON learning_doc_requirements (school_id, semester_id);

CREATE TRIGGER trg_learning_doc_requirements_updated_at BEFORE UPDATE ON learning_doc_requirements
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Pengumpulan satu kewajiban. Baris dibuat saat guru pertama kali mengunggah; kewajiban tanpa
-- baris berstatus pending. Tepat satu dari grade_level (scope subject) atau class_id (scope class).
CREATE TABLE learning_doc_submissions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id    uuid        NOT NULL,
    semester_id  uuid        NOT NULL,
    doc_type_id  uuid        NOT NULL,
    teacher_id   uuid        NOT NULL,
    subject_id   uuid        NOT NULL,
    grade_level  smallint,
    class_id     uuid,
    status       varchar(10) NOT NULL DEFAULT 'pending',   -- pending | submitted | revision | approved
    version      integer     NOT NULL DEFAULT 0,           -- bertambah setiap kali diajukan
    submitted_at timestamptz,
    reviewer_id  uuid,
    reviewed_at  timestamptz,
    review_note  text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT lds_status_check CHECK (status IN ('pending', 'submitted', 'revision', 'approved')),
    CONSTRAINT lds_target_check CHECK ((grade_level IS NULL) <> (class_id IS NULL)),
    CONSTRAINT lds_grade_check CHECK (grade_level IS NULL OR grade_level BETWEEN 1 AND 13),
    CONSTRAINT lds_version_check CHECK (version >= 0),
    CONSTRAINT lds_note_check CHECK (review_note IS NULL OR length(review_note) <= 2000),
    CONSTRAINT ux_lds_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_lds_semester FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lds_type FOREIGN KEY (doc_type_id, school_id)
        REFERENCES learning_doc_types (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lds_teacher FOREIGN KEY (teacher_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lds_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lds_class FOREIGN KEY (class_id, school_id)
        REFERENCES classes (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lds_reviewer FOREIGN KEY (reviewer_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

-- satu pengumpulan per kewajiban (semester, jenis, guru, mapel, tingkat/kelas)
CREATE UNIQUE INDEX ux_lds_grade ON learning_doc_submissions (semester_id, doc_type_id, teacher_id, subject_id, grade_level)
    WHERE grade_level IS NOT NULL;
CREATE UNIQUE INDEX ux_lds_class ON learning_doc_submissions (semester_id, doc_type_id, teacher_id, subject_id, class_id)
    WHERE class_id IS NOT NULL;
CREATE INDEX ix_lds_queue ON learning_doc_submissions (school_id, semester_id, status);
CREATE INDEX ix_lds_teacher ON learning_doc_submissions (semester_id, teacher_id);

CREATE TRIGGER trg_learning_doc_submissions_updated_at BEFORE UPDATE ON learning_doc_submissions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Berkas sebuah pengumpulan (boleh lebih dari satu).
CREATE TABLE learning_doc_files (
    submission_id uuid        NOT NULL,
    media_id      uuid        NOT NULL,
    school_id     uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (submission_id, media_id),
    CONSTRAINT ux_ldf_media UNIQUE (media_id),
    CONSTRAINT fk_ldf_submission FOREIGN KEY (submission_id, school_id)
        REFERENCES learning_doc_submissions (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_ldf_media FOREIGN KEY (media_id, school_id)
        REFERENCES media_files (id, school_id) ON DELETE RESTRICT
);

-- Riwayat (audit) setiap aksi pada pengumpulan: unggah/hapus berkas, ajukan, terima, revisi, buka ulang.
CREATE TABLE learning_doc_reviews (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id     uuid        NOT NULL,
    submission_id uuid        NOT NULL,
    action        varchar(12) NOT NULL,
    from_status   varchar(10) NOT NULL,
    to_status     varchar(10) NOT NULL,
    version       integer     NOT NULL,
    actor_id      uuid        NOT NULL,
    note          text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ldr_action_check CHECK (action IN ('upload', 'remove', 'submit', 'approve', 'revision', 'reopen')),
    CONSTRAINT ldr_note_check CHECK (note IS NULL OR length(note) <= 2000),
    CONSTRAINT fk_ldrv_submission FOREIGN KEY (submission_id, school_id)
        REFERENCES learning_doc_submissions (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_ldrv_actor FOREIGN KEY (actor_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ldrv_submission ON learning_doc_reviews (submission_id, created_at);
