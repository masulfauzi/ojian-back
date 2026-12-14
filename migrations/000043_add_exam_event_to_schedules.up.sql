-- Semua jadwal ujian wajib berada di dalam event (rencana SaaS §3.4). Jenis ujian diwarisi dari
-- event; kategori jadwal tinggal main | makeup (susulan) | remedial. Susulan dan remedial berada di
-- event induknya dan tidak ditagih lagi.
ALTER TABLE exam_schedules ADD COLUMN exam_event_id uuid;

-- Jadwal yang sudah ada dipindahkan ke satu event "legacy" per (sekolah, semester). Rentang
-- tanggal mencakup semua jadwalnya (batas 31 hari tidak berlaku untuk legacy); status closed bila
-- jadwal terakhir sudah lewat menurut zona waktu sekolah. Jenis event diambil dari kategori lama
-- bila seragam (midterm/final/school_exam), selain itu 'other'.
INSERT INTO exam_events (school_id, academic_year_id, semester_id, name, category, starts_on, ends_on,
                         status, is_legacy, activated_at, closed_at, created_by)
SELECT g.school_id, g.academic_year_id, g.semester_id,
       'Ujian sebelum event (' || g.year_name || ' semester ' || g.term || ')',
       g.category, g.starts_on, g.ends_on,
       CASE WHEN g.ends_on < g.today THEN 'closed' ELSE 'active' END,
       true, now(),
       CASE WHEN g.ends_on < g.today THEN now() END,
       g.created_by
FROM (
    SELECT es.school_id, es.academic_year_id, es.semester_id, ay.name AS year_name, sm.term,
           min((es.starts_at AT TIME ZONE sc.timezone)::date) AS starts_on,
           max((es.ends_at AT TIME ZONE sc.timezone)::date)   AS ends_on,
           (now() AT TIME ZONE sc.timezone)::date             AS today,
           (array_agg(es.created_by ORDER BY es.created_at))[1] AS created_by,
           CASE WHEN count(DISTINCT es.category) FILTER (WHERE es.category <> 'remedial') = 1
                 AND min(es.category) FILTER (WHERE es.category <> 'remedial') IN ('midterm', 'final', 'school_exam')
                THEN min(es.category) FILTER (WHERE es.category <> 'remedial')
                ELSE 'other' END AS category
    FROM exam_schedules es
    JOIN schools sc        ON sc.id = es.school_id
    JOIN semesters sm      ON sm.id = es.semester_id
    JOIN academic_years ay ON ay.id = es.academic_year_id
    GROUP BY es.school_id, es.academic_year_id, es.semester_id, ay.name, sm.term, sc.timezone
) g;

-- Perubahan data lama tidak boleh menggeser updated_at maupun memicu penjaga jadwal.
ALTER TABLE exam_schedules DISABLE TRIGGER trg_exam_schedules_updated_at;
ALTER TABLE exam_schedules DISABLE TRIGGER trg_exam_schedules_guard;

UPDATE exam_schedules es
SET exam_event_id = ev.id
FROM exam_events ev
WHERE ev.is_legacy AND ev.school_id = es.school_id AND ev.semester_id = es.semester_id;

ALTER TABLE exam_schedules DROP CONSTRAINT es_category_check;
UPDATE exam_schedules SET category = CASE WHEN category = 'remedial' THEN 'remedial' ELSE 'main' END;

ALTER TABLE exam_schedules ENABLE TRIGGER trg_exam_schedules_updated_at;
ALTER TABLE exam_schedules ENABLE TRIGGER trg_exam_schedules_guard;

-- Kelas sasaran dan peserta event legacy diambil dari jadwal lama (peserta lama tidak ditagih).
INSERT INTO exam_event_classes (event_id, class_id, school_id, academic_year_id)
SELECT DISTINCT es.exam_event_id, esc.class_id, esc.school_id, esc.academic_year_id
FROM exam_schedule_classes esc
JOIN exam_schedules es ON es.id = esc.schedule_id;

INSERT INTO exam_event_students (event_id, student_id, school_id, class_id, source)
SELECT DISTINCT ON (es.exam_event_id, p.student_id) es.exam_event_id, p.student_id, p.school_id, p.class_id, 'legacy'
FROM exam_participants p
JOIN exam_schedules es ON es.id = p.schedule_id
ORDER BY es.exam_event_id, p.student_id, p.created_at;

