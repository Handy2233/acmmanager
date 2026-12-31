package identity

import (
	"net/http"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// Keep leadership separate from general member editing. Coaches can add
// students but may never delegate collection privileges on their own.
func (s *service) leader(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.Role != "admin" || actor.ID <= 0 || actor.Archived {
		failure(w, r, errForbidden)
		return
	}
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if input.Enabled == nil {
		httpx.Error(w, r, 422, "INVALID_LEADER", "请选择授予或撤销组长职责")
		return
	}
	var target httpx.User
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var current bool
		if err := tx.QueryRow(ctx, `SELECT role='admin' AND archived_at IS NULL AND NOT must_change_password
            FROM member WHERE id=$1 FOR SHARE`, actor.ID).Scan(&current); err != nil {
			return err
		}
		if !current {
			return errForbidden
		}
		if err := tx.QueryRow(ctx, `SELECT id,code,display_name,role,archived_at IS NOT NULL,must_change_password,is_leader,
            coalesce((SELECT avatar_version::text FROM member_qq WHERE member_id=$1),'')
            FROM member WHERE id=$1 FOR UPDATE`, id).Scan(&target.ID, &target.Code, &target.DisplayName, &target.Role,
			&target.Archived, &target.MustChangePassword, &target.IsLeader, &target.AvatarVersion); err != nil {
			return err
		}
		if target.Role != "member" || target.Archived {
			return errForm
		}
		if target.IsLeader == *input.Enabled {
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE member SET is_leader=$1 WHERE id=$2", *input.Enabled, id); err != nil {
			return err
		}
		target.IsLeader = *input.Enabled
		return httpx.Audit(ctx, tx, actor.ID, "member.leader", "member:"+asText(id), map[string]bool{"enabled": target.IsLeader})
	})
	if err == errForm {
		httpx.Error(w, r, 422, "INVALID_LEADER", "仅可为在队队员设置组长职责")
		return
	}
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, target)
}
