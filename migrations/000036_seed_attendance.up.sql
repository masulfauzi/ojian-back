-- Role, menu, dan hak akses presensi (bagian 8).
-- role sistem baru
INSERT INTO roles (code, name, description, is_system) VALUES
    ('attendance_admin', 'Admin Presensi', 'Mengelola presensi dan persetujuan izin siswa', true);

-- menu presensi
INSERT INTO menus (code, name, type, icon, sort_order, is_system) VALUES
    ('attendance', 'Presensi', 'group', 'pi pi-check-square', 70, true);

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true
FROM menus p,
     (VALUES
        ('my_attendance',       'Presensi Saya',       '/my-attendance',       'pi pi-camera',      10),
        ('my_leaves',           'Izin Saya',           '/my-leaves',           'pi pi-file',        20),
        ('attendance_records',  'Data Presensi',       '/attendance',          'pi pi-list',        30),
        ('attendance_leaves',   'Persetujuan Izin',    '/attendance/leaves',   'pi pi-inbox',       40),
        ('attendance_reports',  'Rekap Presensi',      '/attendance/reports',  'pi pi-chart-line',  50),
        ('attendance_settings', 'Pengaturan Presensi', '/attendance/settings', 'pi pi-sliders-h',   60)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'attendance';

-- hari libur berada di kalender akademik
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, 'school_holidays', 'Hari Libur', 'page', '/holidays', 'pi pi-calendar-times', 25, true
FROM menus p WHERE p.code = 'academic';

-- super_admin dan school_admin: akses penuh ke menu pengelolaan
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code IN ('super_admin', 'school_admin')
  AND m.code IN ('attendance_records', 'attendance_leaves', 'attendance_reports',
                 'attendance_settings', 'school_holidays');

-- admin presensi, guru, dan siswa
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('attendance_admin', 'dashboard',           true, false, false, false),
        ('attendance_admin', 'attendance_records',  true, true,  true,  true),
        ('attendance_admin', 'attendance_leaves',   true, false, true,  false),
        ('attendance_admin', 'attendance_reports',  true, false, false, false),
        ('attendance_admin', 'attendance_settings', true, false, false, false),
        ('attendance_admin', 'school_holidays',     true, true,  true,  true),
        ('teacher',          'attendance_reports',  true, false, false, false),
        ('student',          'my_attendance',       true, true,  false, false),
        ('student',          'my_leaves',           true, true,  true,  false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
