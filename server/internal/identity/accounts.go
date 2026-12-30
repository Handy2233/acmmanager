package identity

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5"
)

type account struct {
	ID           int64      `json:"id,string"`
	MemberID     int64      `json:"memberId,string"`
	Platform     string     `json:"platform"`
	ExternalKey  string     `json:"externalKey"`
	Verified     bool       `json:"verified"`
	CoveredFrom  *time.Time `json:"coveredFrom"`
	CoveredUntil *time.Time `json:"coveredUntil"`
	ProfileAt    *time.Time `json:"profileAt"`
}

func (s *service) accounts(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.Role != "member" && actor.Role != "coach" {
		failure(w, r, errForbidden)
		return
	}
	rows, err := s.pool.Query(r.Context(), `SELECT a.id,a.member_id,a.platform,a.external_key,a.verified_at IS NOT NULL,a.covered_from,a.covered_until,p.observed_at
        FROM oj_account a JOIN member m ON m.id=a.member_id
        LEFT JOIN account_practice p ON p.account_id=a.id
        WHERE a.disabled_at IS NULL AND m.archived_at IS NULL AND ($1 OR a.member_id=$2) ORDER BY a.verified_at IS NOT NULL,a.id DESC`, actor.Role == "coach", actor.ID)
	if err != nil {
		failure(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[account])
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, list)
}

func (s *service) bind(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	actor := httpx.Actor(r)
	if actor.Role != "coach" && !(actor.Role == "member" && actor.ID == id) {
		failure(w, r, errForbidden)
		return
	}
	var in struct{ Platform, ExternalKey string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	key, err := s.registry.NormalizeAccount(in.Platform, in.ExternalKey)
	if errors.Is(err, platform.ErrUnsupported) || errors.Is(err, platform.ErrUnknown) {
		httpx.Error(w, r, 422, "CAPABILITY_UNSUPPORTED", "平台不可用或未开放账号绑定")
		return
	}
	if err != nil || len(key) > 100 || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		httpx.Error(w, r, 422, "INVALID_KEY", "平台账号格式有误，请检查平台与账号标识")
		return
	}
	ctx := r.Context()
	var binding int64
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var locked int64
		if err := tx.QueryRow(ctx, "SELECT id FROM member WHERE id=$1 AND role='member' AND archived_at IS NULL FOR UPDATE", id).Scan(&locked); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM oj_account WHERE member_id=$1 AND disabled_at IS NULL AND verified_at IS NULL`, id).Scan(&count); err != nil {
			return err
		}
		if count >= 8 {
			return errForbidden
		}
		if err := tx.QueryRow(ctx, `INSERT INTO oj_account(member_id,platform,external_key) VALUES($1,$2,$3) RETURNING id`, id, in.Platform, key).Scan(&binding); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, actor.ID, "account.bind", "account:"+asText(binding), map[string]string{"platform": in.Platform, "memberId": asText(id)})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 201, map[string]string{"id": asText(binding)})
}

func (s *service) verify(w http.ResponseWriter, r *http.Request)  { s.changeBinding(w, r, true) }
func (s *service) disable(w http.ResponseWriter, r *http.Request) { s.changeBinding(w, r, false) }
func (s *service) changeBinding(w http.ResponseWriter, r *http.Request, verify bool) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	actor := httpx.Actor(r)
	if actor.Role != "coach" && (verify || actor.Role != "member") {
		failure(w, r, errForbidden)
		return
	}
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var member int64
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT a.member_id,a.verified_at IS NOT NULL FROM oj_account a JOIN member m ON a.member_id=m.id
           WHERE a.id=$1 AND a.disabled_at IS NULL AND (m.archived_at IS NULL OR NOT $2) AND ($3 OR a.member_id=$4)
           FOR UPDATE OF a`, id, verify, actor.Role == "coach", actor.ID).Scan(&member, &verified); err != nil {
			return err
		}
		action := "account.disable"
		sql := "UPDATE oj_account SET disabled_at=now() WHERE id=$1"
		if verify {
			if verified {
				return nil
			}
			action = "account.verify"
			sql = "UPDATE oj_account SET verified_at=now() WHERE id=$1"
		}
		if _, err := tx.Exec(ctx, sql, id); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, actor.ID, action, "account:"+asText(id), map[string]string{"memberId": asText(member)})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	if verify {
		httpx.JSON(w, 200, map[string]string{"id": asText(id)})
	} else {
		w.WriteHeader(204)
	}
}
