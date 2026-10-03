-- Jadwal ujian: satu paket bisa dijadwalkan berkali-kali (utama, susulan, remedial, gelombang).
CREATE TABLE exam_schedules (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id               uuid         NOT NULL,
    exam_id                 uuid         NOT NULL,
    semester_id             uuid         NOT NULL,
    academic_year_id        uuid         NOT NULL,
    title                   varchar(200) NOT NULL,
    category                varchar(15)  NOT NULL DEFAULT 'daily',
    remedial_of_schedule_id uuid,

    -- waktu (disimpan UTC, ditampilkan menurut schools.timezone)
    starts_at               timestamptz  NOT NULL,     -- paling awal siswa boleh mulai
    ends_at                 timestamptz  NOT NULL,     -- batas akhir jadwal
    duration_minutes        smallint     NOT NULL,     -- lama pengerjaan per siswa
    hard_deadline           boolean      NOT NULL DEFAULT true,   -- true: pengerjaan tidak boleh melewati ends_at

    -- pengacakan
    shuffle_questions       boolean      NOT NULL DEFAULT false,
    shuffle_options         boolean      NOT NULL DEFAULT false,

    -- token masuk
    token_enabled           boolean      NOT NULL DEFAULT false,
    token_length            smallint     NOT NULL DEFAULT 6,
    token_rotate_minutes    smallint,                  -- NULL = token tetap, angka = berganti otomatis
    token_secret            bytea,                     -- rahasia penurun token; token itu sendiri tidak disimpan

    -- aturan pengerjaan dan hasil
    max_attempts            smallint     NOT NULL DEFAULT 1,
    score_policy            varchar(10)  NOT NULL DEFAULT 'best',
    passing_score           numeric(5,2),              -- KKM dalam persen
    result_visibility       varchar(15)  NOT NULL DEFAULT 'hidden',
    review_visibility       varchar(15)  NOT NULL DEFAULT 'hidden',
    settings                jsonb        NOT NULL DEFAULT '{}',

    status                  varchar(10)  NOT NULL DEFAULT 'draft',
    published_at            timestamptz,
    results_published_at    timestamptz,               -- diisi saat guru mempublikasikan hasil (mode 'manual')
    created_by              uuid         NOT NULL,
    created_at              timestamptz  NOT NULL DEFAULT now(),
    updated_at              timestamptz  NOT NULL DEFAULT now(),

    CONSTRAINT es_category_check CHECK (category IN
        ('daily', 'midterm', 'final', 'school_exam', 'remedial', 'practice', 'other')),
    CONSTRAINT es_remedial_check CHECK (remedial_of_schedule_id IS NULL OR category = 'remedial'),
    CONSTRAINT es_window_check CHECK (ends_at > starts_at),
    CONSTRAINT es_duration_check CHECK (duration_minutes BETWEEN 1 AND 600),
    CONSTRAINT es_hard_window_check CHECK (
        NOT hard_deadline OR duration_minutes * interval '1 minute' <= ends_at - starts_at
    ),
    CONSTRAINT es_token_check CHECK (token_enabled = (token_secret IS NOT NULL)),
    CONSTRAINT es_token_length_check CHECK (token_length BETWEEN 4 AND 10),
    CONSTRAINT es_token_rotate_check CHECK (
        token_rotate_minutes IS NULL OR (token_enabled AND token_rotate_minutes BETWEEN 1 AND 240)
    ),
    CONSTRAINT es_attempts_check CHECK (max_attempts BETWEEN 1 AND 10),
    CONSTRAINT es_score_policy_check CHECK (score_policy IN ('best', 'latest', 'first')),
    CONSTRAINT es_passing_check CHECK (passing_score IS NULL OR passing_score BETWEEN 0 AND 100),
    CONSTRAINT es_result_visibility_check CHECK (result_visibility IN ('hidden', 'after_submit', 'after_end', 'manual')),
    CONSTRAINT es_review_visibility_check CHECK (review_visibility IN ('hidden', 'after_end', 'manual')),
    CONSTRAINT es_settings_check CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT es_status_check CHECK (status IN ('draft', 'published', 'cancelled')),
    CONSTRAINT es_published_check CHECK (status <> 'published' OR published_at IS NOT NULL),
    CONSTRAINT ux_es_id_school UNIQUE (id, school_id),
    CONSTRAINT ux_es_scope UNIQUE (id, school_id, academic_year_id),
    CONSTRAINT fk_es_exam FOREIGN KEY (exam_id, school_id)
        REFERENCES exams (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_es_semester FOREIGN KEY (semester_id, school_id, academic_year_id)
        REFERENCES semesters (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_es_remedial FOREIGN KEY (remedial_of_schedule_id, school_id)
        REFERENCES exam_schedules (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_es_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_es_school_time ON exam_schedules (school_id, starts_at DESC) WHERE status <> 'cancelled';
CREATE INDEX ix_es_exam ON exam_schedules (exam_id);
CREATE INDEX ix_es_semester ON exam_schedules (semester_id, status);

CREATE TRIGGER trg_exam_schedules_updated_at BEFORE UPDATE ON exam_schedules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Penjaga jadwal: paket harus sudah dipublikasikan, paket tidak diganti setelah publish,
-- dan jadwal tidak kembali ke draft.
CREATE OR REPLACE FUNCTION guard_exam_schedules() RETURNS trigger AS $$
DECLARE
    v_exam_status varchar(10);
    v_check_exam  boolean;
BEGIN
    IF TG_OP = 'INSERT' THEN
        v_check_exam := true;
    ELSE
        v_check_exam := (NEW.exam_id <> OLD.exam_id);

        IF OLD.status <> 'draft' AND NEW.exam_id <> OLD.exam_id THEN
            RAISE EXCEPTION 'Paket pada jadwal yang sudah dipublikasikan tidak dapat diganti'
                USING ERRCODE = 'EX001';
        END IF;
        IF OLD.status <> 'draft' AND NEW.status = 'draft' THEN
            RAISE EXCEPTION 'Jadwal yang sudah dipublikasikan tidak dapat dikembalikan ke draft'
                USING ERRCODE = 'EX001';
        END IF;
    END IF;

    -- jadwal hanya boleh memakai paket yang sudah dipublikasikan
    IF v_check_exam THEN
        SELECT status INTO v_exam_status FROM exams WHERE id = NEW.exam_id;
        IF v_exam_status IS DISTINCT FROM 'published' THEN
            RAISE EXCEPTION 'Jadwal hanya dapat dibuat untuk paket ujian yang sudah dipublikasikan'
                USING ERRCODE = 'EX001';
        END IF;
    END IF;

    IF NEW.status = 'published' AND NEW.published_at IS NULL THEN
        NEW.published_at := now();
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_schedules_guard
    BEFORE INSERT OR UPDATE ON exam_schedules
    FOR EACH ROW EXECUTE FUNCTION guard_exam_schedules();
