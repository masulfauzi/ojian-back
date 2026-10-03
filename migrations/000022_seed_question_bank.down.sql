DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('subjects', 'question_bank'));

-- Menu buatan pengguna di bawah grup exam dilepas ke akar agar grup bisa dihapus.
UPDATE menus SET parent_id = NULL
WHERE parent_id IN (SELECT id FROM menus WHERE code = 'exam')
  AND code <> 'question_bank';

DELETE FROM menus WHERE code IN ('subjects', 'question_bank');
DELETE FROM menus WHERE code = 'exam';

-- Jenis soal yang sudah dipakai soal tidak dapat dihapus (FK); hanya yang belum dipakai dihapus.
DELETE FROM question_types WHERE code NOT IN (SELECT DISTINCT type_code FROM questions);
