package collectors

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/collectorfile"
	"acmmanager/server/internal/consensus"
	"acmmanager/server/internal/platform"
)

// Rejection is a safe, expected outcome of an observation, distinct from a
// database error. Callers commit its diagnostic record, never a new result.
type Rejection struct {
	Message       string
	Retry         bool
	PreserveCache bool
}

func (e *Rejection) Error() string               { return e.Message }
func (e *Rejection) SyncFailure() (string, bool) { return e.Message, e.Retry }

type Decision struct {
	Board    platform.Standings
	Rejected *Rejection
}

type receipt struct {
	total, success, conflicts, duplicates int
	method, status                        string
	version                               *time.Time
}

// Resolve runs with the contest already locked, inside the caller's atomic
// cache or job transaction. Never wait for network calls here.
func (s *Service) Resolve(ctx context.Context, tx pgx.Tx, contestID int64, r Round) (Decision, error) {
	direct := len(r.samples) == 0
	if r.practice {
		return Decision{}, errIneligible
	}
	if direct && !s.registry.CanDelegate(r.code, false) {
		return Decision{Board: r.Board}, nil
	}
	var latestStart, latestVersion *time.Time
	err := tx.QueryRow(ctx, `SELECT max(started_at),max(updated_at) FILTER(WHERE status IN ('success','partial'))
        FROM collector_run WHERE contest_id=$1 AND status NOT IN ('stale','reduced')`, contestID).Scan(&latestStart, &latestVersion)
	if err != nil {
		return Decision{}, err
	}
	info := receipt{total: len(r.samples), method: "none", status: "failed"}
	var decision Decision
	var latest time.Time
	var groups map[int64][]platform.Standings
	var retry bool
	origin := "leader"
	var reduced bool
	if direct {
		// Keep the start of a standard read as well. A grant installed
		// in flight is newer than this snapshot even if it predates commit.
		info.total, info.success = 1, 1
		origin = "standard"
		latest = r.Board.UpdatedAt
		if latestStart != nil && r.Board.Limited && latest.IsZero() && latestVersion == nil {
			// An undated, truncated public view cannot establish that a
			// previously observed team member disappeared from the board.
			err = tx.QueryRow(ctx, `SELECT EXISTS (
			    SELECT FROM contest_automation a WHERE a.contest_id=$1
			      AND a.board IS NOT NULL AND a.matched>0
			      AND (NOT a.limited OR 'leader'=(
			        SELECT origin FROM collector_run WHERE contest_id=$1 AND status IN ('success','partial')
			        ORDER BY observed_at DESC,id DESC LIMIT 1)))`, contestID).Scan(&reduced)
			if err == nil && !reduced {
				reduced, err = s.missingPublicMatches(ctx, tx, contestID, r)
			}
			if err != nil {
				return Decision{}, err
			}
		}
	} else {
		groups, retry, err = s.revalidate(ctx, tx, r, &info)
		if err != nil {
			return Decision{}, err
		}
		for _, boards := range groups {
			for _, b := range boards {
				if b.UpdatedAt.After(latest) {
					latest = b.UpdatedAt
				}
			}
		}
	}
	if !latest.IsZero() {
		info.version = &latest
	}
	switch {
	case latestStart != nil && r.started.Before(*latestStart) && (latestVersion == nil || !latest.After(*latestVersion)),
		info.success > 0 && latestVersion != nil && latest.Before(*latestVersion):
		info.status = "stale"
		decision.Rejected = &Rejection{Message: "本轮未能确认更新，已保留较新结果", PreserveCache: true}
	case reduced:
		info.status = "reduced"
		decision.Rejected = &Rejection{Message: "当前榜单可见范围受限，无法确认更新，已保留原榜。请检查组长授权或补录终榜", PreserveCache: true}
	case direct:
		info.status, info.method = "success", "single"
		if r.Board.Limited {
			info.status = "partial"
		}
		decision.Board = r.Board
		decision.Board.Notice = "本次使用常规采集来源。" + decision.Board.Notice
	case info.success == 0:
		decision.Rejected = &Rejection{Message: "未取得可用的组长终榜，请检查授权状态、平台可见范围和终测进度", Retry: retry}
	default:
		result, mergeErr := mergeOwners(groups, latest)
		info.conflicts, info.duplicates = result.Conflicts, result.Duplicates
		if mergeErr != nil {
			info.status, info.method = "conflict", "conflict"
			decision.Rejected = &Rejection{Message: "组长来源结果冲突，已暂停本轮导入，请核对平台终榜后重试"}
		} else {
			info.method, info.status = result.Method, "success"
			decision.Board = result.Board
			if info.success < info.total || result.Board.Limited {
				info.status = "partial"
			}
			if info.success < info.total {
				decision.Board.Limited = true
			}
			notice := fmt.Sprintf("组长来源 %d/%d 可用。", info.success, info.total)
			if info.method == "consensus" {
				notice += "存在分歧，已按独立组长的严格多数核对，请特别复核。"
			}
			if info.method == "latest" {
				notice += "优先采用平台标明的最新版本。"
			}
			if info.status == "partial" {
				notice += "部分来源或覆盖范围受限，不据此推断缺席。"
			}
			decision.Board.Notice = notice + decision.Board.Notice
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO collector_run(contest_id,started_at,updated_at,total,success,conflicts,duplicates,method,status,origin)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, contestID, r.started, info.version, info.total, info.success, info.conflicts, info.duplicates, info.method, info.status, origin)
	if err != nil {
		return Decision{}, err
	}
	if decision.Rejected != nil && !decision.Rejected.PreserveCache {
		// A conflict or total failure must not leave an older preview usable.
		// Manual files, published scores and coach decisions are untouched.
		if _, err = tx.Exec(ctx, `UPDATE contest_automation SET last_error=$2,attempted_at=clock_timestamp() WHERE contest_id=$1`, contestID, decision.Rejected.Message); err != nil {
			return Decision{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE source_batch SET phase='rejected',staged=NULL,
            fingerprint='superseded.'||id::text||'.'||fingerprint
            WHERE channel='api' AND platform=$1 AND scope_key='results:'||$2::bigint::text AND phase='preview'`, r.code, contestID); err != nil {
			return Decision{}, err
		}
	}
	return decision, nil
}

// Two public captures can both be limited while covering different people.
// Keep the previous cache if a still-verified member is missing. Compare
// identities, not row counts, and never send unrelated platform users to SQL.
func (s *Service) missingPublicMatches(ctx context.Context, tx pgx.Tx, contestID int64, r Round) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT a.external_key FROM contest_automation c
	    CROSS JOIN LATERAL jsonb_array_elements(NULLIF(c.board->'data'->'rows','null'::jsonb)) AS item(row_data)
	    JOIN member m ON m.code=item.row_data->'values'->>1
	    JOIN oj_account a ON a.member_id=m.id AND a.external_key=item.row_data->'values'->>0
	    WHERE c.contest_id=$1 AND c.matched>0 AND a.platform=$2
	      AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL
	      AND m.role='member' AND m.archived_at IS NULL
	    ORDER BY m.id,a.id FOR SHARE OF m,a`, contestID, r.code)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	missing := make(map[string]bool)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return false, err
		}
		missing[key] = true
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, entry := range r.Board.Entries {
		if len(missing) == 0 {
			break
		}
		if entry.Team || len(entry.Accounts) > 1 {
			continue
		}
		key := entry.Key
		if len(entry.Accounts) == 1 {
			key = entry.Accounts[0]
		}
		if normalized, err := s.registry.NormalizeAccount(r.code, key); err == nil {
			delete(missing, normalized)
		}
	}
	return len(missing) > 0, nil
}

// Each leader gets one vote even when more than one verified account was
// enabled. Independent accounts can still contribute non-overlapping facts.
func mergeOwners(groups map[int64][]platform.Standings, latest time.Time) (consensus.Result, error) {
	unique := make([]platform.Standings, 0, len(groups))
	skipped, duplicates := 0, 0
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		observations := groups[id]
		active := make([]platform.Standings, 0, len(observations))
		for _, board := range observations {
			if board.UpdatedAt.Equal(latest) {
				active = append(active, board)
			} else {
				skipped++
			}
		}
		switch len(active) {
		case 0:
			continue
		case 1:
			unique = append(unique, active[0])
		default:
			combined, err := consensus.Merge(active)
			if err != nil {
				return combined, err
			}
			duplicates += combined.Duplicates
			unique = append(unique, combined.Board)
		}
	}
	result, err := consensus.Merge(unique)
	result.Duplicates += duplicates
	if err == nil && skipped > 0 && (result.Method == "single" || result.Method == "unanimous") {
		result.Method = "latest"
	}
	return result, err
}

func (s *Service) revalidate(ctx context.Context, tx pgx.Tx, r Round, info *receipt) (map[int64][]platform.Standings, bool, error) {
	current, err := roster(ctx, tx, r.code, true)
	if err != nil {
		return nil, false, err
	}
	// A newly added or reassigned identity needs a fresh remote read. A
	// withdrawal alone can be handled locally without losing other sources.
	for uid, id := range current {
		if r.roster[uid] != id {
			return nil, false, errRosterChange
		}
	}
	removed := len(current) != len(r.roster)
	accepted, retry, err := s.recheck(ctx, tx, r)
	if err != nil {
		return nil, false, err
	}
	groups := map[int64][]platform.Standings{}
	for _, src := range accepted {
		if removed {
			src.board.Entries = slices.DeleteFunc(slices.Clone(src.board.Entries), func(e platform.Entry) bool { return current[e.Key] == 0 })
			src.board.Limited = true
			src.board.RankCount = nil
		}
		groups[src.owner] = append(groups[src.owner], src.board)
		info.success++
	}
	return groups, retry, nil
}

// Authorizations can change while a worker waits or reads another page.
// Lock verified account ownership and active grants in a stable order.
func (s *Service) recheck(ctx context.Context, tx pgx.Tx, r Round) ([]sample, bool, error) {
	rows, err := tx.Query(ctx, activeGrants+" ORDER BY m.id,g.id FOR SHARE OF m,a FOR UPDATE OF g", r.code)
	if err != nil {
		return nil, false, err
	}
	grants, err := pgx.CollectRows(rows, scanGrant)
	if err != nil {
		return nil, false, err
	}
	live := make(map[int64]grant, len(grants))
	for _, g := range grants {
		live[g.id] = g
	}
	accepted := make([]sample, 0, len(r.samples))
	retry := false
	for _, src := range r.samples {
		g, ok := live[src.id]
		if !ok || src.owner != g.owner || src.uid != g.uid || src.account != g.account || !src.changed.Equal(g.changed) {
			continue
		}
		if src.modified.IsZero() {
			retry = retry || src.retry
			continue
		}
		modified, ok := collectorfile.Ready(s.dir, r.code, src.id)
		if !ok || !modified.Equal(src.modified) {
			continue
		}
		if src.state == "" || src.state == "unconfigured" {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE collector_grant
            SET status=$2,checked_at=clock_timestamp(),succeeded_at=CASE WHEN $3 THEN clock_timestamp() ELSE succeeded_at END
            WHERE id=$1 AND revoked_at IS NULL AND (checked_at IS NULL OR checked_at<=$4)`, g.id, src.state, src.board.Final || src.profile != nil, r.started); err != nil {
			return nil, false, err
		}
		if !src.board.Final && src.profile == nil {
			retry = retry || src.retry
			continue
		}
		accepted = append(accepted, src)
	}
	return accepted, retry, nil
}

var errRosterChange = errors.New("verified roster changed during collection")
