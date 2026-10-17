-- Membalik 000036: hak akses, pemberian role admin presensi, menu, lalu role.
DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('my_attendance', 'my_leaves', 'attendance_records',
                  'attendance_leaves', 'attendance_reports', 'attendance_settings', 'school_holidays'))
   OR role_id IN (SELECT id FROM roles WHERE school_id IS NULL AND code = 'attendance_admin');

DELETE FROM user_roles
WHERE role_id IN (SELECT id FROM roles WHERE school_id IS NULL AND code = 'attendance_admin');

-- Menu buatan pengguna di bawah grup attendance dilepas ke akar agar grup bisa dihapus.
UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code = 'attendance')
  AND code NOT IN ('my_attendance', 'my_leaves', 'attendance_records', 'attendance_leaves',
                   'attendance_reports', 'attendance_settings');

DELETE FROM menus WHERE code IN ('my_attendance', 'my_leaves', 'attendance_records', 'attendance_leaves',
                                 'attendance_reports', 'attendance_settings', 'school_holidays');
DELETE FROM menus WHERE code = 'attendance';
DELETE FROM roles WHERE school_id IS NULL AND code = 'attendance_admin';
