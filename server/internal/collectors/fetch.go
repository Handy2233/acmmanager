package collectors

import (
	"context"
	"errors"
	"sync"
	"time"

	"acmmanager/server/internal/collectorfile"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Round carries only short-lived observations. Session bytes are never part
// of this value or of the scheduler's durable job parameters.
type Round struct {
	Board     platform.Standings // standard path for public or deployment access
	practice  bool
	profile   *platform.PracticeSnapshot
	started   time.Time
	code, key string
	roster    map[string]int64
	samples   []sample
}

// Delegated observations are checked individually. A failed round still
// reaches Resolve so the operator receives an auditable status.
func (r Round) Final() bool { return len(r.samples) > 0 || r.Board.Final }

type grant struct {
	id, account, owner int64
	uid                string
	changed            time.Time
	status             string
	checked            *time.Time
}
type sample struct {
	grant
	modified time.Time
	board    platform.Standings
	profile  *platform.PracticeSnapshot
	state    string
	retry    bool
}

const activeGrants = `SELECT g.id,a.id,m.id,a.external_key,g.changed_at,g.status,g.checked_at
    FROM member m JOIN oj_account a ON a.member_id=m.id
    JOIN collector_grant g ON g.account_id=a.id
    WHERE a.platform=$1 AND m.is_leader AND m.role='member' AND m.archived_at IS NULL
      AND NOT m.must_change_password AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL
      AND g.revoked_at IS NULL`

// Schedule a recheck after a new authorization or an operator-provided
// replacement file, even if the last anonymous scan found no matching rows.
func (s *Service) ChangedAt(ctx context.Context, code string) (time.Time, error) {
	var newest time.Time
	if !s.supports(code) || !collectorfile.Configured(s.dir) {
		return newest, nil
	}
	rows, err := s.db.Query(ctx, activeGrants, code)
	if err != nil {
		return newest, err
	}
	grants, err := pgx.CollectRows(rows, scanGrant)
	if err != nil {
		return newest, err
	}
	now := time.Now()
	for _, g := range grants {
		modified, ok := collectorfile.Ready(s.dir, code, g.id)
		if !ok {
			continue
		}
		if g.changed.After(newest) {
			newest = g.changed
		}
		if modified.After(newest) && !modified.After(now) {
			newest = modified
		}
	}
	return newest, nil
}

func scanGrant(row pgx.CollectableRow) (grant, error) {
	var g grant
	err := row.Scan(&g.id, &g.account, &g.owner, &g.uid, &g.changed, &g.status, &g.checked)
	return g, err
}

// Only the verified team population is a candidate for reconciliation. Keep
// the binding ID so a reassignment during the request cannot credit a new owner.
func roster(ctx context.Context, tx pgx.Tx, code string, lock bool) (map[string]int64, error) {
	query := `SELECT a.external_key,a.id FROM member m JOIN oj_account a ON a.member_id=m.id
        WHERE a.platform=$1 AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL
        AND m.role='member' AND m.archived_at IS NULL ORDER BY m.id,a.id`
	if lock {
		query += " FOR SHARE OF m,a"
	}
	rows, err := tx.Query(ctx, query, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			return nil, err
		}
		out[key] = id
	}
	return out, rows.Err()
}

func (s *Service) snapshot(ctx context.Context, code, key string, practice bool) (Round, error) {
	round := Round{code: code, key: key, practice: practice}
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&round.started); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, activeGrants+" ORDER BY m.id,g.id", code)
		if err != nil {
			return err
		}
		grants, err := pgx.CollectRows(rows, scanGrant)
		if err != nil {
			return err
		}
		if len(grants) == 0 {
			return nil
		}
		for _, g := range grants {
			round.samples = append(round.samples, sample{grant: g})
		}
		if !practice {
			round.roster, err = roster(ctx, tx, code, false)
		}
		return err
	})
	return round, err
}

const parallelSources = 4

// Fetch all enabled identities for one contest, sharing the same rate-limited
// adapter. Do not duplicate anonymous requests for a public-only platform.
func (s *Service) Fetch(ctx context.Context, code, key string) (Round, error) {
	return s.fetch(ctx, code, key, false)
}

func (s *Service) FetchPractice(ctx context.Context, code, key string) (Round, error) {
	return s.fetch(ctx, code, key, true)
}

