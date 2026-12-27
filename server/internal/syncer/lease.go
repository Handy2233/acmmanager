package syncer

import (
	"context"
	"time"
)

// A paginated platform request can take longer than the two-minute lease.
// Renew only while waiting for the adapter. Join the heartbeat before the
// database transaction so it can never block on the job's own row lock.
func fetchLeased[T any](parent context.Context, db executor, j job, fetch func(context.Context) (T, error)) (T, error) {
	request, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	heartbeat, stop := context.WithCancel(request)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-heartbeat.Done():
				return
			case <-tick.C:
			}
			ctx, release := context.WithTimeout(heartbeat, 10*time.Second)
			err := j.renew(ctx, db)
			release()
			if err != nil {
				if heartbeat.Err() == nil {
					cancel(err)
				}
				return
			}
		}
	}()
	result, err := fetch(request)
	stop()
	<-done
	if cause := context.Cause(request); cause != nil {
		var zero T
		return zero, cause
	}
	return result, err
}
