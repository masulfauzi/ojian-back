package date

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSONAndScan(t *testing.T) {
	d := MustParse("2026-07-13")
	b, err := json.Marshal(struct{ D Date }{d})
	require.NoError(t, err)
	assert.JSONEq(t, `{"D":"2026-07-13"}`, string(b))

	var back struct{ D Date }
	require.NoError(t, json.Unmarshal(b, &back))
	assert.True(t, back.D.Equal(d))

	var scanned Date
	require.NoError(t, scanned.Scan(time.Date(2026, 7, 13, 0, 0, 0, 0, time.Local)))
	assert.Equal(t, "2026-07-13", scanned.String())

	v, err := d.Value()
	require.NoError(t, err)
	assert.Equal(t, "2026-07-13", v)

	_, err = Parse("13-07-2026")
	assert.Error(t, err)
}
