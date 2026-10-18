-- Jurnal mengajar guru: satu baris per sesi (tanggal, jam ke, kelas, mapel, materi).
CREATE TABLE teaching_journals (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    semester_id      uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    teacher_id       uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    subject_id       uuid        NOT NULL,
    journal_date     date        NOT NULL,                      -- tanggal lokal sekolah
    day_of_week      smallint GENERATED ALWAYS AS ((extract(isodow FROM journal_date))::smallint) STORED,
    period_from      smallint    NOT NULL,                      -- jam ke (awal)
    period_to        smallint    NOT NULL,                      -- jam ke (akhir), inklusif
    topic            text        NOT NULL,                      -- materi yang diajarkan
    notes            text,                                      -- catatan opsional (kendala, tindak lanjut)
    created_by       uuid        NOT NULL,
    updated_by       uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tj_period_check CHECK (period_from >= 1 AND period_to >= period_from AND period_to <= 20),
    CONSTRAINT tj_topic_check CHECK (length(btrim(topic)) BETWEEN 3 AND 2000),
    CONSTRAINT tj_notes_check CHECK (notes IS NULL OR length(notes) <= 2000),
    CONSTRAINT ux_tj_id_school UNIQUE (id, school_id),
    -- semester harus milik sekolah dan tahun pelajaran yang dicatat
    CONSTRAINT fk_tj_semester_school FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_tj_semester_year FOREIGN KEY (semester_id, academic_year_id)
        REFERENCES semesters (id, academic_year_id) ON DELETE RESTRICT,
    -- kelas harus satu sekolah dan satu tahun pelajaran dengan semester
    CONSTRAINT fk_tj_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_tj_subject FOREIGN KEY (subject_id, school_id)
        REFERENCES subjects (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_tj_teacher FOREIGN KEY (teacher_id, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_tj_created_by FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_tj_updated_by FOREIGN KEY (updated_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    -- satu guru tidak boleh punya dua jurnal dengan jam ke beririsan pada tanggal yang sama
    CONSTRAINT ex_tj_teacher_no_overlap EXCLUDE USING gist (
        teacher_id WITH =,
        journal_date WITH =,
        int4range(period_from, period_to, '[]') WITH &&
    )
);

CREATE INDEX ix_tj_teacher ON teaching_journals (teacher_id, semester_id, journal_date DESC);
CREATE INDEX ix_tj_class   ON teaching_journals (class_id, journal_date);
CREATE INDEX ix_tj_school  ON teaching_journals (school_id, semester_id, journal_date);

CREATE TRIGGER trg_teaching_journals_updated_at BEFORE UPDATE ON teaching_journals
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- tanggal jurnal harus berada dalam rentang semesternya
CREATE OR REPLACE FUNCTION guard_teaching_journals_date() RETURNS trigger AS $$
DECLARE
    v_start date;
    v_end   date;
BEGIN
    SELECT start_date, end_date INTO v_start, v_end FROM semesters WHERE id = NEW.semester_id;
    IF NEW.journal_date < v_start OR NEW.journal_date > v_end THEN
        RAISE EXCEPTION 'Tanggal jurnal berada di luar rentang semester' USING ERRCODE = 'JR001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_teaching_journals_date_guard
    BEFORE INSERT OR UPDATE OF journal_date, semester_id ON teaching_journals
    FOR EACH ROW EXECUTE FUNCTION guard_teaching_journals_date();
