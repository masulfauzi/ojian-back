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
