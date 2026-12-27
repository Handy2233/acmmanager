package contests

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/problem"
)

// Save only the normalized rows used by the review screen. Do not persist
// unrecognized entrants, platform responses, nicknames or account details.
type snapshot struct {
	Data    sourceData `json:"data"`
	matched int
	Missing []string `json:"missing,omitempty"`
	Partial bool     `json:"partial,omitempty"`
	Notice  string   `json:"-"`
}

// CacheStandings runs inside the scheduler's transaction. No attendance,
// reviewed results or import batch is created.
func CacheStandings(ctx context.Context, tx pgx.Tx, contestID int64, board platform.Standings) error {
	_, _, err := capture(ctx, tx, contestID, board, true)
	return err
}

// The coach's explicit refresh and the scheduled fetch share exactly the
// same locks, filtering, metadata rules and invalidation of stale previews.
func capture(ctx context.Context, tx pgx.Tx, contestID int64, board platform.Standings, requireAuto bool) (*target, snapshot, error) {
	if !board.Final {
		return nil, snapshot{}, invalid("比赛尚未完成终测或榜单未解封")
	}
	var code, phase, eventKey string
	var discovered, verified, ended bool
	err := tx.QueryRow(ctx, `SELECT c.platform,c.phase,c.event_key,c.problem_list_verified,c.ends_at<=now(),
	    EXISTS(SELECT FROM contest_automation WHERE contest_id=c.id)
	    FROM contest c WHERE c.id=$1 AND c.format='solo' FOR UPDATE`, contestID).
		Scan(&code, &phase, &eventKey, &verified, &ended, &discovered)
	if err != nil {
		return nil, snapshot{}, err
	}
	if requireAuto && !discovered {
		return nil, snapshot{}, conflict("仅自动收录的场次可缓存终榜")
	}
	if phase == "cancelled" || !ended {
		return nil, snapshot{}, invalid("仅可采集已结束且未取消的比赛")
	}
	if discovered && phase != "final" {
		if err = completeEvent(ctx, tx, contestID, code, eventKey, verified, board); err != nil {
			return nil, snapshot{}, err
		}
	}
	// The upstream ceiling is a fact about the paper, independent of a
	// coach's override. Never silently change a finalized event's basis.
	if phase != "final" && board.FullScore != nil && (board.Ruleset == "ioi" || board.Ruleset == "oi") {
		if _, err = tx.Exec(ctx, `UPDATE contest SET platform_full_score=$2
             WHERE id=$1 AND platform_full_score IS DISTINCT FROM $2
               AND ruleset IN ('ioi','oi')`, contestID, *board.FullScore); err != nil {
			return nil, snapshot{}, err
		}
	}
	t, err := loadTarget(ctx, tx, code, idString(contestID), sourceData{Kind: "results", ContestID: contestID})
	if err != nil {
		return nil, snapshot{}, err
	}
	conflicts := t.problemConflicts(board.Problems)
	d, missingRanks, err := t.fromStandings(board, conflicts)
	if err != nil {
		return nil, snapshot{}, err
	}
	snap := snapshot{Data: d, Missing: missingRanks, Partial: board.Limited || board.Subset, Notice: board.Notice}
	if len(conflicts) > 0 {
		snap.Notice += "场内题号 " + strings.Join(slices.Sorted(maps.Keys(conflicts)), "、") +
			" 的外站题号与本地映射不符，已跳过这些题的逐题成绩。请核对题单后再定榜。"
	} else if len(t.Problems) == 0 {
		snap.Notice += "本场未配置题单，仅核对个人总榜。"
	}
	if err = snap.identify(t); err != nil {
		return nil, snapshot{}, err
	}
	if err = snap.Data.supersede(ctx, tx, t.Platform); err != nil {
		return nil, snapshot{}, err
	}
	if discovered {
		_, err = tx.Exec(ctx, `UPDATE contest_automation SET
		    fetched_at=clock_timestamp(),matched=$2,limited=$3,notice=$4,last_error='',board=$5::jsonb
		    WHERE contest_id=$1`, contestID, snap.matched, board.Limited, snap.Notice, snap)
	}
	return t, snap, err
}

