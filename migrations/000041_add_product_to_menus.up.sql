-- Produk SaaS pemilik menu (rencana SaaS §2). Belum ditegakkan; dipakai frontend untuk gembok.
-- Nilai harus sama dengan internal/shared/product.
ALTER TABLE menus
    ADD COLUMN product varchar(10) NOT NULL DEFAULT 'core',
    ADD CONSTRAINT menus_product_check CHECK (product IN ('core','admin','learning','exam'));

-- Core: dashboard, manajemen (sekolah/pengguna/role/menu), akademik, siswa, kelas, mapel, libur.
-- Tetap 'core' lewat DEFAULT: dashboard, master, schools, users, roles, menus, academic,
-- academic_years, classes, students, subjects, school_holidays.

-- Pembelajaran: presensi, izin, jurnal, dan jadwal mengajar.
UPDATE menus SET product = 'learning'
WHERE code IN (
    'attendance', 'my_attendance', 'my_leaves', 'attendance_records', 'attendance_leaves',
    'attendance_reports', 'attendance_settings',
    'teaching', 'my_journals', 'my_schedule', 'journal_reports', 'teaching_schedules',
    'journal_settings'
);

-- Ujian: bank soal, paket, jadwal, pemantauan, hasil, ujian saya.
UPDATE menus SET product = 'exam'
WHERE code IN (
    'exam', 'question_bank', 'exams', 'exam_schedules', 'exam_monitor', 'exam_results', 'my_exams'
);
