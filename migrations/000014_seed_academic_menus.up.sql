-- Menu dan hak akses modul akademik. Setiap menu baru harus diberi hak akses secara eksplisit.
INSERT INTO menus (code, name, type, icon, sort_order, is_system) VALUES
    ('academic', 'Akademik', 'group', 'pi pi-book', 50, true);

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true
FROM menus p,
     (VALUES
        ('academic_years', 'Tahun Pelajaran & Semester', '/academic-years', 'pi pi-calendar', 10),
        ('classes',        'Kelas',                      '/classes',        'pi pi-sitemap',  20),
        ('students',       'Siswa',                      '/students',       'pi pi-id-card',  30)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'academic';

-- super_admin dan school_admin: akses penuh
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code IN ('super_admin', 'school_admin')
  AND m.code IN ('academic_years', 'classes', 'students');

-- guru: hanya melihat kelas dan siswa
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, false, false, false
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code = 'teacher'
  AND m.code IN ('classes', 'students');
