-- Jadwal mengajar per semester, dihasilkan dari pola jurnal atau dibuat manual.
CREATE TABLE teaching_schedules (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    semester_id      uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    teacher_id       uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    subject_id       uuid        NOT NULL,
    day_of_week      smallint    NOT NULL,                      -- 1 Senin ... 7 Minggu (ISO)
    period_from      smallint    NOT NULL,
    period_to        smallint    NOT NULL,
    source           varchar(10) NOT NULL DEFAULT 'generated',  -- generated | manual
    is_locked        boolean     NOT NULL DEFAULT false,        -- tidak ditimpa saat generate ulang
    occurrences      integer,                                   -- berapa tanggal berbeda pola ini muncul di jurnal
    first_date       date,
    last_date        date,
    generated_at     timestamptz,
    created_by       uuid        NOT NULL,
    updated_by       uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ts_day_check CHECK (day_of_week BETWEEN 1 AND 7),
    CONSTRAINT ts_period_check CHECK (period_from >= 1 AND period_to >= period_from AND period_to <= 20),
    CONSTRAINT ts_source_check CHECK (source IN ('generated', 'manual')),
    CONSTRAINT ts_generated_check CHECK (
        source <> 'generated'
        OR (occurrences IS NOT NULL AND occurrences >= 1
            AND first_date IS NOT NULL AND last_date IS NOT NULL AND generated_at IS NOT NULL)
    ),
    CONSTRAINT ts_dates_check CHECK (first_date IS NULL OR last_date IS NULL OR last_date >= first_date),
    CONSTRAINT fk_ts_semester_school FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_semester_year FOREIGN KEY (semester_id, academic_year_id)
        REFERENCES semesters (id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_teacher FOREIGN KEY (teacher_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_created_by FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ts_updated_by FOREIGN KEY (updated_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    -- satu guru tidak boleh punya dua jadwal beririsan pada hari yang sama dalam satu semester
    CONSTRAINT ex_ts_teacher_no_overlap EXCLUDE USING gist (
        teacher_id WITH =,
        semester_id WITH =,
        day_of_week WITH =,
        int4range(period_from, period_to, '[]') WITH &&
    )
);

CREATE INDEX ix_ts_teacher ON teaching_schedules (semester_id, teacher_id);
CREATE INDEX ix_ts_class   ON teaching_schedules (class_id, semester_id, day_of_week);

CREATE TRIGGER trg_teaching_schedules_updated_at BEFORE UPDATE ON teaching_schedules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
