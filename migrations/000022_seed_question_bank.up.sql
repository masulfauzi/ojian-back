-- Jenis soal: semua dimasukkan, hanya yang sudah punya grader yang aktif (tahap 1 + 2).
INSERT INTO question_types (code, name, grading, is_active, sort_order) VALUES
    ('single_choice',    'Pilihan Ganda',                  'auto',   true,  10),
    ('multiple_choice',  'Pilihan Ganda Kompleks',         'auto',   true,  20),
    ('true_false',       'Benar/Salah',                    'auto',   true,  30),
    ('short_answer',     'Isian Singkat',                  'hybrid', true,  40),
    ('essay',            'Uraian',                         'manual', true,  50),
    ('true_false_group', 'Benar/Salah Majemuk',            'auto',   true,  60),
    ('matching',         'Menjodohkan',                    'auto',   true,  70),
    ('ordering',         'Mengurutkan',                    'auto',   true,  80),
    ('categorize',       'Pengelompokan',                  'auto',   true,  90),
    ('numeric',          'Isian Angka',                    'auto',   true,  100),
    ('fill_blank',       'Melengkapi Rumpang',             'hybrid', true,  110),
    ('hotspot',          'Klik Area pada Gambar',          'auto',   false, 120),
    ('file_upload',      'Unggah File',                    'manual', false, 130),
    ('code',             'Soal Koding',                    'auto',   false, 140)
-- jenis yang sudah dipakai soal tidak terhapus saat migrasi down, sehingga dilewati di sini
ON CONFLICT (code) DO NOTHING;

-- Menu: Mata Pelajaran (di grup Akademik) dan grup Ujian dengan Bank Soal.
INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, 'subjects', 'Mata Pelajaran', 'page', '/subjects', 'pi pi-bookmark', 40, true
FROM menus p WHERE p.code = 'academic';

INSERT INTO menus (code, name, type, icon, sort_order, is_system) VALUES
    ('exam', 'Ujian', 'group', 'pi pi-file-edit', 60, true);

INSERT INTO menus (parent_id, code, name, type, path, icon, sort_order, is_system)
SELECT p.id, 'question_bank', 'Bank Soal', 'page', '/question-bank', 'pi pi-database', 10, true
FROM menus p WHERE p.code = 'exam';

-- super_admin dan school_admin: akses penuh
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, true, true, true
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code IN ('super_admin', 'school_admin')
  AND m.code IN ('subjects', 'question_bank');

-- guru: melihat mata pelajaran, mengelola bank soal
INSERT INTO role_menus (role_id, menu_id, can_view, can_create, can_update, can_delete)
SELECT r.id, m.id, true, (m.code = 'question_bank'), (m.code = 'question_bank'), (m.code = 'question_bank')
FROM roles r CROSS JOIN menus m
WHERE r.school_id IS NULL AND r.code = 'teacher'
  AND m.code IN ('subjects', 'question_bank');
