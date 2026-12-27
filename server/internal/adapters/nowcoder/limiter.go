package nowcoder

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sessions, anonymous requests and calendars share one process-wide budget.
// The queue serializes starts only. A response may arrive while another
// request is waiting, so a 429 must be able to extend that wait.
var siteBudget = newLimiter(2 * time.Second)

type limiter struct {
	queue    chan struct{}
	interval time.Duration
	mu       sync.Mutex
	next     time.Time
}

func newLimiter(interval time.Duration) *limiter {
	return &limiter{queue: make(chan struct{}, 1), interval: interval}
}

func (l *limiter) wait(ctx context.Context) error {
	select {
	case l.queue <- struct{}{}:
		defer func() { <-l.queue }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		l.mu.Lock()
		if err := ctx.Err(); err != nil {
			l.mu.Unlock()
			return err
		}
		now := time.Now()
		delay := l.next.Sub(now)
		if delay <= 0 {
			l.next = now.Add(l.interval)
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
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

func (l *limiter) backoff(retryAfter string) {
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
