-- Pengaturan jurnal mengajar per sekolah (dibuat lazy oleh service).
CREATE TABLE journal_settings (
    school_id                uuid PRIMARY KEY REFERENCES schools(id) ON DELETE CASCADE,
    max_period               smallint     NOT NULL DEFAULT 12,   -- jam ke tertinggi yang diizinkan
    edit_window_days         smallint     NOT NULL DEFAULT 14,   -- jurnal boleh dibuat dan diubah sekian hari ke belakang
    schedule_min_occurrences smallint     NOT NULL DEFAULT 2,    -- ambang bawaan generator jadwal
    principal_name           varchar(150),                       -- untuk blok tanda tangan laporan
    principal_nip            varchar(30),
    report_city              varchar(100),                       -- kota tempat penandatanganan laporan
    created_at               timestamptz  NOT NULL DEFAULT now(),
    updated_at               timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT js_max_period_check CHECK (max_period BETWEEN 1 AND 20),
    CONSTRAINT js_edit_window_check CHECK (edit_window_days BETWEEN 0 AND 120),
    CONSTRAINT js_min_occ_check CHECK (schedule_min_occurrences BETWEEN 1 AND 20)
);

CREATE TRIGGER trg_journal_settings_updated_at BEFORE UPDATE ON journal_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
