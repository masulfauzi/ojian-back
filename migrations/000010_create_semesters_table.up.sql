CREATE TABLE semesters (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    term             smallint    NOT NULL,            -- 1 = Ganjil, 2 = Genap
    start_date       date        NOT NULL,
    end_date         date        NOT NULL,
    is_active        boolean     NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT semesters_term_check CHECK (term IN (1, 2)),
    CONSTRAINT semesters_dates CHECK (end_date > start_date),
    CONSTRAINT ux_semesters_year_term UNIQUE (academic_year_id, term),
    CONSTRAINT ux_semesters_id_year UNIQUE (id, academic_year_id),   -- target FK gabungan
    CONSTRAINT ux_semesters_id_school UNIQUE (id, school_id),        -- dipakai tabel lain (penugasan mengajar)
    CONSTRAINT ux_semesters_scope UNIQUE (id, school_id, academic_year_id),   -- target FK jadwal ujian
    CONSTRAINT fk_semesters_year FOREIGN KEY (academic_year_id, school_id)
        REFERENCES academic_years (id, school_id) ON DELETE RESTRICT,
    -- tidak boleh ada dua semester beririsan dalam satu sekolah
    CONSTRAINT ex_semesters_no_overlap EXCLUDE USING gist (
        school_id WITH =,
        daterange(start_date, end_date, '[]') WITH &&
    )
);

-- paling banyak satu semester aktif per sekolah
CREATE UNIQUE INDEX ux_semesters_active ON semesters (school_id) WHERE is_active;

CREATE TRIGGER trg_semesters_updated_at BEFORE UPDATE ON semesters
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
