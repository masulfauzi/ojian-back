-- Konsol platform (rencana SaaS §9): dasbor, daftar sekolah, kalender ujian lintas sekolah, dan
-- audit log; semuanya produk core dan hanya untuk super_admin. Sekolah: Audit Log sekolahnya sendiri
-- di grup Manajemen (school_admin dan super_admin hanya lihat).
INSERT INTO menus (code, name, type, icon, sort_order, is_system, product) VALUES
    ('platform_console', 'Konsol Platform', 'group', 'pi pi-globe', 93, true, 'core');

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true, 'core'
FROM menus p,
     (VALUES
        ('platform_dashboard',     'Dasbor Platform', '/platform/dashboard',     'pi pi-chart-bar', 10),
        ('platform_schools',       'Sekolah',         '/platform/schools',       'pi pi-building',  20),
        ('platform_exam_calendar', 'Kalender Ujian',  '/platform/exam-calendar', 'pi pi-calendar',  30),
        ('platform_audit_logs',    'Audit Log',       '/platform/audit-logs',    'pi pi-history',   40)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'platform_console';

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, 'audit_logs', 'Audit Log', 'page', '/audit-logs', 'pi pi-history', 50, true, 'core'
FROM menus p
WHERE p.code = 'master';

-- platform_schools: view = daftar/detail, update = aktif/nonaktif sekolah dan impersonasi.
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('super_admin',  'platform_dashboard',     true, false, false, false),
        ('super_admin',  'platform_schools',       true, false, true,  false),
        ('super_admin',  'platform_exam_calendar', true, false, false, false),
        ('super_admin',  'platform_audit_logs',    true, false, false, false),
        ('super_admin',  'audit_logs',             true, false, false, false),
        ('school_admin', 'audit_logs',             true, false, false, false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
