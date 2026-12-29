package delivery

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
)

// peak returns the highest number of times within any second.
func peak(times []time.Time) int {
	slices.SortFunc(times, time.Time.Compare)
	highest, first := 0, 0
	for last := range times {
		for times[last].Sub(times[first]) >= time.Second {
			first++
		}
		highest = max(highest, last-first+1)
	}
	return highest
}

func TestLimitHoldsForAllWorkersTogether(t *testing.T) {
	pool := dbtest.New(t)
	const workers, goroutines, sends = 3, 20, 250

	jobs := make(chan struct{}, sends)
	for range sends {
		jobs <- struct{}{}
	}
	close(jobs)

	var mu sync.Mutex
	var used []time.Time
	var group sync.WaitGroup
	start := time.Now()
	for range workers {
		limiter := NewLimiter(pool) // workers share nothing but the database
		for range goroutines {
			group.Go(func() {
				for range jobs {
					for {
						slot, err := limiter.Acquire(context.Background(), "sms")
						if err != nil {
							t.Error(err)
							return
						}
						now := time.Now()
						if slot.Expired() {
							continue
						}
						mu.Lock()
						used = append(used, now)
						mu.Unlock()
						break
					}
				}
			})
		}
	}
	group.Wait()

	if len(used) != sends {
		t.Fatalf("%d sends, want %d", len(used), sends)
	}
	if got := peak(used); got > 100 {
		t.Errorf("%d sends within one second, want at most 100", got)
	}
	t.Logf("%d sends in %s, peak %d per second", sends, time.Since(start).Round(time.Millisecond), peak(used))
}

func TestChannelsHaveSeparateLimits(t *testing.T) {
	limiter := NewLimiter(dbtest.New(t))
	ctx := context.Background()
	if err := limiter.Pause(ctx, "sms", time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := limiter.Acquire(ctx, "email"); err != nil {
		t.Errorf("email: %v", err)
	}
	var paused *PausedError
	if _, err := limiter.Acquire(ctx, "sms"); !errors.As(err, &paused) || paused.For < 59*time.Minute {
		t.Errorf("sms: err = %v, want a PausedError for an hour", err)
	}
}

func TestPauseHoldsEveryWorkerBack(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	start := time.Now()
	if err := NewLimiter(pool).Pause(ctx, "sms", 700*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	// A shorter pause must not end the longer one.
	if err := NewLimiter(pool).Pause(ctx, "sms", time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLimiter(pool).Acquire(ctx, "sms"); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 700*time.Millisecond {
		t.Errorf("waited %s, want at least 700ms", waited)
	}
}

func TestSlotExpires(t *testing.T) {
	slot, err := NewLimiter(dbtest.New(t)).Acquire(context.Background(), "sms")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(slotLifetime + 10*time.Millisecond)
	if !slot.Expired() {
		t.Error("an old slot can still be used")
	}
}
