-- Menu ujian (grup 'exam' dan 'question_bank' sudah dibuat di 000022) dan hak aksesnya.
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true
FROM menus p,
     (VALUES
        ('exams',          'Paket Ujian',      '/exams',          'pi pi-clipboard',     20),
        ('exam_schedules', 'Jadwal Ujian',     '/exam-schedules', 'pi pi-calendar-plus', 30),
        ('exam_monitor',   'Pemantauan Ujian', '/exam-monitor',   'pi pi-desktop',       40),
        ('exam_results',   'Hasil Ujian',      '/exam-results',   'pi pi-chart-bar',     50),
        ('my_exams',       'Ujian Saya',       '/my-exams',       'pi pi-pencil',        60)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'exam';

-- super_admin dan school_admin: akses penuh ke menu pengelolaan
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code IN ('super_admin', 'school_admin')
  AND m.code IN ('exams', 'exam_schedules', 'exam_monitor', 'exam_results');

-- guru dan siswa
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('teacher', 'exams',          true, true,  true,  true),
        ('teacher', 'exam_schedules', true, true,  true,  true),
        ('teacher', 'exam_monitor',   true, false, true,  false),
        ('teacher', 'exam_results',   true, false, true,  false),
        ('student', 'my_exams',       true, false, false, false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
