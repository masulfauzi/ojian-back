// Package enrolment berisi aturan SQL bersama: sejak tanggal berapa seorang siswa wajib presensi.
package enrolment

// RequiredSince adalah ekspresi SQL tanggal pertama siswa wajib presensi: sehari setelah (menurut zona
// waktu sekolah) sekolah terdaftar, data siswa dibuat, dan siswa masuk kelas pada semester itu — mana
// yang paling akhir. Hari pendaftaran sendiri tidak wajib karena jendela presensi pagi bisa sudah
// berjalan atau lewat; presensi yang tetap dilakukan hari itu dihitung seperti biasa. Hari sebelum
// tanggal ini tanpa baris presensi bukan alpa.
//
// Alias yang harus ada di query: sc = schools, s = students, cs = class_students. students.admission_date
// tidak dipakai karena opsional dan diisi manual.
const RequiredSince = `((greatest(sc.created_at, s.created_at, cs.created_at) AT TIME ZONE sc.timezone)::date + 1)`

// RecordRequired adalah ekspresi SQL boolean: apakah siswa wajib presensi pada tanggal baris presensi
// ar (alias attendance_records), sehingga menghapus isinya pada hari yang sudah ditutup menyisakan alpa.
//
// Aturannya sama dengan RequiredSince, kecuali bila siswa dikeluarkan dari kelas (lalu mungkin
// dimasukkan lagi): created_at keanggotaan hilang atau menjadi baru, padahal baris presensi hanya bisa
// dibuat selama siswa berkelas. Baris yang lebih tua dari keanggotaan sekarang berarti berasal dari
// keanggotaan sebelumnya; awalnya diperkirakan dari baris presensi pertama siswa yang ditulis pada
// semester itu (paling cepat sama dengan waktu masuk kelas, jadi tidak pernah menambah alpa palsu).
const RecordRequired = `(
	SELECT ar.attendance_date >= (greatest(rsc.created_at, rs.created_at,
	           CASE WHEN rcs.created_at <= ar.created_at THEN rcs.created_at
	                ELSE (SELECT min(p.created_at) FROM attendance_records p
	                      WHERE p.student_id = ar.student_id AND p.semester_id = ar.semester_id)
	           END) AT TIME ZONE rsc.timezone)::date + 1
	FROM students rs
	JOIN schools rsc ON rsc.id = rs.school_id
	LEFT JOIN class_students rcs ON rcs.student_id = rs.id AND rcs.semester_id = ar.semester_id
	WHERE rs.id = ar.student_id)`
