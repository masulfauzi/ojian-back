DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus
                  WHERE code IN ('exams', 'exam_schedules', 'exam_monitor', 'exam_results', 'my_exams'));

DELETE FROM menus WHERE code IN ('exams', 'exam_schedules', 'exam_monitor', 'exam_results', 'my_exams');
