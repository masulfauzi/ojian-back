package database

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStringArrayRoundTrip(t *testing.T) {
	in := StringArray{"basis data", `kutip "ganda"`, `garis\miring`, "koma,di,dalam"}
	v, err := in.Value()
	require.NoError(t, err)

	var out StringArray
	require.NoError(t, out.Scan(v))
	assert.Equal(t, in, out)

	require.NoError(t, out.Scan("{}"))
	assert.Empty(t, out)
	require.NoError(t, out.Scan([]byte("{sql,go}")))
	assert.Equal(t, StringArray{"sql", "go"}, out)
}

func TestJSON(t *testing.T) {
	var j JSON
	require.NoError(t, j.Scan([]byte(`{"a":1}`)))
	b, err := j.MarshalJSON()
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":1}`, string(b))
	v, _ := JSON(nil).Value()
	assert.Nil(t, v)
}
