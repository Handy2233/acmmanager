package performance

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
)

type ruleInput struct {
	Level     *int            `json:"level"`
	FullScore json.RawMessage `json:"fullScore"`
	Excluded  *bool           `json:"excluded"`
	Reason    string          `json:"reason"`
	Revision  *int            `json:"revision"`
}

type invalid string

func (e invalid) Error() string { return string(e) }

var errChanged = errors.New("different scoring revision")

func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("PUT /api/v1/contests/{id}/scoring", httpx.RequireCoach(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.ID(w, r, "id")
		if !ok {
			return
		}
		var in ruleInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		ctx := r.Context()
		err := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{}, func(tx pgx.Tx) error {
			return in.save(ctx, tx, id, httpx.Actor(r).ID)
		})
		var input invalid
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			httpx.Error(w, r, 404, "NOT_FOUND", "未找到比赛")
		case errors.Is(err, errChanged):
			httpx.Error(w, r, 409, "STALE_SCORING", "难度设置已由其他教练更新，请刷新后再试")
		case errors.As(err, &input):
			httpx.Error(w, r, 422, "INVALID_SCORING", string(input))
		case err != nil:
			httpx.Internal(w, r, err)
		default:
			httpx.JSON(w, http.StatusOK, map[string]string{"id": strconv.FormatInt(id, 10)})
		}
	}))
}

func (in ruleInput) save(ctx context.Context, tx pgx.Tx, id, actorID int64) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Level == nil || *in.Level < 0 || *in.Level > 4 || in.Excluded == nil || in.Revision == nil || *in.Revision < 0 ||
		in.Reason == "" || utf8.RuneCountInString(in.Reason) > 240 || strings.ContainsRune(in.Reason, 0) {
		return invalid("请指定难度、排除状态、版本和 1 至 240 字的调整原因")
	}
	var maxScore *float64
	if json.Unmarshal(in.FullScore, &maxScore) != nil || maxScore != nil && (*maxScore <= 0 || *maxScore > 1e9 || math.IsNaN(*maxScore)) {
		return invalid("请填写正数满分（上限 10 亿）或清空以恢复默认")
	}

	// Changes to the automatic paper, manual results and scoring policy all
	// serialize on the contest row. The revision protects stale coach forms.
	var phase, ruleset string
	if err := tx.QueryRow(ctx, "SELECT phase,ruleset FROM contest WHERE id=$1 FOR UPDATE", id).Scan(&phase, &ruleset); err != nil {
		return err
	}
	if phase == "cancelled" {
		return invalid("已取消的比赛不能调整难度")
	}
	rules, err := Rules(ctx, tx, []int64{id}, true)
	if err != nil {
		return err
	}
	prior, ok := rules[id]
	if !ok {
		return invalid("仅牛客系列赛或 Codeforces 分区个人赛可以调整难度")
	}
	if prior.Revision != *in.Revision {
		return errChanged
	}
	level := *in.Level
	if level == prior.DefaultLevel {
		level = 0
	}
	if maxScore != nil {
		if !pointBased(ruleset) {
			return invalid("仅 OI 和 IOI 计分赛支持设置满分")
		}
		var tooLow bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM result WHERE contest_id=$1 AND score>$2::float8)", id, *maxScore).Scan(&tooLow); err != nil {
			return err
		}
		if tooLow && !*in.Excluded {
			return invalid("满分低于已登记分数，请先核对总榜")
		}
		if prior.SuggestedFullScore != nil && *maxScore == *prior.SuggestedFullScore {
			maxScore = nil
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO contest_scoring(contest_id,level,full_score,excluded,reason,revision,changed_by)
        VALUES($1,$2,$3,$4,$5,1,$6)
        ON CONFLICT(contest_id) DO UPDATE SET level=EXCLUDED.level,full_score=EXCLUDED.full_score,
        excluded=EXCLUDED.excluded,reason=EXCLUDED.reason,revision=contest_scoring.revision+1,
        changed_by=EXCLUDED.changed_by,changed_at=now()`, id, level, maxScore, *in.Excluded, in.Reason, actorID); err != nil {
		return err
	}
	return httpx.Audit(ctx, tx, actorID, "contest.scoring", "contest:"+strconv.FormatInt(id, 10), map[string]any{
		"before": prior, "level": level, "fullScore": maxScore, "excluded": *in.Excluded, "reason": in.Reason, "revision": prior.Revision + 1,
	})
}
