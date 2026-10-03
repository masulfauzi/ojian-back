-- Peserta jadwal: dibentuk dari kelas target saat jadwal dipublikasikan, bisa ditambah manual.
CREATE TABLE exam_participants (
    schedule_id        uuid        NOT NULL,
    student_id         uuid        NOT NULL,
    school_id          uuid        NOT NULL,
    class_id           uuid,                              -- kelas siswa saat dijadwalkan (untuk laporan)
    source             varchar(10) NOT NULL DEFAULT 'class',
    status             varchar(10) NOT NULL DEFAULT 'eligible',
    extra_time_minutes smallint    NOT NULL DEFAULT 0,    -- tambahan waktu untuk siswa ini
    extra_attempts     smallint    NOT NULL DEFAULT 0,    -- tambahan kesempatan untuk siswa ini
    note               text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (schedule_id, student_id),
    CONSTRAINT ep_source_check CHECK (source IN ('class', 'manual')),
    CONSTRAINT ep_status_check CHECK (status IN ('eligible', 'excluded')),
    CONSTRAINT ep_extra_time_check CHECK (extra_time_minutes BETWEEN 0 AND 600),
    CONSTRAINT ep_extra_attempts_check CHECK (extra_attempts BETWEEN 0 AND 10),
    CONSTRAINT fk_ep_schedule FOREIGN KEY (schedule_id, school_id)
        REFERENCES exam_schedules (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_ep_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ep_class FOREIGN KEY (class_id, school_id)
        REFERENCES classes (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ep_student ON exam_participants (student_id, schedule_id);

CREATE TRIGGER trg_exam_participants_updated_at BEFORE UPDATE ON exam_participants
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
