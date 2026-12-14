// Package product berisi kode produk SaaS (lihat rencana SaaS §2). Kode ini dipakai
// kolom menus.product dan nantinya entitlement; nilainya harus sama dengan CHECK di database.
package product

const (
	// Core gratis dan selalu aktif: auth, sekolah, pengguna, role, menu, akademik, siswa,
	// kelas, mapel, kalender, media.
	Core = "core"
	// Admin adalah produk Administrasi: pembagian tugas & jam mengajar, perangkat pembelajaran.
	Admin = "admin"
	// Learning adalah produk Pembelajaran: presensi, izin, jadwal mengajar, jurnal mengajar.
	Learning = "learning"
	// Exam adalah produk Ujian: bank soal, paket, jadwal, pengerjaan, penilaian, pengawasan.
	Exam = "exam"
)

// All adalah seluruh kode produk yang sah, berurutan.
var All = []string{Core, Admin, Learning, Exam}

// Valid bernilai true bila code adalah kode produk yang dikenal.
func Valid(code string) bool {
	switch code {
	case Core, Admin, Learning, Exam:
		return true
	}
	return false
}

// IsPaid bernilai true untuk produk berbayar (selain Core).
func IsPaid(code string) bool {
	return Valid(code) && code != Core
}
