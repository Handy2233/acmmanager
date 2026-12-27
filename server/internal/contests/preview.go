package contests

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/problem"
)

func (s *service) preview(w http.ResponseWriter, r *http.Request) {
	u, err := readUpload(w, r, s.registry)
	if err != nil {
		failure(w, r, err)
		return
	}
	rows, err := parseCSV(u.data, u.kind)
	if err != nil {
		failure(w, r, err)
		return
	}
	ctx := r.Context()
	actor := httpx.Actor(r)
	var result Preview
	err = s.write(ctx, func(tx pgx.Tx) error {
		d := sourceData{Kind: u.kind, Rows: rows}
		t, err := loadTarget(ctx, tx, u.platform, u.scope, d)
		if err != nil {
			return err
		}
		d.ContestID = t.ContestID
		result, err = stage(ctx, tx, actor.ID, "file", d, t)
		return err
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, result)
}

// PreviewStandings stages an unfrozen individual scoreboard using only verified
// accounts eligible for the event. Team entries and unrelated participants are
// discarded before storage. A coach must still explicitly confirm the preview.
func PreviewStandings(ctx context.Context, db *pgxpool.Pool, actorID, contestID int64, board platform.Standings) (Preview, error) {
	return reviewStandings(ctx, db, actorID, contestID, &board)
}

// PreviewStandingsTx lets the job owner commit the preview and its completion
// together. Begin on a pgx.Tx creates a savepoint: a rejected write rolls back,
// but an empty final board still supersedes a previous preview. On a validation
// error the caller should record the failed job and commit that invalidation.
func PreviewStandingsTx(ctx context.Context, tx pgx.Tx, actorID, contestID int64, board platform.Standings) (Preview, error) {
	return reviewStandings(ctx, tx, actorID, contestID, &board)
}

type reviewStore interface {
	Begin(context.Context) (pgx.Tx, error)
}

func reviewStandings(ctx context.Context, db reviewStore, actorID, contestID int64, board *platform.Standings) (Preview, error) {
	var result Preview
	var emptyBoard error
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var authorized bool
		if err := tx.QueryRow(ctx,
			"SELECT EXISTS(SELECT FROM member WHERE id=$1 AND role='coach' AND archived_at IS NULL)",
			actorID).Scan(&authorized); err != nil {
			return err
		}
		if !authorized {
			return &ValidationError{403, "FORBIDDEN", "仅在队教练可同步榜单"}
		}
		var t *target
		var snap snapshot
		var err error
		if board != nil {
			t, snap, err = capture(ctx, tx, contestID, *board, false)
		} else {
			t, err = loadTarget(ctx, tx, "", idString(contestID), sourceData{Kind: "results", ContestID: contestID})
			if err == nil {
				snap, err = loadSnapshot(ctx, tx, t)
			}
		}
		if err != nil {
			return err
		}
		d, missingRanks := snap.Data, snap.Missing
		var issues []Issue
		if len(missingRanks) > 0 {
			keys := strings.Join(missingRanks[:min(len(missingRanks), previewLimit)], "、")
			if len(missingRanks) > previewLimit {
				keys += "等"
			}
			message := fmt.Sprintf("完整终榜缺少 %d 个此前从平台确认的名次（%s），原成绩已保留。请核对原榜。名次失效时，请用总榜 CSV 留空 rank_no 并填写已核实的通过数或分数。如果原记录只有名次，请先撤回定榜。", len(missingRanks), keys)
			issues = append(issues, Issue{1, "rank_no", message})
		}
		if len(d.Rows) == 0 {
			// Even an empty final board can supersede a prior non-empty one.
			// Commit that invalidation before returning the validation error.
			switch {
			case len(issues) > 0:
				emptyBoard = invalid(issues[0].Reason)
			case snap.Partial:
				emptyBoard = invalid("平台仅返回部分榜单，在可见范围内没有匹配的已核验账号。请核对访问范围或补录终榜，不能据此判定缺席")
			default:
				emptyBoard = invalid("没有匹配的个人成绩，请核对参赛名单和已核验的平台账号")
			}
			return nil
		}
		result, err = stage(ctx, tx, actorID, "api", d, t, issues...)
		result.Notice = snap.Notice
		if len(issues) > 0 {
			result.Notice += issues[0].Reason
		}
		return err
	})
	if err != nil {
		return Preview{}, err
	}
	return result, emptyBoard
}

