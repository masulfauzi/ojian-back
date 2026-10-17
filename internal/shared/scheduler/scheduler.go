// Package scheduler menjalankan job berinterval di dalam proses: penundaan awal acak (jitter)
// agar beberapa instance tidak serempak, pemulihan dari panic, log slog, dan berhenti rapi.
// Job harus idempoten karena bisa berjalan di beberapa instance sekaligus.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"
)

type Job struct {
	Name     string
	Interval time.Duration
	Run      func(ctx context.Context) error
}

type Scheduler struct {
	jobs   []Job
	logger *slog.Logger
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func New(logger *slog.Logger, jobs ...Job) *Scheduler {
	return &Scheduler{jobs: jobs, logger: logger}
}

// Start menjalankan setiap job pada goroutine sendiri.
func (s *Scheduler) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	for _, j := range s.jobs {
		if j.Interval <= 0 {
			continue
		}
		s.wg.Add(1)
		go s.loop(ctx, j)
	}
}

func (s *Scheduler) loop(ctx context.Context, j Job) {
	defer s.wg.Done()
	jitter := time.Duration(rand.Int63n(int64(min(j.Interval, 10*time.Second)) + 1))
	select {
	case <-ctx.Done():
		return
	case <-time.After(jitter):
	}
	t := time.NewTicker(j.Interval)
	defer t.Stop()
	for {
		s.runOnce(ctx, j)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context, j Job) {
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("job panic", slog.String("job", j.Name), slog.String("panic", fmt.Sprint(r)))
		}
	}()
	if err := j.Run(ctx); err != nil && ctx.Err() == nil {
		s.logger.Error("job gagal", slog.String("job", j.Name), slog.String("error", err.Error()))
		return
	}
	s.logger.Debug("job selesai", slog.String("job", j.Name), slog.Duration("durasi", time.Since(start)))
}

// Stop menghentikan semua job dan menunggu yang sedang berjalan selesai.
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}
