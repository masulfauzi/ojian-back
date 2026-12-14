-- Audit log (rencana SaaS §7 butir 3): jejak perubahan penting (pelunasan, langganan, paket, event
-- ujian, nilai, penugasan, verifikasi dokumen, hak akses, impersonasi). Hanya boleh ditambah:
-- trigger menolak UPDATE, DELETE, dan TRUNCATE.
--
-- Tanpa FK ke schools/users agar jejak tetap utuh walau data induk dihapus. actor_user_id NULL
-- berarti aksi sistem (job berkala), actor_role = 'system'.
CREATE TABLE audit_logs (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    school_id            uuid,                                  -- NULL = aksi level platform
    actor_user_id        uuid,
    actor_role           varchar(50)  NOT NULL,
    impersonator_user_id uuid,                                  -- pengguna platform yang menyamar
    action               varchar(80)  NOT NULL,                 -- mis. invoice.mark_paid
    entity_type          varchar(50)  NOT NULL,
    entity_id            varchar(100),
    changes              jsonb        NOT NULL DEFAULT '{}'::jsonb,
    ip                   varchar(64),
    user_agent           varchar(500),
    request_id           varchar(100),
    created_at           timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT al_action_check CHECK (action ~ '^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$'),
    CONSTRAINT al_actor_check CHECK (actor_user_id IS NOT NULL OR actor_role = 'system')
);

CREATE INDEX ix_al_school_created ON audit_logs (school_id, created_at DESC);
CREATE INDEX ix_al_entity ON audit_logs (entity_type, entity_id);
CREATE INDEX ix_al_actor_created ON audit_logs (actor_user_id, created_at DESC);
CREATE INDEX ix_al_impersonator ON audit_logs (impersonator_user_id, created_at DESC)
    WHERE impersonator_user_id IS NOT NULL;
CREATE INDEX ix_al_created ON audit_logs (created_at DESC);

CREATE OR REPLACE FUNCTION guard_audit_logs_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'Audit log hanya boleh ditambah (% ditolak)', TG_OP USING ERRCODE = 'AU001';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_audit_logs_append_only BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION guard_audit_logs_append_only();
CREATE TRIGGER trg_audit_logs_no_truncate BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION guard_audit_logs_append_only();
