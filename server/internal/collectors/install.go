package collectors

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"

	"acmmanager/server/internal/collectorfile"
	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// Install accepts one operator-provided session through the CLI. The caller
// cannot choose its file path, platform, member or UID. Only active consent
// enables provisioning. Actual identity is checked by the remote adapter.
func (s *Service) Install(ctx context.Context, id int64, input io.Reader) error {
	if input == nil || id <= 0 || !collectorfile.Configured(s.dir) {
		return errIneligible
	}
	// Consume stdin before taking any database locks.
	raw, err := io.ReadAll(io.LimitReader(input, 8193))
	defer clear(raw)
	if err != nil || len(raw) == 0 || len(raw) > 8192 {
		return errors.New("invalid source authorization")
	}
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var code string
		if err := tx.QueryRow(ctx, `SELECT a.platform FROM member m JOIN oj_account a ON a.member_id=m.id
            JOIN collector_grant g ON g.account_id=a.id WHERE g.id=$1 AND g.revoked_at IS NULL
            AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL AND m.is_leader
            AND m.role='member' AND m.archived_at IS NULL AND NOT m.must_change_password
            FOR SHARE OF m,a FOR UPDATE OF g`, id).Scan(&code); err != nil {
			return err
		}
		if !s.registry.ValidSession(code, raw) {
			return errIneligible
		}
		if err := collectorfile.Install(s.dir, code, id, bytes.NewReader(raw)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE collector_grant SET status='ready',changed_at=clock_timestamp(),
            checked_at=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, 0, "collector.install", "grant:"+strconv.FormatInt(id, 10), map[string]string{"platform": code})
	})
}
