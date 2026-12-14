DROP TABLE IF EXISTS exam_event_students;
DROP TRIGGER IF EXISTS trg_exam_event_classes_guard ON exam_event_classes;
DROP TABLE IF EXISTS exam_event_classes;
DROP FUNCTION IF EXISTS guard_exam_event_classes();
DROP TRIGGER IF EXISTS trg_exam_events_guard ON exam_events;
DROP TRIGGER IF EXISTS trg_exam_events_updated_at ON exam_events;
DROP TABLE IF EXISTS exam_events;
DROP FUNCTION IF EXISTS guard_exam_events();
