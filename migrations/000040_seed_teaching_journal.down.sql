-- Membalik 000040: hak akses, lalu menu (menu buatan pengguna di grup teaching dilepas ke akar).
DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('my_journals', 'my_schedule', 'journal_reports',
                  'teaching_schedules', 'journal_settings'));

UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code = 'teaching')
  AND code NOT IN ('my_journals', 'my_schedule', 'journal_reports', 'teaching_schedules', 'journal_settings');

DELETE FROM menus WHERE code IN ('my_journals', 'my_schedule', 'journal_reports', 'teaching_schedules', 'journal_settings');
DELETE FROM menus WHERE code = 'teaching';
