package idtime

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNames(t *testing.T) {
	d := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "Senin, 19 Oktober 2026", LongDate(d))
	assert.Equal(t, "Minggu", DayName(ISODow(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC))))
	assert.Equal(t, "Agustus", MonthName(time.August))
	assert.Equal(t, "", DayName(8))
}
