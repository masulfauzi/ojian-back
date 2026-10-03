-- Pengerjaan: satu baris per percobaan; deadline_at dihitung server (jam server adalah acuan).
CREATE TABLE exam_attempts (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id      uuid         NOT NULL,
    schedule_id    uuid         NOT NULL,
    student_id     uuid         NOT NULL,
    attempt_no     smallint     NOT NULL DEFAULT 1,
    status         varchar(12)  NOT NULL DEFAULT 'in_progress',
    started_at     timestamptz  NOT NULL DEFAULT now(),
    deadline_at    timestamptz  NOT NULL,                 -- dihitung server saat mulai
    submitted_at   timestamptz,
    submit_reason  varchar(10),                           -- manual | timeout | forced
    grading_status varchar(10)  NOT NULL DEFAULT 'pending',
    total_score    numeric(8,2),
    max_score      numeric(8,2) NOT NULL,                 -- total bobot paket saat mulai
    score_percent  numeric(5,2) GENERATED ALWAYS AS (
        CASE WHEN max_score > 0 AND total_score IS NOT NULL
             THEN round(total_score * 100 / max_score, 2) END
    ) STORED,
    ip_address     inet,
    user_agent     varchar(300),
    -- audit pembatalan oleh pengawas (aturan 9)
    voided_by      uuid REFERENCES users(id),
    voided_at      timestamptz,
    void_reason    text,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ea_status_check CHECK (status IN ('in_progress', 'submitted', 'voided')),
    CONSTRAINT ea_reason_check CHECK (submit_reason IS NULL OR submit_reason IN ('manual', 'timeout', 'forced')),
    CONSTRAINT ea_grading_check CHECK (grading_status IN ('pending', 'partial', 'complete')),
    CONSTRAINT ea_attempt_no_check CHECK (attempt_no >= 1),
    CONSTRAINT ea_deadline_check CHECK (deadline_at > started_at),
    CONSTRAINT ea_submitted_check CHECK (
        status <> 'submitted' OR (submitted_at IS NOT NULL AND submit_reason IS NOT NULL)
    ),
    CONSTRAINT ea_voided_check CHECK (status <> 'voided' OR voided_at IS NOT NULL),
    CONSTRAINT ux_ea_id_school UNIQUE (id, school_id),     -- target FK dari answers
    CONSTRAINT ux_ea_attempt UNIQUE (schedule_id, student_id, attempt_no),
    CONSTRAINT fk_ea_schedule FOREIGN KEY (schedule_id, school_id)
        REFERENCES exam_schedules (id, school_id) ON DELETE RESTRICT,
    -- hanya peserta terdaftar yang bisa mengerjakan
    CONSTRAINT fk_ea_participant FOREIGN KEY (schedule_id, student_id)
        REFERENCES exam_participants (schedule_id, student_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ea_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT
);

-- satu siswa hanya boleh punya satu pengerjaan aktif per jadwal
CREATE UNIQUE INDEX ux_ea_active ON exam_attempts (schedule_id, student_id) WHERE status = 'in_progress';

-- untuk worker yang mengumpulkan otomatis pengerjaan yang waktunya habis
CREATE INDEX ix_ea_deadline ON exam_attempts (deadline_at) WHERE status = 'in_progress';

CREATE INDEX ix_ea_schedule ON exam_attempts (schedule_id, status);
CREATE INDEX ix_ea_student ON exam_attempts (student_id, started_at DESC);

CREATE TRIGGER trg_exam_attempts_updated_at BEFORE UPDATE ON exam_attempts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