UPDATE exam_events ev
SET paid_participants = (SELECT count(*) FROM exam_event_students s WHERE s.event_id = ev.id)
WHERE ev.is_legacy;

ALTER TABLE exam_schedules
    ALTER COLUMN exam_event_id SET NOT NULL,
    ALTER COLUMN category SET DEFAULT 'main',
    ADD CONSTRAINT es_category_check CHECK (category IN ('main', 'makeup', 'remedial')),
    -- semester jadwal = semester event (sekaligus memastikan sekolah yang sama)
    ADD CONSTRAINT fk_es_event FOREIGN KEY (exam_event_id, school_id, semester_id)
        REFERENCES exam_events (id, school_id, semester_id) ON DELETE RESTRICT;

CREATE INDEX ix_es_event ON exam_schedules (exam_event_id, status);

-- Penjaga jadwal terhadap event: membuat, memindah event, menggeser waktu, atau mempublikasikan
-- jadwal hanya pada event aktif dan di dalam rentang tanggal event (zona waktu sekolah).
-- Membatalkan jadwal selalu boleh; perubahan lain (hasil, token) tetap boleh setelah event ditutup.
CREATE OR REPLACE FUNCTION guard_exam_schedules_event() RETURNS trigger AS $$
DECLARE
    v_status    varchar(20);
    v_starts_on date;
    v_ends_on   date;
    v_tz        varchar(40);
BEGIN
    IF NEW.status = 'cancelled' THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE'
       AND NEW.exam_event_id = OLD.exam_event_id
       AND NEW.starts_at = OLD.starts_at
       AND NEW.ends_at = OLD.ends_at
       AND NEW.status = OLD.status THEN
        RETURN NEW;
    END IF;

    SELECT ev.status, ev.starts_on, ev.ends_on, sc.timezone
    INTO v_status, v_starts_on, v_ends_on, v_tz
    FROM exam_events ev
    JOIN schools sc ON sc.id = ev.school_id
    WHERE ev.id = NEW.exam_event_id;

    IF v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'Jadwal ujian hanya dapat dibuat, diubah waktunya, atau dipublikasikan pada event yang aktif'
            USING ERRCODE = 'EX001';
    END IF;
    IF NEW.starts_at < v_starts_on::timestamp AT TIME ZONE v_tz
       OR NEW.ends_at > (v_ends_on + 1)::timestamp AT TIME ZONE v_tz THEN
        RAISE EXCEPTION 'Waktu jadwal harus berada dalam rentang tanggal event (% s.d. %)', v_starts_on, v_ends_on
            USING ERRCODE = 'EX001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_schedules_event_guard
    BEFORE INSERT OR UPDATE ON exam_schedules
    FOR EACH ROW EXECUTE FUNCTION guard_exam_schedules_event();

-- Kelas target jadwal harus termasuk kelas sasaran event.
CREATE OR REPLACE FUNCTION guard_exam_schedule_classes_event() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM exam_schedules es
        JOIN exam_event_classes eec ON eec.event_id = es.exam_event_id AND eec.class_id = NEW.class_id
        WHERE es.id = NEW.schedule_id
    ) THEN
        RAISE EXCEPTION 'Kelas bukan kelas sasaran event ujian' USING ERRCODE = 'EX001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_schedule_classes_event_guard
    BEFORE INSERT OR UPDATE ON exam_schedule_classes
    FOR EACH ROW EXECUTE FUNCTION guard_exam_schedule_classes_event();

-- Peserta jadwal harus termasuk peserta event yang sudah ditagih (exam_event_students).
CREATE OR REPLACE FUNCTION guard_exam_participants_event() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM exam_schedules es
        JOIN exam_event_students ees ON ees.event_id = es.exam_event_id AND ees.student_id = NEW.student_id
        WHERE es.id = NEW.schedule_id
    ) THEN
        RAISE EXCEPTION 'Siswa belum terdaftar sebagai peserta event ujian; tambahkan peserta ke event terlebih dahulu'
            USING ERRCODE = 'EX001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_participants_event_guard
    BEFORE INSERT OR UPDATE OF student_id, schedule_id ON exam_participants
    FOR EACH ROW EXECUTE FUNCTION guard_exam_participants_event();
