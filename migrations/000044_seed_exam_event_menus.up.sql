-- Menu event ujian (produk ujian) di bawah grup 'exam', sebelum paket ujian.
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, 'exam_events', 'Event Ujian', 'page', '/exam-events', 'pi pi-calendar', 15, true, 'exam'
FROM menus p
WHERE p.code = 'exam';

-- super_admin dan school_admin: akses penuh (aktivasi manual tetap hanya untuk pengguna platform);
-- guru: melihat event untuk memilih event saat membuat jadwal.
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('super_admin',  true, true,  true,  true),
        ('school_admin', true, true,  true,  true),
        ('teacher',      true, false, false, false)
     ) AS v(role_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = 'exam_events';
