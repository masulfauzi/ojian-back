-- Instruksi pembayaran manual (transfer bank) yang tampil di halaman tagihan sekolah dan PDF invoice
-- belum lunas. Satu baris saja (id = 1), diubah super admin lewat PUT /platform/payment-instructions.
CREATE TABLE payment_instructions (
    id                   smallint     PRIMARY KEY DEFAULT 1,
    bank_name            varchar(100) NOT NULL,
    account_number       varchar(50)  NOT NULL,
    account_holder       varchar(150) NOT NULL,
    confirmation_contact varchar(50)  NOT NULL,      -- WhatsApp/telepon untuk konfirmasi transfer
    confirmation_email   varchar(150),
    notes                text,
    updated_by           uuid         REFERENCES users(id) ON DELETE SET NULL,
    updated_at           timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT payment_instructions_singleton CHECK (id = 1)
);

CREATE TRIGGER trg_payment_instructions_updated_at BEFORE UPDATE ON payment_instructions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Nilai sementara (placeholder); pemilik platform mengisi rekening sebenarnya di Konsol Platform.
INSERT INTO payment_instructions (id, bank_name, account_number, account_holder, confirmation_contact,
                                  confirmation_email, notes)
VALUES (1, 'BANK CONTOH', '0000000000', 'NAMA PEMILIK REKENING', '08xx-xxxx-xxxx', NULL,
        'Placeholder — ubah di Konsol Platform');
