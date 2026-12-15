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