// Share grant selection, timeouts, the worker bound and file rotation checks
// across both consumers. Only the adapter call and the resulting facts vary.
func (s *Service) fetch(ctx context.Context, code, key string, practice bool) (Round, error) {
	direct := func(started time.Time) (Round, error) {
		r := Round{code: code, key: key, started: started, practice: practice}
		if practice {
			p, err := s.registry.Practice(ctx, code, key, nil)
			r.profile = &p
			return r, err
		}
		b, err := s.registry.Standings(ctx, code, key)
		r.Board = b
		return r, err
	}
	delegated := s.registry.CanDelegate(code, practice)
	if !practice && !delegated {
		return direct(time.Time{})
	}
	if !delegated || !collectorfile.Configured(s.dir) {
		var started time.Time
		if err := s.db.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&started); err != nil {
			return Round{}, err
		}
		return direct(started)
	}
	r, err := s.snapshot(ctx, code, key, practice)
	if err != nil {
		return Round{}, err
	}
	if len(r.samples) == 0 {
		return direct(r.started)
	}
	// A newly registered grant is not usable until its file is provisioned.
	// An expired/mismatched file is never substituted with another identity.
	anyFile := false
	for i := range r.samples {
		if _, ok := collectorfile.Ready(s.dir, code, r.samples[i].id); ok {
			anyFile = true
			break
		}
	}
	if !anyFile {
		return direct(r.started)
	}
	// Let healthy sources complete even if one client stalls until its
	// deadline. The parent remains authoritative for real cancellation.
	fetchCtx, cancel := context.WithTimeout(ctx, 9*time.Minute)
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 9*time.Minute {
		cancel()
		fetchCtx, cancel = context.WithTimeout(ctx, time.Until(deadline)*9/10)
	}
	defer cancel()
	work := make(chan int, len(r.samples))
	for i := range r.samples {
		work <- i
	}
	close(work)
	var workers sync.WaitGroup
	for range min(parallelSources, len(r.samples)) {
		workers.Go(func() {
			for i := range work {
				if fetchCtx.Err() != nil {
					r.samples[i].retry = true
					continue
				}
				s.fetchSource(fetchCtx, &r, &r.samples[i])
			}
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return Round{}, err
	}
	return r, nil
}

func (s *Service) fetchSource(ctx context.Context, r *Round, src *sample) {
	data, stamp, err := collectorfile.Read(s.dir, r.code, src.id)
	if err != nil {
		src.state = "unconfigured"
		return
	}
	defer clear(data)
	src.modified = stamp
	if (src.status == "expired" || src.status == "mismatch") && src.checked != nil && !stamp.After(*src.checked) {
		src.state = src.status
		src.modified = time.Time{} // no remote call; preserve the actual last check time
		return
	}
	check := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var ok bool
		if err := s.db.QueryRow(ctx, "SELECT EXISTS("+activeGrants+" AND g.id=$2 AND g.changed_at=$3 AND a.external_key=$4)",
			r.code, src.id, src.changed, src.uid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errIneligible
		}
		current, valid := collectorfile.Ready(s.dir, r.code, src.id)
		if !valid || !current.Equal(stamp) {
			return errIneligible
		}
		return nil
	}
	if err = check(ctx); err != nil {
		src.state = "error"
		return
	}
	access := platform.Access{ExternalKey: src.uid, Session: data, Check: check}
	var board platform.Standings
	if r.practice {
		var profile platform.PracticeSnapshot
		profile, err = s.registry.Practice(ctx, r.code, r.key, &access)
		if err == nil {
			src.profile = &profile
			src.state = "ok"
			return
		}
	} else {
		board, err = s.registry.StandingsAs(ctx, r.code, r.key, access)
	}
	if err != nil || !board.Final {
		src.state = "error"
		src.retry = errors.Is(err, context.DeadlineExceeded)
		var status interface{ CollectorStatus() string }
		if errors.As(err, &status) {
			switch status.CollectorStatus() {
			case "expired", "mismatch", "limited":
				src.state = status.CollectorStatus()
			}
		}
		var failure interface{ SyncFailure() (string, bool) }
		if errors.As(err, &failure) {
			_, src.retry = failure.SyncFailure()
		}
		return
	}
	if !board.UpdatedAt.IsZero() && (board.UpdatedAt.After(time.Now().Add(5*time.Minute)) ||
		!board.EndsAt.IsZero() && board.UpdatedAt.Before(board.EndsAt)) {
		src.state = "error"
		return
	}
	filtered := make([]platform.Entry, 0)
	for _, entry := range board.Entries {
		if entry.Team || len(entry.Accounts) > 1 {
			continue
		}
		raw := entry.Key
		if len(entry.Accounts) == 1 {
			raw = entry.Accounts[0]
		}
		id, e := s.registry.NormalizeAccount(r.code, raw)
		if e != nil || id == "" || r.roster[id] == 0 {
			continue
		}
		entry.Key, entry.Accounts = id, []string{id}
		filtered = append(filtered, entry)
	}
	board.Entries = filtered
	src.board = board
	src.state = "ok"
	if board.Limited {
		src.state = "limited"
	}
}
