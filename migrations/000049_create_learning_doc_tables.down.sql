-- Membalik 000049. Metadata berkas perangkat dihapus agar constraint purpose lama dapat dipasang
-- kembali (objek di penyimpanan tidak ikut terhapus).
DROP TABLE IF EXISTS learning_doc_reviews;
DROP TABLE IF EXISTS learning_doc_files;
DROP TABLE IF EXISTS learning_doc_submissions;
DROP TABLE IF EXISTS learning_doc_requirements;
DROP TABLE IF EXISTS learning_doc_types;

DELETE FROM media_files WHERE purpose = 'learning_doc';
ALTER TABLE media_files DROP CONSTRAINT media_files_purpose_check;
ALTER TABLE media_files ADD CONSTRAINT media_files_purpose_check
    CHECK (purpose IN ('question', 'answer', 'selfie', 'leave_proof'));
