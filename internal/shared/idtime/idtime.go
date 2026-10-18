// Package idtime berisi nama hari dan bulan bahasa Indonesia tanpa bergantung pada locale sistem.
package idtime

import (
	"strconv"
	"time"
)

// Nama hari dan bulan bahasa Indonesia, tanpa bergantung pada locale sistem.
var (
	dayNames   = [...]string{"", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu", "Minggu"}
	monthNames = [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli",
		"Agustus", "September", "Oktober", "November", "Desember"}
)

// DayName mengembalikan nama hari untuk hari ISO (1 Senin ... 7 Minggu).
func DayName(isoDow int) string {
	if isoDow < 1 || isoDow > 7 {
		return ""
	}
	return dayNames[isoDow]
}

// ISODow mengembalikan hari ISO dari tanggal.
func ISODow(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

// MonthName mengembalikan nama bulan (1..12).
func MonthName(m time.Month) string {
	if m < 1 || m > 12 {
		return ""
	}
	return monthNames[m]
}

// LongDate memformat "Senin, 19 Oktober 2026".
func LongDate(t time.Time) string {
	return DayName(ISODow(t)) + ", " + ShortDate(t)
}

// ShortDate memformat "19 Oktober 2026".
func ShortDate(t time.Time) string {
	return strconv.Itoa(t.Day()) + " " + MonthName(t.Month()) + " " + strconv.Itoa(t.Year())
}
