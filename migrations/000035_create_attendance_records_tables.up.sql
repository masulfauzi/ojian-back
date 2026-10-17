-- Presensi harian (5.5), riwayat koreksi dan penutupan harian (5.6).
CREATE TABLE attendance_records (
    student_id       uuid        NOT NULL,
    attendance_date  date        NOT NULL,                -- tanggal menurut zona waktu sekolah
    school_id        uuid        NOT NULL,
    semester_id      uuid        NOT NULL,
    class_id         uuid        NOT NULL,                -- kelas siswa pada hari itu
    status           varchar(10) NOT NULL,
    source           varchar(10) NOT NULL,
    checked_in_at    timestamptz,                         -- waktu server saat presensi selfie
    late_minutes     smallint,
    selfie_media_id  uuid,
    latitude         numeric(9,6),
    longitude        numeric(9,6),
    accuracy_m       numeric(7,1),
    distance_m       integer,                             -- jarak dari titik sekolah
    within_geofence  boolean,                             -- NULL bila geofence nonaktif
    ip_address       inet,
    user_agent       varchar(300),
    leave_request_id uuid,                                -- terisi hanya untuk source 'leave'
    note             text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (student_id, attendance_date),
    CONSTRAINT ar_status_check CHECK (status IN ('present', 'late', 'excused', 'sick', 'absent')),
    CONSTRAINT ar_source_check CHECK (source IN ('selfie', 'leave', 'admin', 'system')),
    CONSTRAINT ar_selfie_check CHECK (
        source <> 'selfie' OR (status IN ('present', 'late') AND checked_in_at IS NOT NULL)
    ),
    CONSTRAINT ar_leave_link_check CHECK ((source = 'leave') = (leave_request_id IS NOT NULL)),
    CONSTRAINT ar_leave_status_check CHECK (source <> 'leave' OR status IN ('excused', 'sick')),
    CONSTRAINT ar_system_check CHECK (source <> 'system' OR status = 'absent'),
    CONSTRAINT ar_late_check CHECK (late_minutes IS NULL OR (status = 'late' AND late_minutes >= 1)),
    CONSTRAINT ar_geo_check CHECK (
        (latitude IS NULL) = (longitude IS NULL)
        AND (latitude IS NULL OR (latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180))
    ),
    CONSTRAINT fk_ar_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ar_semester FOREIGN KEY (semester_id, school_id)
        REFERENCES semesters (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ar_class FOREIGN KEY (class_id, school_id)
        REFERENCES classes (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ar_selfie FOREIGN KEY (selfie_media_id, school_id)
        REFERENCES media_files (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_ar_leave FOREIGN KEY (leave_request_id, school_id)
        REFERENCES leave_requests (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_ar_class_date  ON attendance_records (class_id, attendance_date);
CREATE INDEX ix_ar_school_date ON attendance_records (school_id, attendance_date, status);
CREATE INDEX ix_ar_leave       ON attendance_records (leave_request_id) WHERE leave_request_id IS NOT NULL;

CREATE TRIGGER trg_attendance_records_updated_at BEFORE UPDATE ON attendance_records
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- riwayat koreksi manual oleh admin
CREATE TABLE attendance_record_logs (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    school_id       uuid         NOT NULL,
    student_id      uuid         NOT NULL,
    attendance_date date         NOT NULL,
    action          varchar(10)  NOT NULL,                -- create | update | delete | leave
    old_status      varchar(10),
    new_status      varchar(10),
    reason          text         NOT NULL,
    changed_by      uuid         NOT NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT arl_action_check CHECK (action IN ('create', 'update', 'delete', 'leave')),
    CONSTRAINT fk_arl_student FOREIGN KEY (student_id, school_id)
        REFERENCES students (id, school_id) ON DELETE RESTRICT,
    CONSTRAINT fk_arl_user FOREIGN KEY (changed_by, school_id)
        REFERENCES users (id, school_id) ON DELETE RESTRICT
);

CREATE INDEX ix_arl_student_date ON attendance_record_logs (student_id, attendance_date);

-- hari yang sudah ditutup (alpa sudah dibuat); membuat job idempotent
CREATE TABLE attendance_day_closures (
    school_id        uuid        NOT NULL REFERENCES schools(id) ON DELETE CASCADE,
    attendance_date  date        NOT NULL,
    closed_at        timestamptz NOT NULL DEFAULT now(),
    absent_generated integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (school_id, attendance_date)
);
