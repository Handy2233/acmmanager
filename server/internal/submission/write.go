// Package submission persists normalized training events from authorized
// file imports and platform clients inside the caller's batch transaction.
package submission

import (
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/problem"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

var ErrOwnership = errors.New("submission identity changed")

type Record struct {
	AccountID, MemberID int64
	Data                platform.Submission
}

// Write never reassigns a submission to another member, task or timestamp.
func Write(ctx context.Context, tx pgx.Tx, code string, batchID int64, rows []Record) error {
	batch := new(pgx.Batch)
	found := make(map[string]bool)
	for _, row := range rows {
		item := row.Data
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
			code, item.ExternalID, row.AccountID, item.ProblemKey, item.SubmittedAt, item.Mode, item.Verdict, item.Final, batchID, row.MemberID)
	}
	result := tx.SendBatch(ctx, batch)
	defer result.Close()
	for range rows {
		tag, err := result.Exec()
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrOwnership
		}
	}
	return result.Close()
}
