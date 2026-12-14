-- Menu perangkat pembelajaran (produk 'admin') di grup Administrasi.
-- Belum ada role sistem kepala sekolah/wakasek: verifikasi oleh school_admin; sekolah dapat
-- memberi menu learning_doc_review ke role buatannya sendiri (mis. Wakasek Kurikulum).
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true, 'admin'
FROM menus p,
     (VALUES
        ('learning_doc_types',  'Jenis Perangkat',      '/learning-doc-types',  'pi pi-list',         60),
        ('my_learning_docs',    'Perangkat Saya',       '/my-learning-docs',    'pi pi-upload',       70),
        ('learning_doc_review', 'Verifikasi Perangkat', '/learning-doc-review', 'pi pi-check-circle', 80),
        ('learning_doc_recap',  'Rekap Kelengkapan',    '/learning-doc-recap',  'pi pi-chart-pie',    90)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'administration';

INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('school_admin', 'learning_doc_types',  true, true,  true,  true),
        ('school_admin', 'learning_doc_review', true, false, true,  false),
        ('school_admin', 'learning_doc_recap',  true, false, false, false),
        ('super_admin',  'learning_doc_types',  true, true,  true,  true),
        ('super_admin',  'learning_doc_review', true, false, true,  false),
        ('super_admin',  'learning_doc_recap',  true, false, false, false),
        ('teacher',      'my_learning_docs',    true, true,  true,  true)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
