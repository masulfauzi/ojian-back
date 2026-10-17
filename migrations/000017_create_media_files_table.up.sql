CREATE TABLE media_files (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    purpose          varchar(20)  NOT NULL,           -- question | answer | selfie | leave_proof
    storage_key      varchar(500) NOT NULL UNIQUE,    -- kunci objek di S3/MinIO
    original_name    varchar(255) NOT NULL,
    mime_type        varchar(100) NOT NULL,
    size_bytes       bigint       NOT NULL,
    width            integer,
    height           integer,
    duration_seconds integer,
    uploaded_by      uuid         NOT NULL,
    sha256           char(64),                        -- hash isi berkas asli yang diunggah
    expires_at       timestamptz,                     -- berkas dihapus otomatis setelah waktu ini
    created_at       timestamptz  NOT NULL DEFAULT now(),
    deleted_at       timestamptz,
    CONSTRAINT media_files_purpose_check CHECK (purpose IN ('question', 'answer', 'selfie', 'leave_proof')),
    CONSTRAINT media_files_size_check CHECK (size_bytes >= 0),
    CONSTRAINT ux_media_files_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_media_files_uploader FOREIGN KEY (uploaded_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_media_files_school ON media_files (school_id, purpose) WHERE deleted_at IS NULL;

-- deteksi berkas yang sama diunggah ulang oleh pengguna yang sama (presensi selfie)
CREATE INDEX ix_media_files_hash ON media_files (uploaded_by, sha256) WHERE sha256 IS NOT NULL;
-- untuk job pembersihan berkas kedaluwarsa
CREATE INDEX ix_media_files_expiry ON media_files (expires_at)
    WHERE expires_at IS NOT NULL AND deleted_at IS NULL;
