package syncer

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/contests"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

// SetContestInterval configures calendar refresh before Run starts. Zero keeps
// coach-initiated refreshes available, independently of account scheduling.
func (s *Service) SetContestInterval(interval time.Duration) {
	if interval > 0 {
		interval = max(interval, time.Minute)
	}
	s.contestInterval = max(interval, 0)
}

// Use the same effective interval for job claims and both status endpoints.
func (s *Service) contestIntervalFor(code string) time.Duration {
	if !s.registry.CanAutoRefreshContests(code) {
		return 0
	}
	return s.contestInterval
}

type feedInfo struct {
	Platform        string     `json:"platform"`
	Enabled         bool       `json:"enabled"`
	IntervalSeconds int64      `json:"intervalSeconds"`
	CheckedAt       *time.Time `json:"checkedAt"`
	SyncedAt        *time.Time `json:"syncedAt"`
	EventCount      int        `json:"eventCount"`
	Error           string     `json:"error"`
	Refreshing      bool       `json:"refreshing"`
}

func (s *Service) feeds(w http.ResponseWriter, r *http.Request) {
	entries := []feedInfo{}
	for _, info := range s.registry.List() {
		if !info.DiscoverContests {
			continue
		}
		interval := s.contestIntervalFor(info.Code)
		item := feedInfo{Platform: info.Code, Enabled: interval > 0, IntervalSeconds: int64(interval / time.Second)}
		err := s.db.QueryRow(r.Context(), `SELECT checked_at,synced_at,event_count,last_error,
          requested_at IS NOT NULL OR coalesce(lease_until>now(),false)
          FROM contest_feed WHERE platform=$1`, info.Code).Scan(
			&item.CheckedAt, &item.SyncedAt, &item.EventCount, &item.Error, &item.Refreshing)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			httpx.Internal(w, r, err)
			return
		}
		if httpx.Actor(r).Role != "coach" && item.Error != "" {
			item.Error = "最近一次赛历刷新失败，请联系教练核对"
		}
		entries = append(entries, item)
	}
	httpx.JSON(w, http.StatusOK, entries)
}

func (s *Service) refresh(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("platform")
	wake, ok := s.feedWake[code]
	if !ok {
		httpx.Error(w, r, 422, "CAPABILITY_UNSUPPORTED", "该平台未启用比赛日程发现")
		return
	}
	ctx := r.Context()
	var remaining int
	var active bool
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO contest_feed(platform) VALUES($1) ON CONFLICT DO NOTHING", code); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT requested_at IS NOT NULL OR coalesce(lease_until>now(),false),
            greatest(0,ceil(extract(epoch FROM (checked_at+interval '1 minute'-now()))))::int
            FROM contest_feed WHERE platform=$1 FOR UPDATE`, code).Scan(&active, &remaining)
		if err != nil {
			return err
		}
		if active {
			remaining = 0
			return nil
		}
		if remaining > 0 {
			return nil
		}
		if _, err = tx.Exec(ctx, "UPDATE contest_feed SET requested_at=now() WHERE platform=$1", code); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, httpx.Actor(r).ID, "feed.refresh", "platform:"+code, map[string]string{"platform": code})
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if remaining > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(remaining))
		httpx.Error(w, r, 429, "SLOW_DOWN", "该平台刚刚刷新过，请稍后再试")
		return
	}
	// The database is authoritative. The buffered signal just saves a poll.
	if !active {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	httpx.JSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}

// Each platform has an independent loop. A calendar outage cannot prevent
// standings retries, nor does calendar work occupy the normal job queue.
func (s *Service) feedLoop(ctx context.Context, info platform.Info) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		claimed, err := s.refreshCalendar(ctx, info.Code)
		if err != nil && ctx.Err() == nil {
			slog.Warn("schedule refresh failed", "platform", info.Code)
		}
		if info.SyncStandings && (s.contestIntervalFor(info.Code) > 0 || claimed) && ctx.Err() == nil {
			if err := s.refreshBoards(ctx, info.Code); err != nil && ctx.Err() == nil {
				slog.Warn("standings refresh failed", "platform", info.Code)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.feedWake[info.Code]:
		case <-ticker.C:
		}
	}
}

func (s *Service) refreshCalendar(parent context.Context, code string) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	// Claim without keeping a transaction open across the network call.
	// An expired lease can be reclaimed, even after a process restart.
	var checked, lease time.Time
	err := s.db.QueryRow(ctx, `INSERT INTO contest_feed AS f (platform,checked_at,lease_until)
        SELECT $1::text,now(),now()+interval '3 minutes'
        WHERE $2::float8>0 OR EXISTS(SELECT FROM contest_feed WHERE platform=$1 AND requested_at IS NOT NULL)
        ON CONFLICT(platform) DO UPDATE SET checked_at=now(),lease_until=now()+interval '3 minutes'
        WHERE (f.lease_until IS NULL OR f.lease_until<=now()) AND (
            f.requested_at IS NOT NULL OR ($2>0 AND (f.lease_until IS NOT NULL OR
                f.checked_at IS NULL OR f.checked_at<=now()-$2*interval '1 second')))
        RETURNING checked_at,lease_until`, code, s.contestIntervalFor(code).Seconds()).Scan(&checked, &lease)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	events, err := s.registry.DiscoverContests(ctx, code, checked.Add(-28*24*time.Hour), checked.Add(14*24*time.Hour))
	if err == nil {
		err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE contest_feed SET lease_until=NULL,requested_at=NULL,
                synced_at=clock_timestamp(),last_error='',event_count=$3
                WHERE platform=$1 AND lease_until=$2 AND lease_until>clock_timestamp()`, code, lease, len(events))
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errLease
			}
			return contests.Discover(ctx, tx, code, events)
		})
	}
	if err != nil {
		// Keep the last successful timestamp, schedule and count on failure.
		finish, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
		defer stop()
		msg, _ := classify(err)
		_, markErr := s.db.Exec(finish, `UPDATE contest_feed SET lease_until=NULL,requested_at=NULL,last_error=$3
            WHERE platform=$1 AND lease_until=$2`, code, lease, msg)
		if markErr != nil {
			return true, markErr
		}
	}
	return true, err
}
