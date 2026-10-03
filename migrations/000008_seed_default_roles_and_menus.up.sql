-- Data sistem: role standar, menu awal, dan hak akses awal.
-- Jangan menyimpan user/password di migrasi; admin pertama dibuat lewat cmd/seed.

-- Role sistem
INSERT INTO roles (code, name, description, is_system) VALUES
    ('super_admin',  'Super Admin',   'Mengelola seluruh platform', true),
    ('school_admin', 'Admin Sekolah', 'Mengelola satu sekolah',     true),
    ('teacher',      'Guru',          'Pengajar dan pembuat soal',  true),
    ('student',      'Siswa',         'Peserta ujian',              true);

-- Menu
INSERT INTO menus (code, name, type, path, icon, sort_order, is_system) VALUES
    ('dashboard', 'Dashboard', 'page', '/dashboard', 'pi pi-home', 10, true);

INSERT INTO menus (code, name, type, icon, sort_order, is_system) VALUES
    ('master', 'Manajemen', 'group', 'pi pi-cog', 90, true);

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true
FROM menus p,
     (VALUES
        ('schools', 'Sekolah',          '/schools', 'pi pi-building', 10),
        ('users',   'Pengguna',         '/users',   'pi pi-users',    20),
        ('roles',   'Role & Hak Akses', '/roles',   'pi pi-shield',   30),
        ('menus',   'Menu',             '/menus',   'pi pi-bars',     40)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'master';

-- super_admin: semua halaman, akses penuh
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.code = 'super_admin' AND r.school_id IS NULL AND m.type = 'page';

-- school_admin: dashboard, pengguna, role (dalam sekolahnya)
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.code = 'school_admin' AND r.school_id IS NULL
  AND m.code IN ('dashboard', 'users', 'roles');

-- school_admin: profil sekolahnya sendiri (lihat + ubah; tambah/hapus sekolah hanya platform)
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, false, true, false
FROM roles r CROSS JOIN menus m
WHERE r.code = 'school_admin' AND r.school_id IS NULL AND m.code = 'schools';

-- guru dan siswa: dashboard saja (hanya lihat)
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, false, false, false
FROM roles r CROSS JOIN menus m
WHERE r.code IN ('teacher', 'student') AND r.school_id IS NULL
  AND m.code = 'dashboard';
