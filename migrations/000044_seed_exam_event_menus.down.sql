DELETE FROM role_menus WHERE menu_id IN (SELECT id FROM menus WHERE code = 'exam_events');
DELETE FROM menus WHERE code = 'exam_events';
