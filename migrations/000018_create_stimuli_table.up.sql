-- Teks bacaan yang dipakai beberapa soal (gaya AKM).
CREATE TABLE stimuli (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id  uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    title      varchar(200) NOT NULL,
    body       text         NOT NULL,                  -- HTML (disanitasi di server)
    created_by uuid         NOT NULL,
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT ux_stimuli_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_stimuli_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_stimuli_school ON stimuli (school_id) WHERE deleted_at IS NULL;

CREATE TRIGGER trg_stimuli_updated_at BEFORE UPDATE ON stimuli
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
