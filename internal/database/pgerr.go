package database

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgCodeExclusionViolation adalah kode PostgreSQL untuk pelanggaran EXCLUDE constraint
// (mis. periode tanggal yang beririsan). GORM TranslateError tidak menerjemahkannya.
const pgCodeExclusionViolation = "23P01"

// IsExclusionViolation memeriksa apakah err berasal dari pelanggaran EXCLUDE constraint.
func IsExclusionViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgCodeExclusionViolation
}

// pgCodeLockedVersion adalah kode error kustom dari trigger penguncian versi soal.
const pgCodeLockedVersion = "QV001"

// IsLockedVersion memeriksa apakah err berasal dari trigger penguncian versi soal (QV001).
func IsLockedVersion(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgCodeLockedVersion
}

// pgCodeExamGuard adalah kode error kustom dari trigger penjaga paket dan jadwal ujian.
const pgCodeExamGuard = "EX001"

// ExamGuardMessage mengembalikan pesan trigger penjaga ujian (EX001), bila err berasal darinya.
func ExamGuardMessage(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgCodeExamGuard {
		return pgErr.Message, true
	}
	return "", false
}

// pgCodeJournalDate adalah kode error kustom trigger tanggal jurnal di luar semester.
const pgCodeJournalDate = "JR001"

// IsJournalDateGuard memeriksa apakah err berasal dari trigger guard_teaching_journals_date (JR001).
func IsJournalDateGuard(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgCodeJournalDate
}

// IsFKViolation memeriksa pelanggaran foreign key (23503) pada error yang belum diterjemahkan GORM.
func IsFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// pgCodeBillingGuard adalah kode error kustom trigger penjaga invoice (BL001).
const pgCodeBillingGuard = "BL001"

// BillingGuardMessage mengembalikan pesan trigger penjaga invoice (BL001), bila err berasal darinya.
func BillingGuardMessage(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgCodeBillingGuard {
		return pgErr.Message, true
	}
	return "", false
}
