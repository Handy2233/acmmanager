package syncer

import (
	"context"
	"fmt"
	"time"

	"acmmanager/server/internal/collectors"
	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// Reuse account scheduling and job leases but never write a submission
// cursor or coverage interval for a profile observation.
func (s *Service) syncPractice(ctx context.Context, j job, src source) error {
	round, err := fetchLeased(ctx, s.db, j, func(ctx context.Context) (collectors.Round, error) {
		return s.collectors.FetchPractice(ctx, src.platform, src.key)
	})
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if err := j.renew(ctx, tx); err != nil {
			return err
		}
		current, err := s.resolve(ctx, tx, accountJob, j.target.ID, httpx.User{}, true)
		if err != nil {
			return err
		}
		if current.owner != src.owner || current.key != src.key || current.platform != src.platform {
			return errBinding
		}
		d, err := s.collectors.ResolvePractice(ctx, tx, round)
		if err != nil {
			return err
		}
		if reject := d.Rejected; reject != nil {
			status, after := j.nextAttempt(reject.Retry)
			return j.release(ctx, tx, status, reject.Message, after)
		}
		// A request started earlier must not win just because its response was slow.
		tag, err := tx.Exec(ctx, `INSERT INTO account_practice AS old
    (account_id,started_at,origin,method,sources,usable,snapshot)
    VALUES($1,$2,$3,$4,$5,$6,$7)
    ON CONFLICT (account_id) DO UPDATE SET started_at=excluded.started_at, observed_at=clock_timestamp(),
      origin=excluded.origin,method=excluded.method,sources=excluded.sources,usable=excluded.usable,snapshot=excluded.snapshot
    WHERE old.started_at<=excluded.started_at`, j.target.ID, d.Started, d.Origin, d.Method, d.Sources, d.Usable, d.Snapshot)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return j.release(ctx, tx, "failed", "已有更新的练习统计，原数据未被覆盖", time.Now())
		}
		detail := map[string]any{"jobId": j.id, "origin": d.Origin, "method": d.Method, "sources": d.Sources, "usable": d.Usable}
		if err = httpx.Audit(ctx, tx, j.target.ActorID, "sync_practice", fmt.Sprintf("account/%d", j.target.ID), detail); err != nil {
			return err
		}
		return j.complete(ctx, tx, fmt.Sprintf("练习汇总已更新，%d/%d 个来源可用，显示 %d 天的公开统计", d.Usable, d.Sources, len(d.Snapshot.Daily)), nil)
	})
}
