-- Kelas target jadwal; kelas dan jadwal harus berada pada sekolah dan tahun pelajaran yang sama.
CREATE TABLE exam_schedule_classes (
    schedule_id      uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (schedule_id, class_id),
    CONSTRAINT fk_esc_schedule FOREIGN KEY (schedule_id, school_id, academic_year_id)
        REFERENCES exam_schedules (id, school_id, academic_year_id) ON DELETE CASCADE,
    CONSTRAINT fk_esc_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT
);

CREATE INDEX ix_esc_class ON exam_schedule_classes (class_id);
