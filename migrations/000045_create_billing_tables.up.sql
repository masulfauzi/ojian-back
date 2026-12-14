-- Penagihan & langganan (rencana SaaS §5–§6): paket harga, hak pakai produk (entitlement), dan
-- invoice. Pembayaran fase awal manual (super admin menandai lunas); kolom provider/provider_ref
-- disiapkan untuk webhook payment gateway yang idempoten.

-- Paket harga per produk. limits.quantity menentukan cara menghitung kuantitas tagihan:
--   active_students = jumlah siswa aktif sekolah (min_quantity opsional), flat = 1 per sekolah,
--   participants = peserta event ujian. Paling banyak satu paket aktif per produk.
CREATE TABLE plans (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product      varchar(10)   NOT NULL,
    code         varchar(50)   NOT NULL,
    name         varchar(150)  NOT NULL,
    description  text,
    billing_mode varchar(20)   NOT NULL,
    price        numeric(12,2) NOT NULL DEFAULT 0,
    limits       jsonb         NOT NULL DEFAULT '{}'::jsonb,
    is_active    boolean       NOT NULL DEFAULT true,
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT plans_code_format CHECK (code ~ '^[a-z][a-z0-9_.-]{1,49}$'),
    CONSTRAINT plans_product_check CHECK (product IN ('admin', 'learning', 'exam')),
    CONSTRAINT plans_mode_check CHECK (billing_mode IN ('semester', 'per_participant')),
    -- ujian ditagih per peserta; administrasi dan pembelajaran per semester
    CONSTRAINT plans_mode_product_check CHECK ((product = 'exam') = (billing_mode = 'per_participant')),
    CONSTRAINT plans_price_check CHECK (price >= 0),
    CONSTRAINT plans_limits_object CHECK (jsonb_typeof(limits) = 'object')
);

CREATE UNIQUE INDEX ux_plans_code ON plans (code);
CREATE UNIQUE INDEX ux_plans_active_product ON plans (product) WHERE is_active;

CREATE TRIGGER trg_plans_updated_at BEFORE UPDATE ON plans
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Nomor invoice berurutan per bulan (INV/2026/12/0001); baris dikunci oleh upsert sehingga aman
-- dipakai serentak.
CREATE TABLE invoice_sequences (
    period  char(7) PRIMARY KEY,                 -- YYYY/MM
    last_no integer NOT NULL
);

CREATE TABLE invoices (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id    uuid          NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    number       varchar(30)   NOT NULL,
    kind         varchar(20)   NOT NULL,
    ref_id       uuid          NOT NULL,           -- entitlement (subscription) atau exam_event
    quantity     integer       NOT NULL,
    unit_price   numeric(12,2) NOT NULL,
    amount       numeric(14,2) NOT NULL,
    status       varchar(10)   NOT NULL DEFAULT 'unpaid',
    issued_at    timestamptz   NOT NULL DEFAULT now(),
    due_at       timestamptz   NOT NULL,
    paid_at      timestamptz,
    paid_by      uuid REFERENCES users(id) ON DELETE RESTRICT,   -- pengguna platform yang menandai lunas
    provider     varchar(30),                      -- manual | trial | (gateway kelak)
    provider_ref varchar(100),                     -- ID transaksi gateway / no. bukti transfer
    voided_at    timestamptz,
    void_reason  text,
    notes        text,
    items        jsonb         NOT NULL DEFAULT '[]'::jsonb,   -- baris rincian (lihat billing.Item)
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT invoices_kind_check CHECK (kind IN ('subscription', 'exam_event', 'exam_event_addon')),
    CONSTRAINT invoices_status_check CHECK (status IN ('unpaid', 'paid', 'void')),
    CONSTRAINT invoices_quantity_check CHECK (quantity >= 0),
    CONSTRAINT invoices_price_check CHECK (unit_price >= 0 AND amount >= 0),
    CONSTRAINT invoices_paid_check CHECK ((status = 'paid') = (paid_at IS NOT NULL)),
    CONSTRAINT invoices_void_check CHECK ((status = 'void') = (voided_at IS NOT NULL)),
    CONSTRAINT invoices_items_array CHECK (jsonb_typeof(items) = 'array'),
    CONSTRAINT ux_invoices_id_school UNIQUE (id, school_id)
);

