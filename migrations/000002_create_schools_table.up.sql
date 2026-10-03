CREATE TABLE schools (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code            varchar(30)  NOT NULL,               -- kode singkat untuk login/URL, huruf kecil
    npsn            varchar(8),                          -- Nomor Pokok Sekolah Nasional
    name            varchar(200) NOT NULL,
    education_level varchar(10)  NOT NULL,
    ownership       varchar(10),                         -- negeri | swasta
    address         text,
    city            varchar(100),
    province        varchar(100),
    postal_code     varchar(10),
    phone           varchar(30),
    email           varchar(255),
    logo_url        text,
    -- zona waktu tampilan: Asia/Jakarta (WIB), Asia/Makassar (WITA), Asia/Jayapura (WIT)
    timezone        varchar(40)  NOT NULL DEFAULT 'Asia/Jakarta',
    is_active       boolean      NOT NULL DEFAULT true,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    CONSTRAINT schools_code_format CHECK (code ~ '^[a-z0-9-]{3,30}$'),
    CONSTRAINT schools_npsn_format CHECK (npsn IS NULL OR npsn ~ '^[0-9]{8}$'),
    CONSTRAINT schools_level_check CHECK (education_level IN ('SD','SMP','SMA','SMK','MI','MTS','MA','LAINNYA')),
    CONSTRAINT schools_ownership_check CHECK (ownership IS NULL OR ownership IN ('negeri','swasta'))
);

CREATE UNIQUE INDEX ux_schools_code ON schools (code) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_schools_npsn ON schools (npsn) WHERE npsn IS NOT NULL AND deleted_at IS NULL;

CREATE TRIGGER trg_schools_updated_at BEFORE UPDATE ON schools
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
