-- Hari libur sekolah (5.2).
CREATE TABLE school_holidays (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id  uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    name       varchar(150) NOT NULL,
    start_date date         NOT NULL,
    end_date   date         NOT NULL,
    created_by uuid         NOT NULL,
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT sh_dates_check CHECK (end_date >= start_date AND end_date - start_date <= 366),
    CONSTRAINT fk_sh_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_sh_school_dates ON school_holidays (school_id, start_date, end_date);

CREATE TRIGGER trg_school_holidays_updated_at BEFORE UPDATE ON school_holidays
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
