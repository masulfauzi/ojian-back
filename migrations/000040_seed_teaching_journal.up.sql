-- Menu Pembelajaran (jurnal dan jadwal mengajar) dan hak aksesnya.
INSERT INTO menus (code, name, type, icon, sort_order, is_system) VALUES
    ('teaching', 'Pembelajaran', 'group', 'pi pi-briefcase', 80, true);

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true
FROM menus p,
     (VALUES
        ('my_journals',        'Jurnal Mengajar',   '/journals',         'pi pi-book',      10),
        ('my_schedule',        'Jadwal Mengajar',   '/my-schedule',      'pi pi-calendar',  20),
        ('journal_reports',    'Rekap Jurnal',      '/journal-reports',  'pi pi-chart-bar', 30),
        ('teaching_schedules', 'Jadwal Guru',       '/schedules',        'pi pi-table',     40),
        ('journal_settings',   'Pengaturan Jurnal', '/journal-settings', 'pi pi-cog',       50)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'teaching';

INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('teacher',      'my_journals',        true, true,  true,  true),
        ('teacher',      'my_schedule',        true, true,  true,  true),
        ('school_admin', 'journal_reports',    true, false, false, false),
        ('school_admin', 'teaching_schedules', true, true,  true,  true),
        ('school_admin', 'journal_settings',   true, false, true,  false),
        ('super_admin',  'journal_reports',    true, false, false, false),
        ('super_admin',  'teaching_schedules', true, true,  true,  true),
        ('super_admin',  'journal_settings',   true, false, true,  false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
