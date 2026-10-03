-- Soal dalam paket: mengunci versi soal yang dipakai beserta bobot, urutan, dan bagian.
CREATE TABLE exam_questions (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id           uuid         NOT NULL,
    exam_id             uuid         NOT NULL,
    question_id         uuid         NOT NULL,
    question_version_id uuid         NOT NULL,
    position            smallint     NOT NULL,            -- urutan di paket (acuan bila tidak diacak)
    section_no          smallint     NOT NULL DEFAULT 1,  -- bagian; pengacakan tidak melintasi bagian
    points              numeric(6,2) NOT NULL,            -- bobot di paket ini (awalnya dari default_points versi)
    created_at          timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT exam_questions_points_check CHECK (points >= 0),
    CONSTRAINT exam_questions_position_check CHECK (position >= 1),
    CONSTRAINT exam_questions_section_check CHECK (section_no >= 1),
    CONSTRAINT ux_exam_questions_id_school UNIQUE (id, school_id),
    CONSTRAINT ux_exam_questions_question UNIQUE (exam_id, question_id),     -- satu soal sekali per paket
    -- ditunda agar urutan bisa ditukar dalam satu transaksi
    CONSTRAINT ux_exam_questions_position UNIQUE (exam_id, position) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_eq_exam FOREIGN KEY (exam_id, school_id)
        REFERENCES exams (id, school_id) ON DELETE CASCADE,
    -- versi harus milik soal yang sama dan sekolah yang sama
    CONSTRAINT fk_eq_version FOREIGN KEY (question_version_id, question_id, school_id)
        REFERENCES question_versions (id, question_id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_eq_version ON exam_questions (question_version_id);
CREATE INDEX ix_eq_question ON exam_questions (question_id);

-- Paket yang sudah dipublikasikan tidak boleh ditambah, dikurangi, atau diubah soalnya, kecuali
-- koreksi kunci: question_version_id boleh diganti ke versi lain dengan konten dan stimulus identik.
CREATE OR REPLACE FUNCTION guard_exam_questions() RETURNS trigger AS $$
DECLARE
    v_exam_id uuid;
    v_status  varchar(10);
BEGIN
    IF TG_OP = 'DELETE' THEN v_exam_id := OLD.exam_id; ELSE v_exam_id := NEW.exam_id; END IF;

    SELECT status INTO v_status FROM exams WHERE id = v_exam_id;

    -- paket masih draft, atau paket sedang dihapus (cascade): bebas
    IF v_status IS NULL OR v_status = 'draft' THEN
        IF TG_OP = 'DELETE' THEN RETURN OLD; ELSE RETURN NEW; END IF;
    END IF;

    IF TG_OP <> 'UPDATE' THEN
        RAISE EXCEPTION 'Paket ujian sudah dipublikasikan, soal tidak dapat ditambah atau dihapus'
            USING ERRCODE = 'EX001';
    END IF;

    IF NEW.exam_id     IS DISTINCT FROM OLD.exam_id
    OR NEW.question_id IS DISTINCT FROM OLD.question_id
    OR NEW.position    IS DISTINCT FROM OLD.position
    OR NEW.section_no  IS DISTINCT FROM OLD.section_no
    OR NEW.points      IS DISTINCT FROM OLD.points THEN
        RAISE EXCEPTION 'Soal pada paket yang sudah dipublikasikan tidak dapat diubah'
            USING ERRCODE = 'EX001';
    END IF;

    -- koreksi kunci: hanya ke versi dengan konten dan stimulus identik
    IF NEW.question_version_id IS DISTINCT FROM OLD.question_version_id THEN
        IF NOT EXISTS (
            SELECT 1
            FROM question_versions o
            JOIN question_versions n ON n.id = NEW.question_version_id
            WHERE o.id = OLD.question_version_id
              AND o.question_type = n.question_type
              AND o.content = n.content
              AND o.stimulus_id IS NOT DISTINCT FROM n.stimulus_id
        ) THEN
            RAISE EXCEPTION 'Versi pengganti harus memiliki konten dan stimulus yang identik'
                USING ERRCODE = 'EX001';
        END IF;
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exam_questions_guard
    BEFORE INSERT OR UPDATE OR DELETE ON exam_questions
    FOR EACH ROW EXECUTE FUNCTION guard_exam_questions();

-- Perpindahan status paket: saat dipublikasikan, kunci semua versi soal dan isi jumlah serta bobot.
CREATE OR REPLACE FUNCTION guard_exams_status() RETURNS trigger AS $$
BEGIN
    IF OLD.status <> 'draft' AND NEW.status = 'draft' THEN
        RAISE EXCEPTION 'Paket ujian yang sudah dipublikasikan tidak dapat dikembalikan ke draft'
            USING ERRCODE = 'EX001';
    END IF;

    IF OLD.status = 'draft' AND NEW.status <> 'draft' THEN
        IF NOT EXISTS (SELECT 1 FROM exam_questions WHERE exam_id = NEW.id) THEN
            RAISE EXCEPTION 'Paket ujian belum memiliki soal' USING ERRCODE = 'EX001';
        END IF;

        UPDATE question_versions SET is_locked = true
        WHERE id IN (SELECT question_version_id FROM exam_questions WHERE exam_id = NEW.id)
          AND NOT is_locked;

        SELECT count(*), COALESCE(sum(points), 0)
          INTO NEW.question_count, NEW.total_points
        FROM exam_questions WHERE exam_id = NEW.id;

        NEW.published_at := COALESCE(NEW.published_at, now());
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_exams_status_guard
    BEFORE UPDATE OF status ON exams
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION guard_exams_status();
