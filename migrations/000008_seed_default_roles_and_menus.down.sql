-- Hak akses role sistem ikut terhapus lewat ON DELETE CASCADE, tetapi dihapus eksplisit agar jelas.
DELETE FROM role_menus
WHERE role_id IN (SELECT id FROM roles WHERE school_id IS NULL
                  AND code IN ('super_admin', 'school_admin', 'teacher', 'student'));

DELETE FROM menus WHERE code IN ('schools', 'users', 'roles', 'menus');
DELETE FROM menus WHERE code IN ('dashboard', 'master');

DELETE FROM roles WHERE school_id IS NULL
  AND code IN ('super_admin', 'school_admin', 'teacher', 'student');
