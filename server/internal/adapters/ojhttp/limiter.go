// Package ojhttp shares HTTP request controls between platform adapters.
package ojhttp

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limiter bounds request starts for a single site. Each platform creates
// its own instance shared by all its identities, public and private.
type Limiter struct {
	queue    chan struct{}
	interval time.Duration
	mu       sync.Mutex
	next     time.Time
}

func NewLimiter(interval time.Duration) *Limiter {
	return &Limiter{queue: make(chan struct{}, 1), interval: interval}
}

// Interval returns the minimum gap between starts.
func (l *Limiter) Interval() time.Duration { return l.interval }

// Start keeps the turn while revalidating the grant, not while reading the HTTP
// response. A slow check must not consume the gap between request starts.
func (l *Limiter) Start(ctx context.Context, check func(context.Context) error) error {
	select {
	case l.queue <- struct{}{}:
		defer func() { <-l.queue }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		if err := l.wait(ctx); err != nil {
			return err
		}
		if check != nil {
			if err := check(ctx); err != nil {
				return err
			}
		}
		l.mu.Lock()
		if err := ctx.Err(); err != nil {
			l.mu.Unlock()
			return err
		}
		now := time.Now()
		if !l.next.After(now) {
			l.next = now.Add(l.interval)
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		// An earlier request reported a 429 during the grant check.
		// Revalidate again after the new pause.
	}
}

func (l *Limiter) wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		delay := time.Until(l.next)
		l.mu.Unlock()
		if delay <= 0 {
			return ctx.Err()
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
			// Recheck in case another in-flight response extended the pause.
		}
	}
}

func (l *Limiter) Backoff(retryAfter string) {
	now := time.Now()
	until := now.Add(30 * time.Second)
	value := strings.TrimSpace(retryAfter)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil && seconds > 0 {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if date, err := http.ParseTime(value); err == nil && date.After(now) {
		until = date
	}
	l.mu.Lock()
	if until.After(l.next) {
		l.next = until
	}
	l.mu.Unlock()
}
