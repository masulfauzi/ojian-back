-- Membalik 000052: hak akses, halaman, lalu grup.
DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('platform_dashboard', 'platform_schools',
                  'platform_exam_calendar', 'platform_audit_logs', 'audit_logs'));

DELETE FROM menus WHERE code IN ('platform_dashboard', 'platform_schools', 'platform_exam_calendar',
                                 'platform_audit_logs', 'audit_logs');
DELETE FROM menus WHERE code = 'platform_console';
