package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/problem"
)

func (s *Service) syncAccount(ctx context.Context, j job) error {
	src, err := s.resolve(ctx, s.db, accountJob, j.target.ID, httpx.User{}, false)
	if err != nil {
		return err
	}
	if src.platform != j.target.Platform || src.owner != j.target.MemberID {
		return errBinding
	}
	if s.registry.HasPractice(src.platform) {
		return s.syncPractice(ctx, j, src)
	}
	// Do not claim coverage for submissions arriving while the job paginates.
	started := time.Now().UTC()
	cursor := src.checkpoint
	seen := map[string]bool{}
	var updated int
	for {
		if seen[cursor] {
			return errPage
		}
		seen[cursor] = true
		page, err := fetchLeased(ctx, s.db, j, func(ctx context.Context) (platform.SubmissionPage, error) {
			return s.registry.Submissions(ctx, src.platform, src.key, cursor)
		})
		if err != nil {
			return err
		}
		if page.NextPage != "" && page.Checkpoint != "" {
			return errPage
		}
		if len(page.Items) > 2000 {
			return errPage
		}
		n, err := s.savePage(ctx, j, src, page, started, updated)
		if err != nil {
			return err
		}
		if page.NextPage == "" {
			return nil
		}
		updated += n
		cursor = page.NextPage
	}
}

// Page writes are idempotent. If a later page fails, completed submissions
// remain available; the next attempt starts at the last complete checkpoint.
func (s *Service) savePage(ctx context.Context, j job, expected source, page platform.SubmissionPage, started time.Time, prior int) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err = j.renew(ctx, tx); err != nil {
		return 0, err
	}
	src, err := s.resolve(ctx, tx, accountJob, j.target.ID, httpx.User{}, true)
	if err != nil {
		return 0, err
	}
	if src.platform != expected.platform || src.key != expected.key || src.owner != expected.owner || src.checkpoint != expected.checkpoint {
		return 0, errBinding
	}
	changed, err := changedRows(ctx, tx, j, page.Items)
	if err != nil {
		return 0, err
	}
	if len(changed) > 0 {
		if err = insertSubmissions(ctx, tx, j, changed); err != nil {
			return 0, err
		}
	}
	if page.NextPage == "" {
		// A successful scan also covers days with zero submissions. Preserve
		// that earlier boundary when a later scan is empty or finds a first AC.
		_, err = tx.Exec(ctx, `UPDATE oj_account SET sync_cursor=jsonb_build_object('checkpoint',$2::text),
            covered_from=LEAST(covered_from,(SELECT min(submitted_at) FROM submission WHERE account_id=$1),$3),
            covered_until=$3 WHERE id=$1`, j.target.ID, page.Checkpoint, started)
		if err != nil {
			return 0, err
		}
		if err = httpx.Audit(ctx, tx, j.target.ActorID, "sync_account", fmt.Sprintf("account/%d", j.target.ID), map[string]any{"jobId": j.id, "coveredUntil": started}); err != nil {
			return 0, err
		}
		if err = j.complete(ctx, tx, fmt.Sprintf("个人提交已同步，本次新增或更新 %d 条", prior+len(changed)), nil); err != nil {
			return 0, err
		}
	} else if err = j.renew(ctx, tx); err != nil {
		// Slow inserts must not publish a partial page after ownership expires.
		return 0, err
	}
	return len(changed), tx.Commit(ctx)
}

type existing struct {
	accountID, memberID            int64
	disabled                       bool
	key, verdict, mode, difficulty string
	final                          bool
	submittedAt                    time.Time
}

