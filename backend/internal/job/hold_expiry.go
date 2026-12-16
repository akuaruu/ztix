// Package job berisi HoldExpiryJob (UC-12, actor Timer Sistem).
package job

import (
	"context"
	"log/slog"
	"time"
)

type Expirer interface {
	ExpireDue(ctx context.Context, limit int) (int, error)
}

type HoldExpiryJob struct {
	orders   Expirer
	interval time.Duration
	log      *slog.Logger
}

func NewHoldExpiryJob(o Expirer, interval time.Duration, log *slog.Logger) *HoldExpiryJob {
	return &HoldExpiryJob{orders: o, interval: interval, log: log}
}

// Run berjalan sampai ctx dibatalkan. Interval maksimal 60 detik (NFR-03),
// divalidasi di config.
func (j *HoldExpiryJob) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			j.ReleaseExpiredHolds(ctx)
		}
	}
}

// ReleaseExpiredHolds melepas hold yang sudah lewat, per batch 200 order.
func (j *HoldExpiryJob) ReleaseExpiredHolds(ctx context.Context) {
	for {
		n, err := j.orders.ExpireDue(ctx, 200)
		if err != nil {
			j.log.Error("hold expiry job gagal", "err", err)
			return
		}
		if n > 0 {
			j.log.Info("hold kedaluwarsa dilepas", "jumlah", n)
		}
		if n < 200 {
			return
		}
	}
}
