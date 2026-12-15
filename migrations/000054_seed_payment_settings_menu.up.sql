-- Konsol Platform: halaman Pengaturan Pembayaran (instruksi transfer manual) di grup Penagihan
-- Platform; produk core, hanya super_admin (lihat dan ubah).
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system, product)
SELECT p.id, 'platform_payment_settings', 'Pengaturan Pembayaran', 'page', '/platform/payment-settings',
       'pi pi-credit-card', 40, true, 'core'
FROM menus p
WHERE p.code = 'platform_billing';

INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, false, true, false
FROM roles r
JOIN menus m ON m.code = 'platform_payment_settings'
WHERE r.code = 'super_admin' AND r.school_id IS NULL;
