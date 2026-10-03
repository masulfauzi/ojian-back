package examtoken

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokens(t *testing.T) {
	secret, err := NewSecret()
	require.NoError(t, err)
	at := time.Date(2026, 7, 13, 7, 0, 30, 0, time.UTC)

	// token tetap: sama sepanjang waktu
	fixed := TokenAt(secret, 6, nil, at)
	assert.Len(t, fixed, 6)
	assert.Equal(t, fixed, TokenAt(secret, 6, nil, at.Add(48*time.Hour)))
	assert.True(t, Verify(secret, 6, nil, strings.ToLower(fixed), at.Add(time.Hour)), "huruf kecil diterima")
	assert.Zero(t, SecondsLeft(nil, at))
	for _, c := range fixed {
		assert.NotContains(t, "0O1I", string(c))
	}

	// token berganti tiap 5 menit, periode sebelumnya masih diterima
	five := 5
	cur := TokenAt(secret, 6, &five, at)
	next := TokenAt(secret, 6, &five, at.Add(5*time.Minute))
	assert.NotEqual(t, cur, next)
	assert.True(t, Verify(secret, 6, &five, cur, at.Add(5*time.Minute)), "toleransi satu periode")
	assert.False(t, Verify(secret, 6, &five, cur, at.Add(10*time.Minute)), "dua periode lalu ditolak")
	assert.False(t, Verify(secret, 6, &five, "AAAAAA", at))
	assert.Equal(t, 300-30, SecondsLeft(&five, at))

	// rahasia lain → token lain
	other, _ := NewSecret()
	assert.NotEqual(t, fixed, TokenAt(other, 6, nil, at))
}
