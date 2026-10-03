-- Daftar jenis soal. Jenis baru diaktifkan bertahap saat grader-nya selesai.
CREATE TABLE question_types (
    code       varchar(30)  PRIMARY KEY,
    name       varchar(100) NOT NULL,
    grading    varchar(10)  NOT NULL,
    is_active  boolean      NOT NULL DEFAULT true,
    sort_order smallint     NOT NULL DEFAULT 0,
    CONSTRAINT question_types_grading_check CHECK (grading IN ('auto', 'manual', 'hybrid')),
    CONSTRAINT question_types_code_format CHECK (code ~ '^[a-z][a-z0-9_]{1,29}$')
);
