package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"acmmanager/server/internal/collectors"
	"acmmanager/server/internal/contests"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/problem"
)

const maxAttempts = 4

var (
	errLease   = errors.New("sync lease lost")
	errBinding = errors.New("sync target changed")
	errPage    = errors.New("invalid submission page")
)

type job struct {
	id      int64
	kind    string
	target  target
	attempt int
}

// Run processes one queued job per platform at a time. Other platform
// queues continue independently when one upstream service is slow.
// Passing a non-positive interval disables automatic but not manual sync.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	var workers sync.WaitGroup
	for _, info := range s.registry.List() {
		if info.DiscoverContests {
			workers.Add(1)
			go func() {
				defer workers.Done()
				s.feedLoop(ctx, info)
			}()
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			s.loop(ctx, info, interval)
		}()
	}
	workers.Wait()
}

func (s *Service) loop(ctx context.Context, info platform.Info, interval time.Duration) {
	var next time.Time
	idle := 2 * time.Second
	if !info.SyncSubmissions && !info.SyncPractice && !info.SyncStandings {
		// Still drain stale jobs after a configuration change.
		idle = time.Minute
	}
	for ctx.Err() == nil {
		if (info.SyncSubmissions || info.SyncPractice) && interval > 0 && !time.Now().Before(next) {
			scheduleCtx, cancel := context.WithTimeout(ctx, time.Minute)
			if err := s.schedule(scheduleCtx, info.Code, interval); err != nil && ctx.Err() == nil {
				slog.Warn("automatic sync scheduling failed", "platform", info.Code)
			}
			cancel()
			// Poll eligibility more often than the configured interval. A task
			// completed just after a sweep should not wait a second full interval.
			next = time.Now().Add(min(time.Minute, interval))
		}
		claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		j, err := s.claim(claimCtx, info.Code)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("failed to claim sync job", "platform", info.Code)
		}
		if j != nil && err == nil {
			s.perform(ctx, *j)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(idle):
		}
	}
}

func (s *Service) claim(ctx context.Context, code string) (*job, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Serialize only the claim itself across processes. No transaction or
	// database connection stays open during a remote call.
	var acquired bool
	if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,1))", code).Scan(&acquired); err != nil || !acquired {
		return nil, err
	}
	var j job
	err = tx.QueryRow(ctx, `WITH candidate AS (
        SELECT id FROM job
        WHERE kind IN ('sync_account','refresh_contest') AND payload->>'platform'=$1
        AND ((status='queued' AND run_after<=now()) OR (status='running' AND lease_until<=now()))
        AND NOT EXISTS (
          SELECT 1 FROM job WHERE kind IN ('sync_account','refresh_contest')
            AND payload->>'platform'=$1 AND status='running' AND lease_until>now()
        )
        ORDER BY run_after,id LIMIT 1 FOR UPDATE SKIP LOCKED
    ) UPDATE job j SET status='running',attempts=j.attempts+1,
        lease_until=now()+interval '2 minutes',last_error=NULL
    FROM candidate c WHERE j.id=c.id RETURNING j.id,j.kind,j.payload,j.attempts`, code).
		Scan(&j.id, &j.kind, &j.target, &j.attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, tx.Commit(ctx)
}

func (s *Service) perform(parent context.Context, j job) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	var err error
	switch {
	case j.attempt > maxAttempts:
		err = errLease
	case j.kind == accountJob:
		err = s.syncAccount(ctx, j)
	case j.kind == contestJob:
		err = s.syncContest(ctx, j)
	}
	if err == nil {
		return
	}
	msg, retry := classify(err)
	status, after := j.nextAttempt(retry)
	// Release the lease on graceful shutdown, even when the network context
	// was cancelled. A newer worker's lease is never overwritten.
	finishCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer stop()
	if e := j.release(finishCtx, s.db, status, msg, after); e != nil {
		if errors.Is(e, errLease) {
			return // Ownership has passed to a new worker or the lease expired.
		}
		slog.Warn("failed to release sync job", "id", j.id)
		return
	}
	slog.Warn("sync incomplete", "id", j.id, "attempt", j.attempt, "state", status, "platform", j.target.Platform)
}

func (j job) nextAttempt(retry bool) (string, time.Time) {
	if retry && j.attempt > 0 && j.attempt < maxAttempts {
		return "queued", time.Now().Add([]time.Duration{15 * time.Second, 45 * time.Second, 2 * time.Minute}[j.attempt-1])
	}
	return "failed", time.Now()
}

