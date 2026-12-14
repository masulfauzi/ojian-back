-- Event ujian resmi (rencana SaaS §3): wadah semua jadwal ujian, rentang maksimal 31 hari,
-- ditagih per peserta di awal. Siklus: draft → awaiting_payment → active → closed; draft dan
-- awaiting_payment bisa dibatalkan (cancelled).
CREATE TABLE exam_events (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id             uuid          NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    academic_year_id      uuid          NOT NULL,
    semester_id           uuid          NOT NULL,             -- untuk rapor
    name                  varchar(200)  NOT NULL,
    category              varchar(15)   NOT NULL,             -- satu event = satu jenis ujian
    starts_on             date          NOT NULL,             -- tanggal menurut schools.timezone
    ends_on               date          NOT NULL,
    status                varchar(20)   NOT NULL DEFAULT 'draft',
    -- true = event otomatis untuk jadwal yang sudah ada sebelum fitur event (migrasi 000043);
    -- batas 31 hari tidak berlaku untuknya.
    is_legacy             boolean       NOT NULL DEFAULT false,
    price_per_participant numeric(12,2),                      -- dikunci saat diajukan
    paid_participants     integer       NOT NULL DEFAULT 0,   -- jumlah peserta yang sudah dibayar
    submitted_at          timestamptz,
    activated_at          timestamptz,
    closed_at             timestamptz,
    cancelled_at          timestamptz,
    created_by            uuid          NOT NULL,
    created_at            timestamptz   NOT NULL DEFAULT now(),
    updated_at            timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ee_category_check CHECK (category IN ('midterm', 'final', 'school_exam', 'tryout', 'other')),
    CONSTRAINT ee_status_check CHECK (status IN ('draft', 'awaiting_payment', 'active', 'closed', 'cancelled')),
    CONSTRAINT ee_dates_check CHECK (ends_on >= starts_on),
    -- maksimal 31 hari kalender (inklusif)
    CONSTRAINT ee_span_check CHECK (is_legacy OR ends_on - starts_on <= 30),
    CONSTRAINT ee_name_check CHECK (length(btrim(name)) >= 3),
    CONSTRAINT ee_price_check CHECK (price_per_participant IS NULL OR price_per_participant >= 0),
    CONSTRAINT ee_paid_check CHECK (paid_participants >= 0),
    CONSTRAINT ee_submitted_check CHECK (status IN ('draft', 'cancelled') OR is_legacy OR submitted_at IS NOT NULL),
    CONSTRAINT ee_active_check CHECK (status NOT IN ('active', 'closed') OR activated_at IS NOT NULL),
    CONSTRAINT ee_closed_check CHECK (status <> 'closed' OR closed_at IS NOT NULL),
    CONSTRAINT ee_cancelled_check CHECK (status <> 'cancelled' OR cancelled_at IS NOT NULL),
    CONSTRAINT ux_ee_id_school UNIQUE (id, school_id),                        -- target FK peserta event
    CONSTRAINT ux_ee_scope UNIQUE (id, school_id, academic_year_id),          -- target FK kelas sasaran
    CONSTRAINT ux_ee_semester UNIQUE (id, school_id, semester_id),            -- target FK jadwal ujian
    CONSTRAINT fk_ee_semester FOREIGN KEY (semester_id, school_id, academic_year_id)
        REFERENCES semesters (id, school_id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ee_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ee_school ON exam_events (school_id, starts_on DESC);
CREATE INDEX ix_ee_semester ON exam_events (semester_id, status);
-- untuk job penutupan otomatis
CREATE INDEX ix_ee_active_end ON exam_events (ends_on) WHERE status = 'active';

CREATE TRIGGER trg_exam_events_updated_at BEFORE UPDATE ON exam_events
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Penjaga event: event baru selalu draft (kecuali legacy), perpindahan status mengikuti siklus,
-- semester dan jenis hanya bisa diganti saat draft, dan tanggal tidak boleh digeser sampai ada
-- jadwal yang keluar dari rentang.
CREATE OR REPLACE FUNCTION guard_exam_events() RETURNS trigger AS $$
DECLARE
    v_tz  varchar(40);
    v_bad integer;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'draft' AND NOT NEW.is_legacy THEN
            RAISE EXCEPTION 'Event ujian baru harus berstatus draft' USING ERRCODE = 'EX001';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.is_legacy <> OLD.is_legacy THEN
        RAISE EXCEPTION 'Penanda legacy event tidak dapat diubah' USING ERRCODE = 'EX001';
    END IF;

    IF NEW.status <> OLD.status AND NOT (
        (OLD.status = 'draft' AND NEW.status IN ('awaiting_payment', 'cancelled')) OR
        (OLD.status = 'awaiting_payment' AND NEW.status IN ('active', 'cancelled')) OR
        (OLD.status = 'active' AND NEW.status = 'closed')
    ) THEN
        RAISE EXCEPTION 'Status event tidak dapat diubah dari % ke %', OLD.status, NEW.status
            USING ERRCODE = 'EX001';
    END IF;

    IF OLD.status <> 'draft' AND (NEW.semester_id <> OLD.semester_id OR NEW.category <> OLD.category) THEN
        RAISE EXCEPTION 'Semester dan jenis event hanya dapat diubah saat draft' USING ERRCODE = 'EX001';
    END IF;

    IF (NEW.starts_on, NEW.ends_on) IS DISTINCT FROM (OLD.starts_on, OLD.ends_on) THEN
        IF OLD.status NOT IN ('draft', 'active') THEN
            RAISE EXCEPTION 'Tanggal event hanya dapat diubah saat draft atau aktif' USING ERRCODE = 'EX001';
        END IF;
        -- semua jadwal yang tidak dibatalkan harus tetap di dalam rentang baru
        SELECT timezone INTO v_tz FROM schools WHERE id = NEW.school_id;
        SELECT count(*) INTO v_bad
        FROM exam_schedules es
        WHERE es.exam_event_id = NEW.id
          AND es.status <> 'cancelled'
          AND (es.starts_at < NEW.starts_on::timestamp AT TIME ZONE v_tz
               OR es.ends_at > (NEW.ends_on + 1)::timestamp AT TIME ZONE v_tz);
        IF v_bad > 0 THEN
            RAISE EXCEPTION 'Ada % jadwal ujian di luar rentang tanggal baru', v_bad USING ERRCODE = 'EX001';
        END IF;
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Catatan: fungsi di atas merujuk exam_schedules.exam_event_id yang ditambahkan migrasi 000043;
-- plpgsql baru memeriksa referensi tabel/kolom saat dijalankan.
CREATE TRIGGER trg_exam_events_guard
    BEFORE INSERT OR UPDATE ON exam_events
    FOR EACH ROW EXECUTE FUNCTION guard_exam_events();

-- Kelas sasaran event; kelas dan event pada sekolah dan tahun pelajaran yang sama.
CREATE TABLE exam_event_classes (
    event_id         uuid        NOT NULL,
    class_id         uuid        NOT NULL,
    school_id        uuid        NOT NULL,
    academic_year_id uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, class_id),
    CONSTRAINT fk_eec_event FOREIGN KEY (event_id, school_id, academic_year_id)
        REFERENCES exam_events (id, school_id, academic_year_id) ON DELETE CASCADE,
    CONSTRAINT fk_eec_class FOREIGN KEY (class_id, school_id, academic_year_id)
        REFERENCES classes (id, school_id, academic_year_id) ON DELETE RESTRICT
);

CREATE INDEX ix_eec_class ON exam_event_classes (class_id);

-- Kelas sasaran hanya bisa diubah saat event masih draft (daftar sasaran dikunci saat diajukan).
CREATE OR REPLACE FUNCTION guard_exam_event_classes() RETURNS trigger AS $$
DECLARE
    v_status varchar(20);
    v_legacy boolean;
BEGIN
    SELECT status, is_legacy INTO v_status, v_legacy
    FROM exam_events WHERE id = COALESCE(NEW.event_id, OLD.event_id);
    -- NULL: event sedang dihapus (cascade)
    IF v_status IS NOT NULL AND v_status <> 'draft' AND NOT v_legacy THEN
        RAISE EXCEPTION 'Kelas sasaran hanya dapat diubah saat event masih draft' USING ERRCODE = 'EX001';
    END IF;
    RETURN COALESCE(NEW, OLD);
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_event_classes_guard
    BEFORE INSERT OR UPDATE OR DELETE ON exam_event_classes
    FOR EACH ROW EXECUTE FUNCTION guard_exam_event_classes();

-- Peserta event yang ditagih: snapshot siswa aktif kelas sasaran saat diajukan, ditambah peserta
-- tambahan (invoice tambahan). Jadwal ujian hanya boleh memuat siswa dari daftar ini.
CREATE TABLE exam_event_students (
    event_id   uuid        NOT NULL,
    student_id uuid        NOT NULL,
    school_id  uuid        NOT NULL,
    class_id   uuid,                               -- kelas siswa saat masuk daftar (untuk laporan)
    source     varchar(10) NOT NULL DEFAULT 'snapshot',
    invoice_id uuid,                               -- FK ke invoices menyusul (fase penagihan)
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, student_id),
    CONSTRAINT ees_source_check CHECK (source IN ('snapshot', 'addition', 'legacy')),
    CONSTRAINT fk_ees_event FOREIGN KEY (event_id, school_id)
        REFERENCES exam_events (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_ees_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ees_class FOREIGN KEY (class_id, school_id)
        REFERENCES classes (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ees_student ON exam_event_students (student_id);
CREATE INDEX ix_ees_invoice ON exam_event_students (invoice_id) WHERE invoice_id IS NOT NULL;
