package database

import (
	"context"

	"gorm.io/gorm"
)

type txKey struct{}

// WithTx menyimpan transaksi di context agar repository yang dipanggil di dalamnya ikut
// memakai transaksi yang sama.
func WithTx(ctx context.Context, tx *gorm.DB) context.Context {
	return context.WithValue(ctx, txKey{}, tx)
}

// Conn mengembalikan transaksi aktif dari context bila ada, selain itu koneksi biasa.
// Repository memakai fungsi ini (bukan db.WithContext langsung) agar bisa ikut dalam
// transaksi lintas modul yang dijalankan lewat Transactor.
func Conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

// Transactor menjalankan beberapa operasi (bisa lintas modul) dalam satu transaksi.
type Transactor struct {
	db *gorm.DB
}

func NewTransactor(db *gorm.DB) Transactor {
	return Transactor{db: db}
}

// Do menjalankan fn dalam transaksi; error dari fn membatalkan seluruh perubahan.
func (t Transactor) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	return Conn(ctx, t.db).Transaction(func(tx *gorm.DB) error {
		return fn(WithTx(ctx, tx))
	})
}
