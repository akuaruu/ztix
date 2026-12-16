package job

import (
	"context"
	"log/slog"
	"time"
)

type Finisher interface {
	FinishDue(ctx context.Context, after time.Duration, limit int) (int, error)
}

// EventFinishJob menandai event yang sudah lewat sebagai Selesai (PRD
// pertanyaan terbuka 4, diputuskan otomatis). Actor-nya Timer Sistem, sama
// seperti HoldExpiryJob.
type EventFinishJob struct {
	events   Finisher
	after    time.Duration
	interval time.Duration
	log      *slog.Logger
}

// NewEventFinishJob: after adalah jarak dari start_at sampai event dianggap
// selesai (EVENT_FINISH_AFTER), interval adalah jeda antarpemeriksaan.
func NewEventFinishJob(e Finisher, after, interval time.Duration, log *slog.Logger) *EventFinishJob {
	return &EventFinishJob{events: e, after: after, interval: interval, log: log}
}

// Run memeriksa sekali saat start, lalu tiap interval sampai ctx dibatalkan.
func (j *EventFinishJob) Run(ctx context.Context) {
	j.FinishDue(ctx)
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			j.FinishDue(ctx)
		}
	}
}

// FinishDue memproses per batch 100 event sampai tidak ada yang tersisa.
func (j *EventFinishJob) FinishDue(ctx context.Context) {
	for {
		n, err := j.events.FinishDue(ctx, j.after, 100)
		if err != nil {
			j.log.Error("penanda event selesai gagal", "err", err)
			return
		}
		if n > 0 {
			j.log.Info("event ditandai selesai", "jumlah", n)
		}
		if n < 100 {
			return
		}
	}
}
