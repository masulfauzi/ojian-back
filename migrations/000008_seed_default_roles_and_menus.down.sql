-- Membalik data sistem dari migrasi up. Pemberian role sistem ke user (user_roles) ikut dicabut
-- karena FK user_roles.role_id bersifat RESTRICT; user-nya sendiri tidak dihapus.
DELETE FROM user_roles
WHERE role_id IN (SELECT id FROM roles WHERE school_id IS NULL
                  AND code IN ('super_admin', 'school_admin', 'teacher', 'student'));

-- Hak akses role sistem ikut terhapus lewat ON DELETE CASCADE, tetapi dihapus eksplisit agar jelas.
DELETE FROM role_menus
WHERE role_id IN (SELECT id FROM roles WHERE school_id IS NULL
                  AND code IN ('super_admin', 'school_admin', 'teacher', 'student'));

-- Menu buatan pengguna di bawah grup sistem dilepas ke akar agar grup bisa dihapus (FK RESTRICT).
UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code IN ('dashboard', 'master'))
  AND code NOT IN ('schools', 'users', 'roles', 'menus');

DELETE FROM menus WHERE code IN ('schools', 'users', 'roles', 'menus');
DELETE FROM menus WHERE code IN ('dashboard', 'master');

DELETE FROM roles WHERE school_id IS NULL
  AND code IN ('super_admin', 'school_admin', 'teacher', 'student');