CREATE UNIQUE INDEX ux_invoices_number ON invoices (number);
CREATE UNIQUE INDEX ux_invoices_provider_ref ON invoices (provider_ref) WHERE provider_ref IS NOT NULL;
CREATE INDEX ix_invoices_school ON invoices (school_id, issued_at DESC);
CREATE INDEX ix_invoices_ref ON invoices (ref_id);
CREATE INDEX ix_invoices_status ON invoices (status, issued_at DESC);

CREATE TRIGGER trg_invoices_updated_at BEFORE UPDATE ON invoices
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Invoice lunas atau void bersifat final: status tidak bisa kembali, dan angka tagihan tidak
-- bisa diubah setelah lunas.
CREATE OR REPLACE FUNCTION guard_invoices() RETURNS trigger AS $$
BEGIN
    IF OLD.status <> 'unpaid' AND NEW.status <> OLD.status THEN
        RAISE EXCEPTION 'Invoice % sudah % dan tidak dapat diubah', OLD.number, OLD.status
            USING ERRCODE = 'BL001';
    END IF;
    IF OLD.status = 'paid' AND (NEW.amount, NEW.quantity, NEW.unit_price, NEW.school_id, NEW.ref_id, NEW.kind)
        IS DISTINCT FROM (OLD.amount, OLD.quantity, OLD.unit_price, OLD.school_id, OLD.ref_id, OLD.kind) THEN
        RAISE EXCEPTION 'Invoice lunas % tidak dapat diubah', OLD.number USING ERRCODE = 'BL001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_invoices_guard BEFORE UPDATE ON invoices
    FOR EACH ROW EXECUTE FUNCTION guard_invoices();

-- Hak pakai produk sekolah. Administrasi/Pembelajaran: per semester (semester_id) atau trial/
-- manual dengan rentang tanggal. Ujian: hanya jatah trial (1 event gratis); akses ujian melekat
-- pada event yang lunas. valid_until eksklusif; NULL hanya untuk jatah trial ujian.
CREATE TABLE entitlements (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id   uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    product     varchar(10)  NOT NULL,
    plan_id     uuid REFERENCES plans(id) ON DELETE RESTRICT,
    semester_id uuid,
    valid_from  timestamptz  NOT NULL,
    valid_until timestamptz,
    status      varchar(10)  NOT NULL DEFAULT 'pending',
    source      varchar(10)  NOT NULL,
    invoice_id  uuid,
    notes       text,
    created_by  uuid REFERENCES users(id) ON DELETE RESTRICT,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ent_product_check CHECK (product IN ('admin', 'learning', 'exam')),
    CONSTRAINT ent_status_check CHECK (status IN ('pending', 'active', 'expired', 'cancelled')),
    CONSTRAINT ent_source_check CHECK (source IN ('payment', 'manual', 'trial')),
    CONSTRAINT ent_until_check CHECK (valid_until IS NULL OR valid_until > valid_from),
    CONSTRAINT ent_until_required CHECK (valid_until IS NOT NULL OR (product = 'exam' AND source = 'trial')),
    CONSTRAINT ent_exam_trial_only CHECK (product <> 'exam' OR source = 'trial'),
    CONSTRAINT ent_payment_invoice CHECK (source <> 'payment' OR invoice_id IS NOT NULL),
    CONSTRAINT fk_ent_semester FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ent_invoice FOREIGN KEY (invoice_id, school_id)
        REFERENCES invoices (id, school_id) ON DELETE RESTRICT
);

-- satu langganan (menunggu bayar atau aktif) per produk per semester
CREATE UNIQUE INDEX ux_ent_semester ON entitlements (school_id, product, semester_id)
    WHERE semester_id IS NOT NULL AND status IN ('pending', 'active');
-- paling banyak satu jatah trial ujian per sekolah
CREATE UNIQUE INDEX ux_ent_exam_trial ON entitlements (school_id) WHERE product = 'exam' AND source = 'trial';
CREATE INDEX ix_ent_school ON entitlements (school_id, product, status);
CREATE INDEX ix_ent_active_until ON entitlements (valid_until) WHERE status = 'active';

CREATE TRIGGER trg_entitlements_updated_at BEFORE UPDATE ON entitlements
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Peserta event yang ditagih menunjuk invoice-nya (sebelumnya tanpa FK).
ALTER TABLE exam_event_students
    ADD CONSTRAINT fk_ees_invoice FOREIGN KEY (invoice_id, school_id)
        REFERENCES invoices (id, school_id) ON DELETE RESTRICT;

-- Alasan pembatalan event (mis. tidak dibayar sampai event berakhir).
ALTER TABLE exam_events ADD COLUMN cancel_reason text;