// Re-reading an overlap must not create a new batch unless something changed.
func changedRows(ctx context.Context, tx pgx.Tx, j job, items []platform.Submission) ([]platform.Submission, error) {
	if len(items) == 0 {
		return nil, nil
	}
	ids := make([]string, len(items))
	for i, item := range items {
		if item.ExternalID == "" || item.ProblemKey == "" || item.SubmittedAt.IsZero() || item.Verdict == "" {
			return nil, errPage
		}
		ids[i] = item.ExternalID
	}
	rows, err := tx.Query(ctx, `SELECT s.external_id, s.account_id, a.member_id, a.disabled_at IS NOT NULL,
        s.problem_key, s.verdict, s.mode, s.is_final, s.submitted_at,coalesce(p.native_difficulty,'')
        FROM submission s JOIN oj_account a ON a.id=s.account_id
        JOIN problem_ref p ON p.platform=s.platform AND p.external_key=s.problem_key
        WHERE s.platform=$1 AND s.external_id=ANY($2::text[])`, j.target.Platform, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	old := make(map[string]existing, len(items))
	for rows.Next() {
		var id string
		var e existing
		if err := rows.Scan(&id, &e.accountID, &e.memberID, &e.disabled, &e.key, &e.verdict, &e.mode, &e.final, &e.submittedAt, &e.difficulty); err != nil {
			return nil, err
		}
		old[id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	updates := make([]platform.Submission, 0, len(items))
	for _, item := range items {
		if e, ok := old[item.ExternalID]; ok {
			// Allow a re-bound account to claim its own earlier history, but
			// never transfer a submission between members or between tasks.
			if e.memberID != j.target.MemberID || (e.accountID != j.target.ID && !e.disabled) ||
				e.key != item.ProblemKey || !e.submittedAt.Equal(item.SubmittedAt.Truncate(time.Microsecond)) {
				return nil, errBinding
			}
			if e.accountID == j.target.ID && e.mode == item.Mode && e.verdict == item.Verdict && e.final == item.Final &&
				(item.NativeDifficulty == "" || item.NativeDifficulty == e.difficulty) {
				continue
			}
		}
		updates = append(updates, item)
	}
	return updates, nil
}

func insertSubmissions(ctx context.Context, tx pgx.Tx, j job, items []platform.Submission) error {
	code := j.target.Platform
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	var batchID int64
	err = tx.QueryRow(ctx, `INSERT INTO source_batch (platform,channel,scope_key,fingerprint,phase,committed_at)
        VALUES($1,'api',$2,$3,'committed',now())
        ON CONFLICT(platform,channel,scope_key,fingerprint) DO UPDATE SET fingerprint=excluded.fingerprint
        RETURNING id`, code, fmt.Sprintf("account/%d", j.target.ID), fmt.Sprintf("%d:%x", j.id, sha256.Sum256(data))).Scan(&batchID)
	if err != nil {
		return err
	}
	batch := new(pgx.Batch)
	found := make(map[string]bool)
	for _, item := range items {
		if !found[item.ProblemKey] {
			if _, err := problem.Ensure(ctx, tx, problem.Ref{Platform: code, ExternalKey: item.ProblemKey, Name: item.ProblemName, Topics: item.Topics, NativeDifficulty: item.NativeDifficulty}); err != nil {
				return err
			}
			found[item.ProblemKey] = true
		}
		batch.Queue(`INSERT INTO submission (platform,external_id,account_id,problem_key,submitted_at,mode,verdict,is_final,batch_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
            ON CONFLICT(platform,external_id) DO UPDATE SET
              account_id=excluded.account_id,mode=excluded.mode,verdict=excluded.verdict,
              is_final=excluded.is_final,batch_id=excluded.batch_id
            WHERE submission.problem_key=excluded.problem_key AND submission.submitted_at=excluded.submitted_at
              AND (submission.account_id=excluded.account_id OR EXISTS (
                  SELECT 1 FROM oj_account a WHERE a.id=submission.account_id AND a.member_id=$10 AND a.disabled_at IS NOT NULL))`,
			code, item.ExternalID, j.target.ID, item.ProblemKey, item.SubmittedAt, item.Mode, item.Verdict, item.Final, batchID, j.target.MemberID)
	}
	result := tx.SendBatch(ctx, batch)
	defer result.Close()
	for range items {
		tag, err := result.Exec()
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errBinding
		}
	}
	return result.Close()
}
