-- Membalik 000055. Bila role pimpinan masih dipegang pengguna, migrasi berhenti tanpa mengubah apa pun:
-- mencabutnya diam-diam dapat membuat akun kehilangan satu-satunya role atau role default-nya. Cabut
-- kedua role lewat halaman Pengguna, `migrate force 55`, lalu ulangi `migrate down 1`.
-- Perubahan matriks hak akses kedua role oleh platform ikut hilang; up mengembalikan matriks bawaan.
DO $$
DECLARE
    used bigint;
BEGIN
    SELECT count(DISTINCT ur.user_id) INTO used
    FROM user_roles ur
    JOIN roles r ON r.id = ur.role_id
    WHERE r.school_id IS NULL AND r.code IN ('principal', 'vice_principal_curriculum');

    IF used > 0 THEN
        RAISE EXCEPTION 'Rollback 000055 dihentikan: role Kepala Sekolah/Wakasek Kurikulum masih dipegang % pengguna', used
            USING HINT = 'Cabut role tersebut dari pengguna, jalankan migrate force 55, lalu migrate down 1 lagi.';
    END IF;
END $$;

-- role_menus ikut terhapus (ON DELETE CASCADE).
DELETE FROM roles
WHERE school_id IS NULL AND code IN ('principal', 'vice_principal_curriculum');
