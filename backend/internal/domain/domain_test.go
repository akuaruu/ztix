package domain

import (
	"testing"
	"time"
)

func TestSeatEffectiveStatusLazyExpiry(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Second), now.Add(time.Minute)
	if (Seat{Status: SeatHeld, HeldUntil: &past}).EffectiveStatus(now) != SeatAvailable {
		t.Fatal("hold yang lewat harus dianggap tersedia (T4)")
	}
	if (Seat{Status: SeatHeld, HeldUntil: &future}).EffectiveStatus(now) != SeatHeld {
		t.Fatal("hold yang masih berlaku tetap HELD")
	}
	if (Seat{Status: SeatSold}).EffectiveStatus(now) != SeatSold {
		t.Fatal("SOLD tidak berubah")
	}
}

func TestRemainingHoldMinutes(t *testing.T) {
	now := time.Now()
	o := Order{HoldExpiresAt: now.Add(9*time.Minute + 59*time.Second)}
	if o.RemainingHoldMinutes(now) != 9 {
		t.Fatal("harus dibulatkan ke bawah")
	}
	o.HoldExpiresAt = now.Add(10 * time.Second)
	if o.RemainingHoldMinutes(now) != 1 {
		t.Fatal("minimal 1 menit")
	}
}
