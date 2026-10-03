-- btree_gist dibutuhkan EXCLUDE constraint (cek irisan tanggal per sekolah).
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE academic_years (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id  uuid        NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    name       varchar(9)  NOT NULL,                -- '2026/2027'
    start_date date        NOT NULL,
    end_date   date        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT academic_years_dates CHECK (end_date > start_date),
    -- format 'YYYY/YYYY' dan tahun kedua = tahun pertama + 1
    CONSTRAINT academic_years_name_format CHECK (
        CASE WHEN name ~ '^[0-9]{4}/[0-9]{4}$'
             THEN substr(name, 6, 4)::int = substr(name, 1, 4)::int + 1
             ELSE false END
    ),
    CONSTRAINT ux_academic_years_name UNIQUE (school_id, name),
    CONSTRAINT ux_academic_years_id_school UNIQUE (id, school_id),   -- target FK gabungan
    -- tidak boleh ada dua tahun pelajaran beririsan dalam satu sekolah
    CONSTRAINT ex_academic_years_no_overlap EXCLUDE USING gist (
        school_id WITH =,
        daterange(start_date, end_date, '[]') WITH &&
    )
);

CREATE TRIGGER trg_academic_years_updated_at BEFORE UPDATE ON academic_years
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
