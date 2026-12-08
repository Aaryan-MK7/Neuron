// Package admission provides bounded local concurrency, not a FIFO queue,
// per-credential quota, or an inference dispatch implementation.
package admission

import (
	"context"
	"errors"
	"sync"
)

var ErrFull = errors.New("admission capacity exhausted")

// Limiter must be constructed with New and must not be copied.
type Limiter struct {
	slots chan struct{}
}

func New(limit int) (*Limiter, error) {
	if limit <= 0 {
		return nil, errors.New("admission limit must be positive")
	}
	return &Limiter{slots: make(chan struct{}, limit)}, nil
}

// Acquire waits for capacity or cancellation. Waiter count is not bounded;
// callers must bound their own pending requests. No FIFO order is promised.
// The returned release function is concurrency-safe and idempotent.
func (l *Limiter) Acquire(ctx context.Context) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case l.slots <- struct{}{}:
		return l.acquired(ctx)
	}
}

// TryAcquire never waits for capacity.
func (l *Limiter) TryAcquire(ctx context.Context) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case l.slots <- struct{}{}:
		return l.acquired(ctx)
	default:
		return nil, ErrFull
	}
}

func (l *Limiter) acquired(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		<-l.slots
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { <-l.slots }) }, nil
}

func (l *Limiter) Outstanding() int { return len(l.slots) }
func (l *Limiter) Capacity() int    { return cap(l.slots) }
