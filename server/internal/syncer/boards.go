package syncer

import (
	"context"
	"errors"
	"time"

	"acmmanager/server/internal/collectors"
	"acmmanager/server/internal/contests"
	"github.com/jackc/pgx/v5"
)

type boardClaim struct {
	id        int64
	code, key string
	attempted time.Time
	hadCache  bool
}

// The claim is committed before fetching. The attempt timestamp fences late
// responses, and the cooldown is longer than the maximum network timeout.
func (s *Service) claimBoard(ctx context.Context, code string) (*boardClaim, error) {
	item := boardClaim{code: code}
	updated, err := s.collectors.ChangedAt(ctx, code)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var previous *time.Time
		err := tx.QueryRow(ctx, `WITH audience AS (
              SELECT CASE WHEN max(a.verified_at) IS NOT NULL THEN greatest(max(a.verified_at),$2::timestamptz) END AS latest FROM oj_account a
                JOIN member m ON m.id=a.member_id
              WHERE a.platform=$1 AND a.disabled_at IS NULL AND a.verified_at IS NOT NULL
                AND m.role='member' AND m.archived_at IS NULL
            )
            SELECT c.id,c.external_key,a.attempted_at,(a.fetched_at IS NOT NULL AND a.last_error='' AND (a.attempted_at IS NULL OR a.attempted_at<=a.fetched_at))
            FROM contest c JOIN contest_automation a ON a.contest_id=c.id CROSS JOIN audience u
            WHERE u.latest IS NOT NULL AND c.platform=$1 AND c.external_key<>''
              AND c.format='solo' AND c.kind='official' AND c.phase IN ('scheduled','provisional')
              AND c.ends_at<=now() AND c.starts_at>=now()-interval '28 days'
              AND NOT EXISTS (
                SELECT FROM job j WHERE j.kind IN ('sync_account','refresh_contest')
                  AND j.payload->>'platform'=$1 AND j.payload->>'actorId'<>'0'
                  AND ((j.status='queued' AND j.run_after<=now()) OR
                       (j.status='running' AND j.lease_until>now()))
              )
              AND (a.fetched_at IS NULL OR a.fetched_at<u.latest OR a.last_error<>''
                   -- A file may have been installed while the previous
                   -- request was using its original authorization snapshot.
                   OR ($3::boolean AND $2::timestamptz>(
                         SELECT r.started_at FROM collector_run r WHERE r.contest_id=c.id
                           AND r.status IN ('success','partial') ORDER BY r.started_at DESC LIMIT 1))
                   OR (a.limited AND a.fetched_at<now()-interval '1 day')
                   OR ($3::boolean AND a.fetched_at<now()-CASE WHEN c.ends_at>now()-interval '2 days'
                         THEN interval '1 hour' ELSE interval '1 day' END))
              AND NOT EXISTS (
                   SELECT FROM collector_run r WHERE r.contest_id=c.id AND r.status IN ('stale','reduced')
                     AND r.started_at>=u.latest AND r.observed_at>now()-
                         CASE WHEN r.status='reduced' THEN interval '1 day' ELSE interval '15 minutes' END
                     AND (a.fetched_at IS NULL OR r.observed_at>a.fetched_at)
              )
              AND (a.attempted_at IS NULL OR a.attempted_at<=a.fetched_at OR
                   (a.attempted_at<u.latest AND a.last_error<>'') OR
                   a.attempted_at <= now() - CASE
                     WHEN c.ends_at>now()-interval '6 hours' THEN interval '15 minutes'
                     WHEN c.ends_at>now()-interval '2 days' THEN interval '1 hour'
                     ELSE interval '1 day' END)
            ORDER BY c.ends_at DESC,c.id DESC
            LIMIT 1 FOR UPDATE OF c SKIP LOCKED`, code, updated, !updated.IsZero()).Scan(&item.id, &item.key, &previous, &item.hadCache)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE contest_automation SET attempted_at=clock_timestamp(),last_error=''
          WHERE contest_id=$1 AND attempted_at IS NOT DISTINCT FROM $2
          RETURNING attempted_at`, item.id, previous).Scan(&item.attempted)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// Commit in the same event → automation lock order as manual roster changes.
// A cancelled, finalized, re-keyed or superseded contest must not be touched.
func (s *Service) finishBoard(ctx context.Context, item boardClaim, round collectors.Round, message string) error {
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM contest
            WHERE id=$1 AND platform=$2 AND external_key=$3 AND kind='official' AND format='solo'
              AND phase IN ('scheduled','provisional') AND ends_at<=now() FOR UPDATE`,
			item.id, item.code, item.key).Scan(&one); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT 1 FROM contest_automation
            WHERE contest_id=$1 AND attempted_at=$2
              AND (fetched_at IS NULL OR fetched_at<attempted_at) FOR UPDATE`, item.id, item.attempted).Scan(&one); err != nil {
			return err
		}
		if message != "" {
			_, err := tx.Exec(ctx, "UPDATE contest_automation SET last_error=$2 WHERE contest_id=$1", item.id, message)
			return err
		}
		decision, err := s.collectors.Resolve(ctx, tx, item.id, round)
		if err != nil {
			return err
		}
		if rejected := decision.Rejected; rejected != nil {
			if rejected.PreserveCache {
				// Preserve a previously usable snapshot without stamping
				// the rejected response as the most recent successful fetch.
				if item.hadCache {
					_, err = tx.Exec(ctx, `UPDATE contest_automation SET attempted_at=fetched_at WHERE contest_id=$1`, item.id)
				} else {
					_, err = tx.Exec(ctx, `UPDATE contest_automation SET last_error=$2 WHERE contest_id=$1`, item.id, rejected.Message)
				}
			}
			return err
		}
		return contests.CacheStandings(ctx, tx, item.id, decision.Board)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func (s *Service) refreshBoards(ctx context.Context, code string) error {
	for range 2 {
		claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		item, err := s.claimBoard(claimCtx, code)
		cancel()
		if err != nil || item == nil {
			return err
		}
		requestCtx, stop := context.WithTimeout(ctx, 10*time.Minute)
		round, err := s.collectors.Fetch(requestCtx, item.code, item.key)
		stop()
		if err == nil && !round.Final() {
			err = invalid("终榜尚未公布，稍后自动复查")
		}
		if err == nil {
			err = s.finishBoard(ctx, *item, round, "")
		}
		if err == nil {
			continue
		}
		msg, retry := classify(err)
		finish, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		markErr := s.finishBoard(finish, *item, collectors.Round{}, msg)
		done()
		if markErr != nil {
			return markErr
		}
		if retry {
			return err
		} // a platform outage should not trigger a burst
	}
	return nil
}
