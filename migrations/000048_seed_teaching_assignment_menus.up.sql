-- Menu Administrasi (produk 'admin'): struktur kurikulum, pembagian tugas mengajar, tugas tambahan,
-- rekap beban mengajar, dan tugas mengajar milik guru.
INSERT INTO menus (code, name, type, icon, sort_order, is_system, product) VALUES
    ('administration', 'Administrasi', 'group', 'pi pi-folder', 85, true, 'admin');

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true, 'admin'
FROM menus p,
     (VALUES
        ('curriculum_structure', 'Struktur Kurikulum',       '/curriculum-structure', 'pi pi-sitemap',   10),
        ('teaching_assignments', 'Pembagian Tugas Mengajar', '/teaching-assignments', 'pi pi-users',     20),
        ('additional_duties',    'Tugas Tambahan',           '/additional-duties',    'pi pi-id-card',   30),
        ('workload_recap',       'Rekap Beban Mengajar',     '/workload-recap',       'pi pi-chart-bar', 40),
        ('my_teaching_load',     'Tugas Mengajar Saya',      '/my-teaching-load',     'pi pi-user',      50)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'administration';

-- school_admin dan super_admin: penuh; teacher: melihat tugas dan beban mengajarnya sendiri.
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('school_admin', 'curriculum_structure', true, true,  true,  true),
        ('school_admin', 'teaching_assignments', true, true,  true,  true),
        ('school_admin', 'additional_duties',    true, true,  true,  true),
        ('school_admin', 'workload_recap',       true, false, true,  false),
        ('super_admin',  'curriculum_structure', true, true,  true,  true),
        ('super_admin',  'teaching_assignments', true, true,  true,  true),
        ('super_admin',  'additional_duties',    true, true,  true,  true),
        ('super_admin',  'workload_recap',       true, false, true,  false),
        ('teacher',      'my_teaching_load',     true, false, false, false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
