-- Media yang dipakai tiap versi soal (diisi service). Media yang tercatat tidak boleh dihapus.
CREATE TABLE question_version_media (
    question_version_id uuid        NOT NULL REFERENCES question_versions(id) ON DELETE CASCADE,
    media_id            uuid        NOT NULL REFERENCES media_files(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (question_version_id, media_id)
);

CREATE INDEX ix_qvm_media ON question_version_media (media_id);
