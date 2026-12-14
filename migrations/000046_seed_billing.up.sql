-- Paket bawaan dengan harga sementara (placeholder); pemilik platform mengatur harga sebenarnya
-- lewat /platform/plans. Aturan kuantitas di limits (lihat billing.Limits).
INSERT INTO plans (product, code, name, description, billing_mode, price, limits) VALUES
    ('admin', 'admin-semester', 'Administrasi per Semester',
     'Pembagian tugas & jam mengajar, perangkat pembelajaran. Tarif tetap per sekolah per semester.',
     'semester', 750000, '{"quantity": "flat"}'),
    ('learning', 'learning-semester', 'Pembelajaran per Semester',
     'Presensi, izin, jadwal mengajar, jurnal. Per siswa aktif per semester, minimal 100 siswa.',
     'semester', 4000, '{"quantity": "active_students", "min_quantity": 100}'),
    ('exam', 'exam-per-participant', 'Ujian per Peserta',
     'Event ujian resmi, ditagih per peserta di awal.',
     'per_participant', 2000, '{"quantity": "participants"}');

-- Menu sekolah: Langganan & Tagihan (core, selalu terbuka).
INSERT INTO menus (code, name, type, path, icon, sort_order, is_system, product) VALUES
    ('billing', 'Langganan & Tagihan', 'page', '/billing', 'pi pi-wallet', 95, true, 'core');

-- Menu platform: paket harga, tagihan, dan langganan semua sekolah.
INSERT INTO menus (code, name, type, icon, sort_order, is_system, product) VALUES
    ('platform_billing', 'Penagihan Platform', 'group', 'pi pi-briefcase', 96, true, 'core');

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, v.code, v.name, 'page', v.path, v.icon, v.sort_order, true, 'core'
FROM menus p,
     (VALUES
        ('platform_plans',        'Paket & Harga',     '/platform/plans',        'pi pi-tags',      10),
        ('platform_invoices',     'Tagihan Sekolah',   '/platform/invoices',     'pi pi-receipt',   20),
        ('platform_entitlements', 'Langganan Sekolah', '/platform/entitlements', 'pi pi-key',       30)
     ) AS v(code, name, path, icon, sort_order)
WHERE p.code = 'platform_billing';

-- super_admin: semua menu penagihan; school_admin: melihat dan mengajukan langganan sekolahnya.
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, v.can_view, v.can_create, v.can_update, v.can_delete
FROM (VALUES
        ('super_admin',  'billing',               true, true, true,  true),
        ('super_admin',  'platform_plans',        true, true, true,  true),
        ('super_admin',  'platform_invoices',     true, true, true,  true),
        ('super_admin',  'platform_entitlements', true, true, true,  true),
        ('school_admin', 'billing',               true, true, false, false)
     ) AS v(role_code, menu_code, can_view, can_create, can_update, can_delete)
JOIN roles r ON r.code = v.role_code AND r.school_id IS NULL
JOIN menus m ON m.code = v.menu_code;
