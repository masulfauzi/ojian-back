CREATE TABLE media_files (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id        uuid         NOT NULL REFERENCES schools(id) ON DELETE RESTRICT,
    purpose          varchar(10)  NOT NULL,           -- 'question' atau 'answer' (unggahan siswa)
    storage_key      varchar(500) NOT NULL UNIQUE,    -- kunci objek di S3/MinIO
    original_name    varchar(255) NOT NULL,
    mime_type        varchar(100) NOT NULL,
    size_bytes       bigint       NOT NULL,
    width            integer,
    height           integer,
    duration_seconds integer,
    uploaded_by      uuid         NOT NULL,
    created_at       timestamptz  NOT NULL DEFAULT now(),
    deleted_at       timestamptz,
    CONSTRAINT media_files_purpose_check CHECK (purpose IN ('question', 'answer')),
    CONSTRAINT media_files_size_check CHECK (size_bytes >= 0),
    CONSTRAINT ux_media_files_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_media_files_uploader FOREIGN KEY (uploaded_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_media_files_school ON media_files (school_id, purpose) WHERE deleted_at IS NULL;
