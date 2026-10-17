-- Pengaturan presensi per sekolah (docs/database-design-presensi.md 5.1).
CREATE TABLE attendance_settings (
    school_id             uuid PRIMARY KEY REFERENCES schools(id) ON DELETE CASCADE,
    work_days             smallint[]  NOT NULL DEFAULT '{1,2,3,4,5}',   -- 1 Senin ... 7 Minggu (ISO)
    opens_at              time        NOT NULL DEFAULT '05:30',          -- paling awal boleh presensi
    on_time_until         time        NOT NULL DEFAULT '07:00',          -- batas tepat waktu
    closes_at             time        NOT NULL DEFAULT '09:00',          -- presensi ditutup
    require_selfie        boolean     NOT NULL DEFAULT true,
    geofence_mode         varchar(10) NOT NULL DEFAULT 'off',            -- off | flag | enforce
    latitude              numeric(9,6),                                  -- titik pusat sekolah
    longitude             numeric(9,6),
    geofence_radius_m     integer,
    max_gps_accuracy_m    smallint    NOT NULL DEFAULT 100,              -- akurasi GPS terburuk yang diterima
    selfie_retention_days smallint    NOT NULL DEFAULT 30,
    leave_proof_required  boolean     NOT NULL DEFAULT true,
    leave_max_days        smallint    NOT NULL DEFAULT 14,               -- panjang maksimal satu izin
    leave_backdate_days   smallint    NOT NULL DEFAULT 3,                -- izin boleh diajukan mundur sekian hari
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT as_times_check CHECK (opens_at < on_time_until AND on_time_until <= closes_at),
    CONSTRAINT as_work_days_check CHECK (
        cardinality(work_days) >= 1 AND work_days <@ ARRAY[1,2,3,4,5,6,7]::smallint[]
    ),
    CONSTRAINT as_geofence_mode_check CHECK (geofence_mode IN ('off', 'flag', 'enforce')),
    CONSTRAINT as_geofence_data_check CHECK (
        geofence_mode = 'off'
        OR (latitude IS NOT NULL AND longitude IS NOT NULL AND geofence_radius_m IS NOT NULL)
    ),
    CONSTRAINT as_lat_check CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
    CONSTRAINT as_lng_check CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
    CONSTRAINT as_radius_check CHECK (geofence_radius_m IS NULL OR geofence_radius_m BETWEEN 10 AND 5000),
    CONSTRAINT as_accuracy_check CHECK (max_gps_accuracy_m BETWEEN 10 AND 1000),
    CONSTRAINT as_retention_check CHECK (selfie_retention_days BETWEEN 7 AND 365),
    CONSTRAINT as_leave_days_check CHECK (leave_max_days BETWEEN 1 AND 90),
    CONSTRAINT as_backdate_check CHECK (leave_backdate_days BETWEEN 0 AND 30)
);

CREATE TRIGGER trg_attendance_settings_updated_at BEFORE UPDATE ON attendance_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- sekolah yang sudah ada
INSERT INTO attendance_settings (school_id) SELECT id FROM schools ON CONFLICT DO NOTHING;

-- sekolah baru otomatis mendapat pengaturan bawaan
CREATE OR REPLACE FUNCTION create_default_attendance_settings() RETURNS trigger AS $$
BEGIN
    INSERT INTO attendance_settings (school_id) VALUES (NEW.id) ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_schools_attendance_settings AFTER INSERT ON schools
    FOR EACH ROW EXECUTE FUNCTION create_default_attendance_settings();
