DROP TRIGGER IF EXISTS trg_exams_status_guard ON exams;
DROP TRIGGER IF EXISTS trg_exam_questions_guard ON exam_questions;
DROP TABLE IF EXISTS exam_questions;
DROP FUNCTION IF EXISTS guard_exams_status();
DROP FUNCTION IF EXISTS guard_exam_questions();
