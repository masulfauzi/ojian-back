DROP TRIGGER IF EXISTS trg_exam_participants_event_guard ON exam_participants;
DROP FUNCTION IF EXISTS guard_exam_participants_event();
DROP TRIGGER IF EXISTS trg_exam_schedule_classes_event_guard ON exam_schedule_classes;
DROP FUNCTION IF EXISTS guard_exam_schedule_classes_event();
DROP TRIGGER IF EXISTS trg_exam_schedules_event_guard ON exam_schedules;
DROP FUNCTION IF EXISTS guard_exam_schedules_event();

-- Kategori lama dipulihkan dari jenis event (tryout → other); daily/practice tidak dapat dipulihkan.
ALTER TABLE exam_schedules DISABLE TRIGGER trg_exam_schedules_updated_at;
ALTER TABLE exam_schedules DISABLE TRIGGER trg_exam_schedules_guard;

ALTER TABLE exam_schedules DROP CONSTRAINT es_category_check;
UPDATE exam_schedules es
SET category = CASE WHEN es.category = 'remedial' THEN 'remedial'
                    WHEN ev.category = 'tryout' THEN 'other'
                    ELSE ev.category END
FROM exam_events ev
WHERE ev.id = es.exam_event_id;

ALTER TABLE exam_schedules ENABLE TRIGGER trg_exam_schedules_updated_at;
ALTER TABLE exam_schedules ENABLE TRIGGER trg_exam_schedules_guard;

DROP INDEX IF EXISTS ix_es_event;
ALTER TABLE exam_schedules
    DROP CONSTRAINT IF EXISTS fk_es_event,
    DROP COLUMN exam_event_id,
    ALTER COLUMN category SET DEFAULT 'daily',
    ADD CONSTRAINT es_category_check CHECK (category IN
        ('daily', 'midterm', 'final', 'school_exam', 'remedial', 'practice', 'other'));

-- Event legacy dibuat oleh migrasi naik; kelas sasaran dan pesertanya ikut terhapus (cascade).
DELETE FROM exam_events WHERE is_legacy;
