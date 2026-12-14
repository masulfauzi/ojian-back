-- Membalik 000050: hak akses lalu menu.
DELETE FROM role_menus
WHERE menu_id IN (SELECT id FROM menus WHERE code IN ('learning_doc_types', 'my_learning_docs',
                  'learning_doc_review', 'learning_doc_recap'));

DELETE FROM menus WHERE code IN ('learning_doc_types', 'my_learning_docs', 'learning_doc_review',
                                 'learning_doc_recap');
