-- Membalik 000048: hak akses, lalu menu (menu buatan pengguna di grup administration dilepas ke akar).
DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('curriculum_structure', 'teaching_assignments',
                  'additional_duties', 'workload_recap', 'my_teaching_load'));

UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code = 'administration')
  AND code NOT IN ('curriculum_structure', 'teaching_assignments', 'additional_duties', 'workload_recap',
                   'my_teaching_load');

DELETE FROM menus WHERE code IN ('curriculum_structure', 'teaching_assignments', 'additional_duties',
                                 'workload_recap', 'my_teaching_load');
DELETE FROM menus WHERE code = 'administration';
