package identity

import (
	"context"
	"errors"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultAdminCode = "admin"

// InitializeAdmin is an explicit deployment operation. Never run it on
// service startup or as part of migration. Existing credentials survive
// upgrades. A legacy pending account may be renamed in place, retaining its
// ID and audit history, but only before anyone has an active session for it.
func InitializeAdmin(ctx context.Context, pool *pgxpool.Pool, pendingCode, secret string) error {
	if !acceptableSecret(secret, 9) || pendingCode == DefaultAdminCode || pendingCode != "" && !validCode(pendingCode) {
		return errors.New("invalid initial administrator settings")
	}
	hash := encodePassword(secret)
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var id int64
		if pendingCode == "" {
			err := tx.QueryRow(ctx, `INSERT INTO member(code,display_name,role,password_hash,must_change_password)
                SELECT $1,'系统管理员','admin',$2,true
                WHERE NOT EXISTS(SELECT FROM member WHERE role='admin')
                RETURNING id`, DefaultAdminCode, hash).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `SELECT id FROM member WHERE code=$1 AND role='admin'
                AND archived_at IS NULL AND must_change_password FOR UPDATE`, pendingCode).Scan(&id); err != nil {
				return err
			}
			// Login locks the same row before creating a session. Recheck
			// sessions after the lock so a concurrent first login wins.
			tag, err := tx.Exec(ctx, `UPDATE member SET code=$2,password_hash=$3
                WHERE id=$1 AND NOT EXISTS(SELECT FROM app_session WHERE member_id=$1 AND expires_at>now())
                AND NOT EXISTS(SELECT FROM member WHERE role='admin' AND id<>$1)`, id, DefaultAdminCode, hash)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errors.New("administrator already in use")
			}
		}
		return httpx.Audit(ctx, tx, 0, "member.initialize", "member:"+asText(id), map[string]bool{"renamed": pendingCode != ""})
	})
}
