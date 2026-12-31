package identity

import (
	"context"
	"errors"
	"net/http"

	"acmmanager/server/internal/adapters/qqavatar"
	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// The QQ number is private to this endpoint. Only a revision is included in
// a session or roster, so image URLs don't reveal third-party identifiers.
type qqProfile struct {
	QQ            string `json:"qq"`
	AvatarVersion string `json:"avatarVersion"`
}

func (s *service) myQQ(w http.ResponseWriter, r *http.Request) {
	var v qqProfile
	err := s.pool.QueryRow(r.Context(), `SELECT coalesce(qq,''),coalesce(avatar_version::text,'')
        FROM member_qq WHERE member_id=$1`, httpx.Actor(r).ID).Scan(&v.QQ, &v.AvatarVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		failure(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, v)
}

// Lock in the same order as password resets. Revalidate the session after the
// remote fetch so an archived member or revoked session cannot update a profile.
func (s *service) writeQQ(r *http.Request, fn func(context.Context, pgx.Tx, int64) error) error {
	cookie, err := r.Cookie(s.cookieName)
	if err != nil {
		return errForbidden
	}
	id := httpx.Actor(r).ID
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var current int64
		err := tx.QueryRow(ctx, `SELECT m.id FROM member m JOIN app_session s ON s.member_id=m.id
            WHERE m.id=$1 AND m.archived_at IS NULL AND NOT m.must_change_password
              AND s.token_hash=$2 AND s.expires_at>clock_timestamp()
            FOR UPDATE OF m FOR SHARE OF s`, id, tokenHash(cookie.Value)).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return errForbidden
		}
		if err != nil {
			return err
		}
		return fn(ctx, tx, current)
	})
}

func (s *service) setQQ(w http.ResponseWriter, r *http.Request) {
	var input struct {
		QQ string `json:"qq"`
	}
	if !httpx.DecodeLimit(w, r, &input, 1024) {
		return
	}
	if !qqavatar.Valid(input.QQ) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "INVALID_QQ", "请填写 5 至 11 位数字的 QQ 号，首位不能是 0")
		return
	}

	// Reserve before network I/O. A newer PUT replaces the reservation and
	// DELETE removes it, even if the first binding hasn't finished yet.
	var requestID string
	err := s.writeQQ(r, func(ctx context.Context, tx pgx.Tx, id int64) error {
		return tx.QueryRow(ctx, `INSERT INTO member_qq(member_id) VALUES($1)
            ON CONFLICT(member_id) DO UPDATE SET refresh_id=excluded.refresh_id
            RETURNING refresh_id::text`, id).Scan(&requestID)
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	image := s.avatars.Fetch(r.Context(), input.QQ)
	var out struct {
		qqProfile
		AvatarUpdated bool `json:"avatarUpdated"`
	}
	out.AvatarUpdated = image != nil
	err = s.writeQQ(r, func(ctx context.Context, tx pgx.Tx, id int64) error {
		// Keep the old image only if a refresh of the same number failed.
		err := tx.QueryRow(ctx, `UPDATE member_qq SET qq=$2,
            avatar_png=CASE WHEN $3::bytea IS NOT NULL THEN $3 WHEN qq=$2 THEN avatar_png END,
            avatar_version=CASE WHEN $3::bytea IS NOT NULL THEN refresh_id WHEN qq=$2 THEN avatar_version END
            WHERE member_id=$1 AND refresh_id=$4::uuid
            RETURNING qq,coalesce(avatar_version::text,'')`, id, input.QQ, image, requestID).
			Scan(&out.QQ, &out.AvatarVersion)
		if err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, id, "member.qq.update", "member:"+asText(id), map[string]bool{"avatarUpdated": out.AvatarUpdated})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusConflict, "QQ_CHANGED", "QQ 绑定已变更，请刷新后重试")
		return
	}
	if err != nil {
		failure(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func (s *service) removeQQ(w http.ResponseWriter, r *http.Request) {
	err := s.writeQQ(r, func(ctx context.Context, tx pgx.Tx, id int64) error {
		tag, err := tx.Exec(ctx, "DELETE FROM member_qq WHERE member_id=$1", id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return httpx.Audit(ctx, tx, id, "member.qq.remove", "member:"+asText(id), struct{}{})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *service) avatar(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	actor := httpx.Actor(r)
	var data []byte
	err := s.pool.QueryRow(r.Context(), `SELECT q.avatar_png FROM member_qq q JOIN member m ON m.id=q.member_id
        WHERE q.member_id=$1 AND q.avatar_png IS NOT NULL AND
            (m.id=$2 OR $3='admin' OR ($3='coach' AND m.role='member'))`, id, actor.ID, actor.Role).Scan(&data)
	if err != nil {
		failure(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
