package ratelimit

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestLimiter(t *testing.T) {
	now := time.Now()
	l := New(2, time.Minute)
	l.now = func() time.Time { return now }

	assert.False(t, l.Exceeded("a"))
	l.Hit("a")
	l.Hit("a")
	assert.True(t, l.Exceeded("a"))
	assert.False(t, l.Exceeded("b"), "kunci lain terpisah")

	now = now.Add(61 * time.Second)
	assert.False(t, l.Exceeded("a"), "jendela baru")
}