// Official metadata is supplementary. Never replace an existing mapping,
// a verified paper, a finalized board or coach-maintained problem metadata.
func completeEvent(ctx context.Context, tx pgx.Tx, id int64, code, eventKey string, verified bool, board platform.Standings) error {
	ruleset := ""
	if !verified && validRuleset(board.Ruleset) && board.Ruleset != "other" {
		ruleset = board.Ruleset
	}
	if _, err := tx.Exec(ctx, `UPDATE contest SET phase='provisional',
	    ruleset=CASE WHEN ruleset='other' AND $2<>'' THEN $2 ELSE ruleset END
	    WHERE id=$1 AND (phase='scheduled' OR ($2<>'' AND ruleset='other'))`, id, ruleset); err != nil {
		return err
	}
	if verified || len(board.Problems) == 0 {
		return nil
	}
	if len(board.Problems) > 200 {
		return invalid("单场最多设置 200 道题目")
	}
	seen := make(map[string]bool, len(board.Problems))
	for _, p := range board.Problems {
		label := strings.ToUpper(strings.TrimSpace(p.Label))
		if !labelPattern.MatchString(label) || seen[label] {
			return invalid("终榜题号为空、重复或格式不正确")
		}
		seen[label] = true
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM contest_problem WHERE contest_id=$1 AND label=$2)`, id, label).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		ref := problem.Ref{Platform: code, ExternalKey: strings.TrimSpace(p.ExternalKey), Name: p.Name}
		if ref.ExternalKey == "" {
			ref.Platform = "local"
			ref.ExternalKey = eventKey + "/" + label
		}
		problemID, err := problem.Ensure(ctx, tx, ref)
		if errors.Is(err, problem.ErrInvalid) {
			return invalid("终榜题目 " + label + " 的题号或名称无效")
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO contest_problem(contest_id,label,problem_id) VALUES($1,$2,$3)
		    ON CONFLICT DO NOTHING`, id, label, problemID); err != nil {
			return err
		}
	}
	return nil
}

// A failed or newer fetch must not fall back silently to an earlier success.
const availableCollection = ` FROM contest_automation WHERE contest_id=$1
    AND board IS NOT NULL AND fetched_at IS NOT NULL AND last_error=''
    AND (attempted_at IS NULL OR attempted_at<=fetched_at) FOR SHARE`

func loadSnapshot(ctx context.Context, tx pgx.Tx, t *target) (snapshot, error) {
	if !t.Discovered {
		return snapshot{}, conflict("仅自动收录的比赛可以使用已采集终榜")
	}
	var snap snapshot
	err := tx.QueryRow(ctx, "SELECT board,notice"+availableCollection, t.ContestID).Scan(&snap, &snap.Notice)
	if errors.Is(err, pgx.ErrNoRows) {
		return snapshot{}, conflict("暂无可用的终榜缓存，请等待采集完成或重新同步")
	}
	if err != nil {
		return snapshot{}, err
	}
	d := snap.Data
	if d.ContestID != t.ContestID || d.Kind != "results" || d.CacheKey == "" || (len(d.Rows) > 0 && !d.wellFormed()) {
		return snapshot{}, conflict("终榜缓存无效，请重新同步")
	}
	if err := snap.identify(t); err != nil {
		return snapshot{}, err
	}
	if snap.Data.CacheKey != d.CacheKey || snap.Data.CompleteKey != d.CompleteKey {
		return snapshot{}, conflict("队员绑定或比赛题目映射已变化，请重新同步终榜")
	}
	// A subsequent coach correction may already have resolved a missing rank.
	snap.Missing = slices.DeleteFunc(snap.Missing, func(key string) bool {
		r := t.Results[key]
		return !r.FromAPI || r.Rank == nil
	})
	return snap, nil
}

func (s *service) collectedPreview(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	p, err := reviewStandings(r.Context(), s.db, httpx.Actor(r).ID, id, nil)
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, p)
}
