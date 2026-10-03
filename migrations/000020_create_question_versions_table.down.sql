ALTER TABLE questions DROP CONSTRAINT IF EXISTS fk_questions_current_version;
DROP TRIGGER IF EXISTS trg_question_versions_lock_delete ON question_versions;
DROP TRIGGER IF EXISTS trg_question_versions_lock ON question_versions;
DROP TRIGGER IF EXISTS trg_question_versions_updated_at ON question_versions;
DROP TABLE IF EXISTS question_versions;
DROP FUNCTION IF EXISTS prevent_locked_version_delete();
DROP FUNCTION IF EXISTS prevent_locked_version_change();
