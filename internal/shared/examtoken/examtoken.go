// Package examtoken menghitung token masuk ujian dari rahasia dan waktu (HMAC-SHA256), sehingga
// token tidak perlu disimpan dan bisa berganti otomatis tanpa job.
package examtoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"strings"
	"time"
)

// alphabet: 32 karakter tanpa yang membingungkan (0, O, 1, I). 256 habis dibagi 32 → tanpa bias.
const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// SecretSize adalah panjang rahasia penurun token (byte).
const SecretSize = 32

// NewSecret membuat rahasia acak baru (mengganti rahasia = token baru).
func NewSecret() ([]byte, error) {
	b := make([]byte, SecretSize)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// TokenAt menghitung token yang berlaku pada waktu t. rotateMinutes nil berarti token tetap.
func TokenAt(secret []byte, length int, rotateMinutes *int, t time.Time) string {
	var counter uint64
	if rotateMinutes != nil && *rotateMinutes > 0 {
		step := uint64(*rotateMinutes) * 60
		counter = uint64(t.Unix()) / step
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)

	mac := hmac.New(sha256.New, secret)
	mac.Write(buf[:])
	sum := mac.Sum(nil)

	if length > len(sum) {
		length = len(sum)
	}
	out := make([]byte, length)
	for i := range out {
		out[i] = alphabet[sum[i]%32]
	}
	return string(out)
}

// Verify menerima token periode saat ini dan satu periode sebelumnya, supaya siswa yang mengetik
// tepat saat token berganti tidak ditolak. Input tidak peka huruf besar/kecil.
func Verify(secret []byte, length int, rotateMinutes *int, input string, now time.Time) bool {
	input = strings.ToUpper(strings.TrimSpace(input))
	candidates := []string{TokenAt(secret, length, rotateMinutes, now)}
	if rotateMinutes != nil && *rotateMinutes > 0 {
		prev := now.Add(-time.Duration(*rotateMinutes) * time.Minute)
		candidates = append(candidates, TokenAt(secret, length, rotateMinutes, prev))
	}
	ok := false
	for _, c := range candidates {
		if subtle.ConstantTimeCompare([]byte(c), []byte(input)) == 1 {
			ok = true
		}
	}
	return ok
}

// SecondsLeft adalah sisa detik sebelum token berganti; 0 untuk token tetap.
func SecondsLeft(rotateMinutes *int, now time.Time) int {
	if rotateMinutes == nil || *rotateMinutes <= 0 {
		return 0
	}
	step := int64(*rotateMinutes) * 60
	return int(step - now.Unix()%step)
}