// A label alone is meaningful for a locally defined problem. When the team
// assigned external problem IDs, match the provider and one of its aliases.
func (t *target) problemConflicts(problems []platform.ContestProblem) map[string]bool {
	conflicts := make(map[string]bool)
	for _, p := range problems {
		label := strings.ToUpper(strings.TrimSpace(p.Label))
		refs := t.ExternalRefs[label]
		key := problem.NormalizeKey(t.Platform, p.ExternalKey)
		if len(refs) == 0 || key == "" {
			continue
		}
		if !slices.ContainsFunc(refs, func(ref externalRef) bool {
			return ref.Platform == t.Platform && problem.NormalizeKey(ref.Platform, ref.Key) == key
		}) {
			conflicts[label] = true
		}
	}
	return conflicts
}

func (t *target) fromStandings(board platform.Standings, conflicts map[string]bool) (sourceData, []string, error) {
	d := sourceData{Kind: "results", ContestID: t.ContestID}
	missingRanks := map[string]bool{}
	if !board.Limited && !board.Subset {
		for key, r := range t.Results {
			if r.FromAPI && r.Rank != nil {
				missingRanks[key] = true
			}
		}
	}
	codes := make(map[int64]string)
	for code, id := range t.Roster {
		codes[id] = code
	}
	for _, entry := range board.Entries {
		if entry.Team || len(entry.Accounts) > 1 {
			continue
		}
		key := entry.Key
		if len(entry.Accounts) == 1 {
			key = entry.Accounts[0]
		}
		key = canonical(t.Platform, key)
		if entry.Rank != nil && *entry.Rank > 0 {
			delete(missingRanks, key)
		}
		b := t.Accounts[key]
		code, found := codes[b.MemberID]
		if !found || !b.Verified {
			continue
		}
		item := resultValue{EntryKey: key, Rank: entry.Rank, Solved: entry.Solved, Score: entry.Score, Penalty: entry.PenaltyMinutes}
		d.Rows = append(d.Rows, PreviewRow{Row: len(d.Rows) + 2, Values: item.values(code)})
		for _, c := range entry.Cells {
			label := strings.ToUpper(strings.TrimSpace(c.Label))
			if _, ok := t.Problems[label]; !ok || conflicts[label] {
				continue
			}
			cell := cellValue{
				EntryKey: key, Label: label, Outcome: c.Outcome, Score: c.Score,
				WrongBeforeAC: c.WrongBeforeAC, FirstACSeconds: c.FirstACSeconds,
			}
			d.Cells = append(d.Cells, PreviewRow{Row: len(d.Cells) + 2, Values: cell.values()})
		}
		if len(d.Rows)+len(d.Cells) > maxRows {
			return d, nil, invalid("匹配的总榜与逐题结果超过 20000 行，请分批导入")
		}
	}
	return d, slices.Sorted(maps.Keys(missingRanks)), nil
}

// Only the observed team results matter. Ignore display order, unrelated
// participants and the requesting coach when detecting a changed final board.
func (snap *snapshot) identify(t *target) error {
	if !t.Discovered && snap.Partial {
		return nil
	}
	d := &snap.Data
	values := func(rows []PreviewRow) [][]string {
		out := make([][]string, len(rows))
		for i, r := range rows {
			out[i] = r.Values
		}
		slices.SortFunc(out, slices.Compare[[]string])
		return out
	}
	// Also cover a previously ranked account that has since been disabled.
	// Such a key remains part of the check even if it is no longer imported.
	key, err := digest([]any{values(d.Rows), values(d.Cells), snap.Missing})
	if err != nil {
		return err
	}
	if !snap.Partial {
		d.CompleteKey = key
	}
	if t.Discovered {
		// Hash only the matched identities. Changing an unrelated account is
		// harmless, but reusing a handle or a problem label is not.
		owners := make(map[string]binding, len(d.Rows))
		for _, row := range d.Rows {
			entry, code := row.Values[0], row.Values[1]
			b := t.Accounts[entry]
			if !b.Verified || t.Roster[code] != b.MemberID {
				return conflict("队员或已核验账号绑定发生变化，请重新同步终榜")
			}
			owners[entry] = b
		}
		snap.matched = len(owners)
		d.CacheKey, err = digest([]any{key, owners, snap.Partial, t.Platform, t.ExternalKey, t.DurationSeconds, t.Problems, t.ExternalRefs})
	}
	return err
}

