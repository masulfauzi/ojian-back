-- Role sistem pimpinan: Kepala Sekolah (principal) dan Wakasek Kurikulum (vice_principal_curriculum)
-- beserta hak aksesnya (rencana role pimpinan §3). Verifikasi perangkat tetap satu tahap.

-- Aturan data aplikasi memakai kode role, jadi kode ini tidak boleh dipakai role lain. Migrasi berhenti
-- (tanpa mengubah apa pun) bila sudah ada; role kustom sekolah tidak diubah otomatis. Penyelesaian: ganti
-- kode role tersebut, `migrate force 54`, lalu jalankan ulang `migrate up`.
DO $$
DECLARE
    clash text;
BEGIN
    SELECT string_agg(format('%s (role %s, sekolah %s)', r.code, r.id, COALESCE(s.name || ' / ' || s.id, '-')),
                      '; ' ORDER BY r.code, r.id)
    INTO clash
    FROM roles r
    LEFT JOIN schools s ON s.id = r.school_id
    WHERE r.code IN ('principal', 'vice_principal_curriculum');

    IF clash IS NOT NULL THEN
        RAISE EXCEPTION 'Migrasi 000055 dihentikan: kode role principal/vice_principal_curriculum sudah dipakai: %', clash
            USING HINT = 'Ganti kode role tersebut, jalankan migrate force 54, lalu migrate up lagi.';
    END IF;
END $$;

INSERT INTO roles (code, name, description, is_system) VALUES
    ('principal', 'Kepala Sekolah',
     'Melihat laporan seluruh sekolah dan memverifikasi perangkat pembelajaran', true),
    ('vice_principal_curriculum', 'Wakasek Kurikulum',
     'Mengatur pembagian jam mengajar dan memverifikasi perangkat pembelajaran', true);

INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('principal', 'dashboard',            true, false, false, false),
        ('principal', 'academic_years',       true, false, false, false),
        ('principal', 'classes',              true, false, false, false),
        ('principal', 'subjects',             true, false, false, false),
        ('principal', 'students',             true, false, false, false),
        ('principal', 'curriculum_structure', true, false, false, false),
        ('principal', 'teaching_assignments', true, false, false, false),
        ('principal', 'additional_duties',    true, false, false, false),
        ('principal', 'workload_recap',       true, false, false, false),
        ('principal', 'learning_doc_types',   true, false, false, false),
        ('principal', 'learning_doc_review',  true, false, true,  false),
        ('principal', 'learning_doc_recap',   true, false, false, false),
        ('principal', 'teaching_schedules',   true, false, false, false),
        ('principal', 'journal_reports',      true, false, false, false),
        ('principal', 'attendance_reports',   true, false, false, false),
        ('principal', 'exam_events',          true, false, false, false),
        ('principal', 'exam_schedules',       true, false, false, false),
        ('principal', 'exam_results',         true, false, false, false),
        ('vice_principal_curriculum', 'dashboard',            true, false, false, false),
        ('vice_principal_curriculum', 'academic_years',       true, false, false, false),
        ('vice_principal_curriculum', 'classes',              true, false, false, false),
        ('vice_principal_curriculum', 'subjects',             true, false, false, false),
        ('vice_principal_curriculum', 'curriculum_structure', true, true,  true,  true),
        ('vice_principal_curriculum', 'teaching_assignments', true, true,  true,  true),
        ('vice_principal_curriculum', 'additional_duties',    true, true,  true,  true),
        ('vice_principal_curriculum', 'workload_recap',       true, false, true,  false),
        ('vice_principal_curriculum', 'learning_doc_types',   true, true,  true,  true),
        ('vice_principal_curriculum', 'learning_doc_review',  true, false, true,  false),
        ('vice_principal_curriculum', 'learning_doc_recap',   true, false, false, false),
        ('vice_principal_curriculum', 'teaching_schedules',   true, true,  true,  true),
        ('vice_principal_curriculum', 'journal_reports',      true, false, false, false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
