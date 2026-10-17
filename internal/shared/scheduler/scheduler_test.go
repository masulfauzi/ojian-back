package scheduler

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSchedulerRunsRecoversAndStops(t *testing.T) {
	var runs, panics atomic.Int32
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)),
		Job{Name: "hitung", Interval: 20 * time.Millisecond, Run: func(context.Context) error { runs.Add(1); return nil }},
		Job{Name: "panik", Interval: 20 * time.Millisecond, Run: func(context.Context) error { panics.Add(1); panic("x") }},
	)
	s.Start(context.Background())
	time.Sleep(200 * time.Millisecond)
	s.Stop()
	after := runs.Load()
	assert.GreaterOrEqual(t, after, int32(2), "job berjalan berulang")
	assert.GreaterOrEqual(t, panics.Load(), int32(2), "panic tidak menghentikan job")
	time.Sleep(60 * time.Millisecond)
	assert.Equal(t, after, runs.Load(), "berhenti setelah Stop")
}
