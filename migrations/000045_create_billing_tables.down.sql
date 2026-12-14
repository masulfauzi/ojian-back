ALTER TABLE exam_events DROP COLUMN IF EXISTS cancel_reason;
ALTER TABLE exam_event_students DROP CONSTRAINT IF EXISTS fk_ees_invoice;
-- invoice_id lama tidak lagi punya target; kosongkan agar tidak menunjuk ke data yang hilang.
UPDATE exam_event_students SET invoice_id = NULL WHERE invoice_id IS NOT NULL;

DROP TABLE IF EXISTS entitlements;
DROP TABLE IF EXISTS invoices;
DROP FUNCTION IF EXISTS guard_invoices();
DROP TABLE IF EXISTS invoice_sequences;
DROP TABLE IF EXISTS plans;
