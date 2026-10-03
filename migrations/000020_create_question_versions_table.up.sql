-- Isi soal per versi. Versi yang terkunci (dipakai ujian) tidak pernah berubah.
CREATE TABLE question_versions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id    uuid         NOT NULL,
    school_id      uuid         NOT NULL,
    question_type  varchar(30)  NOT NULL,
    version_no     integer      NOT NULL,
    stimulus_id    uuid,                                  -- teks bacaan (opsional)
    content        jsonb        NOT NULL,                 -- yang dilihat siswa
    answer_key     jsonb        NOT NULL,                 -- RAHASIA, tidak pernah dikirim ke siswa
    scoring        jsonb        NOT NULL DEFAULT '{"mode": "all_or_nothing"}',
    default_points numeric(6,2) NOT NULL DEFAULT 1,
    explanation    text,                                  -- pembahasan (HTML), boleh ditampilkan setelah ujian
    is_locked      boolean      NOT NULL DEFAULT false,   -- true setelah dipakai ujian yang dipublikasikan
    created_by     uuid         NOT NULL,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT qv_version_check CHECK (version_no >= 1),
    CONSTRAINT qv_points_check CHECK (default_points >= 0),
    CONSTRAINT qv_json_check CHECK (
        jsonb_typeof(content) = 'object'
        AND jsonb_typeof(answer_key) = 'object'
        AND jsonb_typeof(scoring) = 'object'
    ),
    CONSTRAINT ux_qv_question_version UNIQUE (question_id, version_no),
    CONSTRAINT ux_qv_id_question UNIQUE (id, question_id),     -- target FK penunjuk versi aktif
    CONSTRAINT ux_qv_scope UNIQUE (id, question_id, school_id), -- target FK soal dalam paket ujian
    -- jenis soal versi harus sama dengan jenis soalnya (jenis tidak bisa diubah)
    CONSTRAINT fk_qv_question FOREIGN KEY (question_id, school_id, question_type)
        REFERENCES questions (id, school_id, type_code) ON DELETE RESTRICT,
    CONSTRAINT fk_qv_stimulus FOREIGN KEY (stimulus_id, school_id)
        REFERENCES stimuli (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_qv_creator FOREIGN KEY (created_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_qv_stimulus ON question_versions (stimulus_id) WHERE stimulus_id IS NOT NULL;

-- penunjuk versi aktif; versi harus milik soal yang sama
ALTER TABLE questions ADD CONSTRAINT fk_questions_current_version
    FOREIGN KEY (current_version_id, id)
    REFERENCES question_versions (id, question_id);

CREATE TRIGGER trg_question_versions_updated_at BEFORE UPDATE ON question_versions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Versi terkunci tidak boleh berubah (kecuali explanation) dan tidak boleh dihapus.
CREATE OR REPLACE FUNCTION prevent_locked_version_change() RETURNS trigger AS $$
BEGIN
    IF OLD.is_locked AND (
           NOT NEW.is_locked
        OR NEW.question_id    IS DISTINCT FROM OLD.question_id
        OR NEW.version_no     IS DISTINCT FROM OLD.version_no
        OR NEW.stimulus_id    IS DISTINCT FROM OLD.stimulus_id
        OR NEW.content        IS DISTINCT FROM OLD.content
        OR NEW.answer_key     IS DISTINCT FROM OLD.answer_key
        OR NEW.scoring        IS DISTINCT FROM OLD.scoring
        OR NEW.default_points IS DISTINCT FROM OLD.default_points
    ) THEN
        RAISE EXCEPTION 'Versi soal % terkunci dan tidak dapat diubah', OLD.id
            USING ERRCODE = 'QV001';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_question_versions_lock BEFORE UPDATE ON question_versions
    FOR EACH ROW EXECUTE FUNCTION prevent_locked_version_change();

CREATE OR REPLACE FUNCTION prevent_locked_version_delete() RETURNS trigger AS $$
BEGIN
    IF OLD.is_locked THEN
        RAISE EXCEPTION 'Versi soal % terkunci dan tidak dapat dihapus', OLD.id
            USING ERRCODE = 'QV001';
    END IF;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_question_versions_lock_delete BEFORE DELETE ON question_versions
    FOR EACH ROW EXECUTE FUNCTION prevent_locked_version_delete();
