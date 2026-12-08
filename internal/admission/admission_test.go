package admission

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFullAndIdempotentRelease(t *testing.T) {
	if _, err := New(0); err == nil {
		t.Fatal("zero capacity accepted")
	}
	if _, err := New(-1); err == nil {
		t.Fatal("negative capacity accepted")
	}
	l, _ := New(1)
	release, err := l.TryAcquire(context.Background())
	if err != nil || l.Outstanding() != 1 || l.Capacity() != 1 {
		t.Fatalf("acquisition: %v, outstanding %d", err, l.Outstanding())
	}
	if _, err := l.TryAcquire(context.Background()); !errors.Is(err, ErrFull) {
		t.Fatalf("want ErrFull, got %v", err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() { defer wg.Done(); release() }()
	}
	wg.Wait()
	if l.Outstanding() != 0 {
		t.Fatal("release leaked capacity")
	}
	next, err := l.TryAcquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release() // Old release must not consume the new reservation.
	if l.Outstanding() != 1 {
		t.Fatal("old release consumed another reservation")
	}
	next()
}

func TestCancellationAndDeadline(t *testing.T) {
	l, _ := New(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, acquire := range []func(context.Context) (func(), error){l.Acquire, l.TryAcquire} {
		if _, err := acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("pre-cancelled acquisition: %v", err)
		}
	}
	release, _ := l.Acquire(context.Background())
	defer release()
	ctx, cancel = context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := l.Acquire(ctx); result <- err }()
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled waiter did not exit")
	}
	deadline, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer stop()
	if _, err := l.Acquire(deadline); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}
	if l.Outstanding() != 1 {
		t.Fatal("cancelled waiter changed outstanding count")
	}
}

func TestConcurrentBound(t *testing.T) {
	const capacity = 4
	l, _ := New(capacity)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active atomic.Int64
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				release, err := l.Acquire(ctx)
				if err != nil {
					t.Errorf("acquire: %v", err)
					return
				}
				if n := active.Add(1); n > capacity {
					t.Errorf("concurrency exceeded: %d", n)
				}
				active.Add(-1)
				release()
			}
		}()
	}
	wg.Wait()
	if l.Outstanding() != 0 || active.Load() != 0 {
		t.Fatal("capacity leaked")
	}
}
