DROP TRIGGER IF EXISTS trg_exam_schedules_guard ON exam_schedules;
DROP TRIGGER IF EXISTS trg_exam_schedules_updated_at ON exam_schedules;
DROP TABLE IF EXISTS exam_schedules;
DROP FUNCTION IF EXISTS guard_exam_schedules();
