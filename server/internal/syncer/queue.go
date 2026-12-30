package syncer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
)

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Always resolve the platform and the external identity from trusted local
// records. During ingestion, lock the binding to serialize withdrawal.
func (s *Service) resolve(ctx context.Context, q queryer, kind string, id int64, actor httpx.User, lock bool) (source, error) {
	var src source
	if kind == accountJob {
		sql := `SELECT a.platform,a.external_key,a.member_id,a.verified_at IS NOT NULL,
                     coalesce(a.sync_cursor->>'checkpoint',''),coalesce(p.observed_at,a.covered_until)
              FROM oj_account a JOIN member m ON m.id=a.member_id
              LEFT JOIN account_practice p ON p.account_id=a.id
              WHERE a.id=$1 AND a.disabled_at IS NULL AND m.archived_at IS NULL`
		if lock {
			sql += " FOR UPDATE OF a FOR SHARE OF m"
		}
		var verified bool
		err := q.QueryRow(ctx, sql, id).Scan(&src.platform, &src.key, &src.owner, &verified, &src.checkpoint, &src.coveredUntil)
		if err != nil {
			return src, err
		}
		if actor.ID != 0 && actor.Role != "coach" && actor.ID != src.owner {
			return src, pgx.ErrNoRows
		}
		if !verified {
			return src, invalid("请先由教练核验账号")
		}
	} else {
		var ready bool
		sql := `SELECT c.platform,coalesce(c.external_key,''),
                c.format='solo' AND c.kind<>'virtual' AND c.phase<>'cancelled' AND c.ends_at<=now()
            FROM contest c JOIN member m ON m.id=$2 AND m.role='coach' AND m.archived_at IS NULL WHERE c.id=$1`
		if lock {
			sql += " FOR UPDATE OF c FOR SHARE OF m"
		}
		err := q.QueryRow(ctx, sql, id, actor.ID).
			Scan(&src.platform, &src.key, &ready)
		if err != nil {
			return src, err
		}
		if !ready {
			return src, invalid("仅可同步已结束且未取消的非虚拟个人赛")
		}
		if src.key == "" {
			return src, invalid("该场次未关联平台比赛编号")
		}
	}
	return src, s.enabled(src.platform, kind)
}

// enqueue coalesces overlapping requests and repeated clicks in the same
// minute. Different coaches require separate previews for the same contest.
func (s *Service) enqueue(ctx context.Context, kind string, id int64, actor httpx.User, interval time.Duration) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	src, err := s.resolve(ctx, tx, kind, id, actor, false)
	if err != nil {
		return 0, err
	}
	if interval > 0 && src.coveredUntil != nil && time.Since(*src.coveredUntil) < interval {
		return 0, nil
	}
	owner := int64(0)
	if kind == contestJob {
		owner = actor.ID
	}
	group := fmt.Sprintf("%s/%d/%d", kind, id, owner)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", group); err != nil {
		return 0, err
	}
	var jobID int64
	err = tx.QueryRow(ctx, `SELECT id FROM job WHERE kind=$1 AND payload->>'targetId'=$2
       AND ($3='0' OR payload->>'actorId'=$3) AND status IN ('queued','running') LIMIT 1`,
		kind, strconv.FormatInt(id, 10), strconv.FormatInt(owner, 10)).Scan(&jobID)
	if err == nil {
		return jobID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}

	req := target{ID: id, ActorID: actor.ID, MemberID: src.owner, Platform: src.platform}
	dedup := fmt.Sprintf("%s/%d", group, time.Now().Unix()/60)
	err = tx.QueryRow(ctx, `INSERT INTO job(kind,dedup_key,payload) VALUES($1,$2,$3)
       ON CONFLICT(dedup_key) DO NOTHING RETURNING id`, kind, dedup, req).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, "SELECT id FROM job WHERE dedup_key=$1", dedup).Scan(&jobID)
		return jobID, err
	}
	if err != nil {
		return 0, err
	}
	if actor.ID != 0 {
		if err = httpx.Audit(ctx, tx, actor.ID, "request_sync", group, map[string]int64{"jobId": jobID}); err != nil {
			return 0, err
		}
	}
	return jobID, tx.Commit(ctx)
}

func (s *Service) schedule(ctx context.Context, code string, interval time.Duration) error {
	if interval <= 0 || s.enabled(code, accountJob) != nil {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT a.id FROM oj_account a JOIN member m ON m.id=a.member_id
        LEFT JOIN account_practice p ON p.account_id=a.id
        WHERE a.platform=$1 AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL AND m.archived_at IS NULL
          AND (coalesce(p.observed_at,a.covered_until) IS NULL OR coalesce(p.observed_at,a.covered_until) < $2)
          AND NOT EXISTS (
              SELECT FROM job j WHERE j.kind='sync_account' AND j.payload->>'targetId'=a.id::text
                AND (j.status IN ('queued','running') OR (j.status='failed' AND j.run_after >= $2))
          )
        ORDER BY coalesce(p.observed_at,a.covered_until) NULLS FIRST,a.id`, code, time.Now().Add(-interval))
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := s.enqueue(ctx, accountJob, id, httpx.User{}, interval); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			var invalid *inputError
			if !errors.As(err, &invalid) {
				return err
			}
		}
	}
	return nil
}
