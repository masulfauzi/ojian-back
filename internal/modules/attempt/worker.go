package attempt

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Worker adalah pekerjaan latar belakang in-process: antrian penilaian (beberapa goroutine) dan
// ticker yang mengumpulkan otomatis pengerjaan yang waktunya habis (query 9.4) serta mengantrikan
// ulang pengerjaan yang belum dinilai. Untuk banyak instance, ganti dengan antrian bersama (Redis).
type Worker struct {
	svc      *Service
	logger   *slog.Logger
	jobs     chan uuid.UUID
	workers  int
	interval time.Duration
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewWorker membuat worker dan memasangnya sebagai antrian penilaian Service.
func NewWorker(svc *Service, logger *slog.Logger) *Worker {
	w := &Worker{svc: svc, logger: logger, jobs: make(chan uuid.UUID, 1024), workers: 4, interval: 30 * time.Second}
	svc.queue = w
	return w
}

// Enqueue tidak pernah memblokir; bila antrian penuh, pengerjaan diambil lagi oleh ticker.
func (w *Worker) Enqueue(id uuid.UUID) {
	select {
	case w.jobs <- id:
	default:
	}
}

func (w *Worker) Start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(ctx)
	for i := 0; i < w.workers; i++ {
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case id := <-w.jobs:
					if err := w.svc.GradeAttempt(ctx, id); err != nil && ctx.Err() == nil {
						w.logger.Error("penilaian gagal", slog.String("attempt_id", id.String()), slog.String("error", err.Error()))
					}
				}
			}
		}()
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		t := time.NewTicker(w.interval)
		defer t.Stop()
		w.tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.tick(ctx)
			}
		}
	}()
}

func (w *Worker) tick(ctx context.Context) {
	n, err := w.svc.SweepTimeouts(ctx)
	if err != nil && ctx.Err() == nil {
		w.logger.Error("pengumpulan otomatis gagal", slog.String("error", err.Error()))
	} else if n > 0 {
		w.logger.Info("pengerjaan dikumpulkan otomatis", slog.Int("jumlah", n))
	}
	if err := w.svc.RequeuePending(ctx); err != nil && ctx.Err() == nil {
		w.logger.Error("antrian ulang penilaian gagal", slog.String("error", err.Error()))
	}
}

// Stop menghentikan worker dan menunggu pekerjaan yang sedang berjalan selesai.
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}