func classify(err error) (string, bool) {
	// An adapter can supply a safe summary and retry policy. For all other
	// errors use generic messages and never forward raw transport errors.
	var upstream interface{ SyncFailure() (string, bool) }
	var bad *inputError
	var ve *contests.ValidationError
	switch {
	case errors.As(err, &bad):
		return bad.message, false
	case errors.As(err, &ve):
		return ve.Message, false
	case errors.Is(err, errLease):
		return "同步租约失效，请重新发起", false
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errBinding):
		return "同步对象已变化，请检查账号绑定或场次", false
	case errors.As(err, &upstream):
		return upstream.SyncFailure()
	case errors.Is(err, platform.ErrUnsupported), errors.Is(err, platform.ErrUnknown):
		return "该来源未启用同步", false
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "请求中断或超时", true
	case errors.Is(err, problem.ErrInvalid), errors.Is(err, errPage), errors.Is(err, platform.ErrAdapterPanic):
		return "平台数据异常，未推进同步进度", false
	default:
		return "同步暂时失败，请稍后再试", true
	}
}

type executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// attempts is a fencing token; only the owner of the live lease can renew
// it, write a page and publish a successful completion.
func (j job) renew(ctx context.Context, exec executor) error {
	tag, err := exec.Exec(ctx, `UPDATE job SET lease_until=clock_timestamp()+interval '2 minutes'
       WHERE id=$1 AND attempts=$2 AND status='running' AND lease_until>clock_timestamp()`, j.id, j.attempt)
	if err == nil && tag.RowsAffected() != 1 {
		return errLease
	}
	return err
}

func (j job) release(ctx context.Context, exec executor, status, message string, after time.Time) error {
	tag, err := exec.Exec(ctx, `UPDATE job SET status=$3,last_error=$4,run_after=$5,lease_until=NULL
        WHERE id=$1 AND attempts=$2 AND status='running' AND lease_until>clock_timestamp()`,
		j.id, j.attempt, status, message, after)
	if err == nil && tag.RowsAffected() != 1 {
		return errLease
	}
	return err
}

func (j job) complete(ctx context.Context, exec executor, message string, preview json.RawMessage) error {
	j.target.Message = message
	j.target.Preview = preview
	tag, err := exec.Exec(ctx, `UPDATE job SET status='done',payload=$3,lease_until=NULL,last_error=NULL
        WHERE id=$1 AND attempts=$2 AND status='running' AND lease_until>clock_timestamp()`, j.id, j.attempt, j.target)
	if err == nil && tag.RowsAffected() != 1 {
		return errLease
	}
	return err
}

func (s *Service) syncContest(ctx context.Context, j job) error {
	actor := httpx.User{ID: j.target.ActorID, Role: "coach"}
	source, err := s.resolve(ctx, s.db, contestJob, j.target.ID, actor, false)
	if err != nil {
		return err
	}
	if source.platform != j.target.Platform {
		return errBinding
	}
	round, err := fetchLeased(ctx, s.db, j, func(ctx context.Context) (collectors.Round, error) {
		return s.collectors.Fetch(ctx, source.platform, source.key)
	})
	if err != nil {
		return err
	}
	if !round.Final() {
		return invalid("终榜尚未公布，请稍后再试")
	}
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		return s.stageContest(ctx, tx, j, actor, source, round)
	})
}

// Lock job → contest → automation. The final lease check covers every write,
// including cache updates and invalidation of an earlier coach preview.
func (s *Service) stageContest(ctx context.Context, tx pgx.Tx, j job, actor httpx.User, expected source, round collectors.Round) error {
	if err := j.renew(ctx, tx); err != nil {
		return err
	}
	fresh, err := s.resolve(ctx, tx, contestJob, j.target.ID, actor, true)
	if err != nil {
		return err
	}
	if fresh.key != expected.key || fresh.platform != expected.platform {
		return errBinding
	}
	decision, err := s.collectors.Resolve(ctx, tx, j.target.ID, round)
	if err != nil {
		return err
	}
	if reject := decision.Rejected; reject != nil {
		state, after := j.nextAttempt(reject.Retry)
		return j.release(ctx, tx, state, reject.Message, after)
	}
	preview, err := contests.PreviewStandingsTx(ctx, tx, actor.ID, j.target.ID, decision.Board)
	if err != nil {
		var invalid *contests.ValidationError
		if errors.As(err, &invalid) {
			// A valid but empty final board retires the old snapshot even
			// though there is no usable preview for the requesting coach.
			return j.release(ctx, tx, "failed", invalid.Message, time.Now())
		}
		return err
	}
	data, err := json.Marshal(preview)
	if err != nil {
		return err
	}
	message := "已生成成绩预览，核对后再确认"
	if preview.Phase == "rejected" {
		message = "成绩预览存在待处理问题"
	}
	if preview.Phase == "committed" {
		message = "该批成绩已确认"
	}
	return j.complete(ctx, tx, message, data)
}
