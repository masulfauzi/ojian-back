-- Pengajuan izin dan bukti (5.4).
CREATE TABLE leave_requests (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id     uuid        NOT NULL,
    student_id    uuid        NOT NULL,
    leave_type    varchar(10) NOT NULL,                 -- permission (izin) | sick (sakit)
    start_date    date        NOT NULL,
    end_date      date        NOT NULL,                 -- inklusif
    reason        text        NOT NULL,
    status        varchar(10) NOT NULL DEFAULT 'pending',
    submitted_at  timestamptz NOT NULL DEFAULT now(),
    decided_by    uuid,                                 -- admin presensi yang menyetujui atau menolak
    decided_at    timestamptz,
    decision_note text,
    cancelled_by  uuid,                                 -- siswa (saat pending) atau admin (setelah disetujui)
    cancelled_at  timestamptz,
    cancel_note   text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT lr_type_check CHECK (leave_type IN ('permission', 'sick')),
    CONSTRAINT lr_status_check CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    CONSTRAINT lr_dates_check CHECK (end_date >= start_date AND end_date - start_date <= 90),
    CONSTRAINT lr_decided_check CHECK (
        status NOT IN ('approved', 'rejected') OR (decided_by IS NOT NULL AND decided_at IS NOT NULL)
    ),
    CONSTRAINT lr_cancelled_check CHECK (
        status <> 'cancelled' OR (cancelled_by IS NOT NULL AND cancelled_at IS NOT NULL)
    ),
    CONSTRAINT ux_lr_id_school UNIQUE (id, school_id),
    CONSTRAINT fk_lr_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lr_decider FOREIGN KEY (decided_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_lr_canceller FOREIGN KEY (cancelled_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT,
    -- satu siswa tidak boleh punya dua izin aktif yang tanggalnya beririsan
    CONSTRAINT ex_lr_no_overlap EXCLUDE USING gist (
        student_id WITH =,
        daterange(start_date, end_date, '[]') WITH &&
    ) WHERE (status IN ('pending', 'approved'))
);

-- antrean persetujuan admin
CREATE INDEX ix_lr_pending ON leave_requests (school_id, submitted_at) WHERE status = 'pending';
CREATE INDEX ix_lr_student ON leave_requests (student_id, start_date DESC);

CREATE TRIGGER trg_leave_requests_updated_at BEFORE UPDATE ON leave_requests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE leave_request_files (
    leave_request_id uuid        NOT NULL,
    media_id         uuid        NOT NULL,
    school_id        uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (leave_request_id, media_id),
    CONSTRAINT fk_lrf_request FOREIGN KEY (leave_request_id, school_id)
        REFERENCES leave_requests (id, school_id) ON DELETE CASCADE,
    CONSTRAINT fk_lrf_media FOREIGN KEY (media_id, school_id)
        REFERENCES media_files (id, school_id) ON DELETE RESTRICT
);
