DELETE FROM role_menus WHERE menu_id IN (
    SELECT id FROM menus WHERE code IN ('billing', 'platform_plans', 'platform_invoices', 'platform_entitlements'));
DELETE FROM menus WHERE code IN ('billing', 'platform_plans', 'platform_invoices', 'platform_entitlements');
DELETE FROM menus WHERE code = 'platform_billing';
DELETE FROM plans WHERE code IN ('admin-semester', 'learning-semester', 'exam-per-participant');