func (d *sourceData) supersede(ctx context.Context, tx pgx.Tx, platformCode string) error {
	if d.CompleteKey == "" && d.CacheKey == "" {
		return nil
	}
	// Release the old unique fingerprint for a legitimate A -> B -> A
	// reversal. Retain its batch ID so old confirmations still return 412.
	_, err := tx.Exec(ctx, `UPDATE source_batch
        SET phase='rejected', staged=NULL, fingerprint='superseded.'||id::text||'.'||fingerprint
        WHERE platform=$1 AND channel='api' AND scope_key=$2 AND phase='preview'
            AND (($3<>'' AND staged->>'completeKey' <> $3)
                OR ($4<>'' AND staged->>'cacheKey' <> $4))`, platformCode, d.scope(), d.CompleteKey, d.CacheKey)
	return err
}

func digest(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(b)), nil
}

// A batch token binds the normalized input, actor and protocol version to
// the observed state of the target. Encoding/json sorts all string map keys.
func hashes(actorID int64, d sourceData, t *target) (string, string, error) {
	input, err := digest([]any{"v1", actorID, d})
	if err != nil {
		return "", "", err
	}
	targetHash, err := digest(t)
	return input, input + "." + targetHash, err
}

func stage(ctx context.Context, tx pgx.Tx, actorID int64, channel string, d sourceData, t *target, issues ...Issue) (Preview, error) {
	p := evaluate(t, d, time.Now())
	for _, issue := range issues {
		p.issue(issue.Row, issue.Field, issue.Reason)
	}
	input, fingerprint, err := hashes(actorID, d, t)
	if err != nil {
		return Preview{}, err
	}
	// If a previous confirm already wrote these exact values, reuse the
	// original receipt rather than generating a chain of no-op batches.
	if len(p.Issues) == 0 && p.Added == 0 && p.Changed == 0 {
		var prior string
		err = tx.QueryRow(ctx, `SELECT id::text,fingerprint FROM source_batch
            WHERE platform=$1 AND channel=$2 AND scope_key=$3 AND created_by=$4
                AND phase='committed' AND split_part(fingerprint,'.',1)=$5
            ORDER BY id DESC LIMIT 1`, t.Platform, channel, d.scope(), actorID, input).Scan(&p.BatchID, &prior)
		if err == nil {
			p.ETag = quoteTag(prior)
			p.Phase = "committed"
			return p.Preview, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Preview{}, err
		}
	}
	var staged any
	if len(p.Issues) != 0 {
		p.Phase = "rejected"
		// A task that is not due today may become eligible tomorrow. Its
		// rejected attempt must not occupy the valid batch's identity.
		fingerprint = "rejected." + fingerprint
	} else {
		p.Phase = "preview"
		staged = d
	}
	err = tx.QueryRow(ctx, `INSERT INTO source_batch(platform,channel,scope_key,fingerprint,phase,created_by,staged)
        VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)
        ON CONFLICT (platform,channel,scope_key,fingerprint) DO NOTHING
        RETURNING id::text`, t.Platform, channel, d.scope(), fingerprint, p.Phase, actorID, staged).Scan(&p.BatchID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id::text,phase FROM source_batch
            WHERE platform=$1 AND channel=$2 AND scope_key=$3 AND fingerprint=$4 AND created_by=$5`,
			t.Platform, channel, d.scope(), fingerprint, actorID).Scan(&p.BatchID, &p.Phase)
	}
	if err != nil {
		return Preview{}, err
	}
	p.ETag = quoteTag(fingerprint)
	return p.Preview, nil
}

func quoteTag(fingerprint string) string { return "\"" + fingerprint + "\"" }

// Check the stored shape before passing persisted data into the field parsers.
// Stale drafts written by a different version must be re-previewed.
func (d sourceData) wellFormed() bool {
	header, ok := columns[d.Kind]
	if !ok || len(d.Rows) == 0 || len(d.Rows)+len(d.Cells) > maxRows ||
		(d.Kind == "tasks") != (d.ContestID == 0) || (d.Kind != "results" && len(d.Cells) > 0) {
		return false
	}
	return !slices.ContainsFunc(d.Rows, func(r PreviewRow) bool { return len(r.Values) != len(header) }) &&
		!slices.ContainsFunc(d.Cells, func(r PreviewRow) bool { return len(r.Values) != len(columns["cells"]) })
}
