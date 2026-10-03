DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('academic_years', 'classes', 'students'));

-- Menu buatan pengguna di bawah grup academic dilepas ke akar agar grup bisa dihapus.
UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code = 'academic')
  AND code NOT IN ('academic_years', 'classes', 'students');

DELETE FROM menus WHERE code IN ('academic_years', 'classes', 'students');
DELETE FROM menus WHERE code = 'academic';
