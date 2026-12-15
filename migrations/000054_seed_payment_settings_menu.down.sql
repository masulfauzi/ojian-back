DELETE FROM role_menus WHERE menu_id IN (SELECT id FROM menus WHERE code = 'platform_payment_settings');
DELETE FROM menus WHERE code = 'platform_payment_settings';
