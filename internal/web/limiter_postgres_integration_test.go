//go:build integration

package web

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

func TestPostgresAttemptsAllowTheLimitThenRefuse(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	now := time.Date(2026, 10, 1, 12, 1, 0, 0, time.UTC)
	l := NewPostgresAttempts(db, 3, 5*time.Minute)
	l.now = func() time.Time { return now }

	for i := 1; i <= 5; i++ {
		ok, err := l.Allow(ctx, "198.51.100.1")
		if err != nil {
			t.Fatal(err)
		}
		if want := i <= 3; ok != want {
			t.Errorf("attempt %d allowed = %v, want %v", i, ok, want)
		}
	}
	if ok, _ := l.Allow(ctx, "198.51.100.2"); !ok {
		t.Error("another client is refused")
	}
	// The next window starts afresh.
	now = now.Add(5 * time.Minute)
	if ok, _ := l.Allow(ctx, "198.51.100.1"); !ok {
		t.Error("the next window still refuses")
	}
}

func TestPostgresAttemptsAreExactUnderRace(t *testing.T) {
	ctx := context.Background()
	l := NewPostgresAttempts(storagetest.DB(t), 10, 5*time.Minute)
	l.now = func() time.Time { return time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC) }
	results := make(chan bool, 40)
	for range 40 {
		go func() {
			ok, err := l.Allow(ctx, "198.51.100.77")
			results <- ok && err == nil
		}()
	}
	allowed := 0
	for range 40 {
		if <-results {
			allowed++
		}
	}
	if allowed != 10 {
		t.Errorf("%d of 40 racing attempts allowed, want exactly 10", allowed)
	}
}

func TestPostgresAttemptsPurgeOldWindows(t *testing.T) {
	ctx := context.Background()
	l := NewPostgresAttempts(storagetest.DB(t), 10, 5*time.Minute)
	old := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return old }
	if _, err := l.Allow(ctx, "198.51.100.88"); err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return old.Add(time.Hour) }
	n, err := l.Purge(ctx)
	if err != nil || n < 1 {
		t.Errorf("Purge = %d, %v; want the old window removed", n, err)
	}
}

// Two limiters count the same client with different settings; each keeps its own number.
func TestPostgresLimitersWithDifferentSettingsDoNotShareCounts(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	at := func() time.Time { return time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC) } // the top of the hour: both windows start together
	logins := NewPostgresAttempts(db, 10, 5*time.Minute)
	signups := NewPostgresAttempts(db, 2, time.Hour)
	logins.now, signups.now = at, at
	for range 5 {
		logins.Allow(ctx, "198.51.100.99")
	}
	for i := 1; i <= 3; i++ {
		ok, err := signups.Allow(ctx, "198.51.100.99")
		if err != nil {
			t.Fatal(err)
		}
		if want := i <= 2; ok != want {
			t.Errorf("signup %d allowed = %v, want %v (the logins must not count against it)", i, ok, want)
		}
	}
}
