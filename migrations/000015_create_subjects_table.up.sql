CREATE TABLE subjects (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id  uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    code       varchar(30)  NOT NULL,
    name       varchar(150) NOT NULL,
    is_active  boolean      NOT NULL DEFAULT true,
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ux_subjects_id_school UNIQUE (id, school_id)   -- target FK gabungan
);

CREATE UNIQUE INDEX ux_subjects_code ON subjects (school_id, lower(code));
CREATE UNIQUE INDEX ux_subjects_name ON subjects (school_id, lower(name));

CREATE TRIGGER trg_subjects_updated_at BEFORE UPDATE ON subjects
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
