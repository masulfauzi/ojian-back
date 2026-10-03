-- Keanggotaan kelas per semester: satu kelas per siswa per semester, riwayat tetap tersimpan.
CREATE TABLE class_students (
    student_id       uuid        NOT NULL,
    semester_id      uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (student_id, semester_id),
    -- siswa, kelas, dan semester dari sekolah yang sama; kelas dan semester pada tahun yang sama
    CONSTRAINT fk_cs_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_cs_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_cs_semester FOREIGN KEY (semester_id, academic_year_id)
        REFERENCES semesters (id, academic_year_id) ON DELETE RESTRICT
);

CREATE INDEX ix_class_students_class ON class_students (class_id, semester_id);

CREATE TRIGGER trg_class_students_updated_at BEFORE UPDATE ON class_students
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
