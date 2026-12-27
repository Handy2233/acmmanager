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
// accounts on that event's roster. Team entries and unrelated participants are
// discarded before storage. A coach must still explicitly confirm the preview.
func PreviewStandings(ctx context.Context, db *pgxpool.Pool, actorID, contestID int64, board platform.Standings) (Preview, error) {
	if !board.Final {
		return Preview{}, invalid("比赛尚未完成终测或榜单未解封")
	}
	var result Preview
	err := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var authorized bool
		if err := tx.QueryRow(ctx,
			"SELECT EXISTS(SELECT FROM member WHERE id=$1 AND role='coach' AND archived_at IS NULL)",
			actorID).Scan(&authorized); err != nil {
			return err
		}
		if !authorized {
			return &ValidationError{403, "FORBIDDEN", "仅在队教练可同步榜单"}
		}
		d := sourceData{Kind: "results", ContestID: contestID}
		t, err := loadTarget(ctx, tx, "", idString(contestID), d)
		if err != nil {
			return err
		}
		conflicts := t.problemConflicts(board.Problems)
		d, err = t.fromStandings(board, conflicts)
		if err != nil {
			return err
		}
		result, err = stage(ctx, tx, actorID, "api", d, t)
		result.Notice = board.Notice
		if len(conflicts) > 0 {
			result.Notice += "场内题号 " + strings.Join(slices.Sorted(maps.Keys(conflicts)), "、") +
				" 的外站题号与本地映射不符，已跳过这些题的逐题成绩。请核对题单后再定榜。"
		} else if len(t.Problems) == 0 {
			result.Notice += "本场未配置题单，仅核对个人总榜。"
		}
		return err
	})
	if err != nil {
		return Preview{}, err
	}
	return result, nil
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

func (t *target) fromStandings(board platform.Standings, conflicts map[string]bool) (sourceData, error) {
	d := sourceData{Kind: "results", ContestID: t.ContestID}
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
			return d, invalid("匹配的总榜与逐题结果超过 20000 行，请分批导入")
		}
	}
	if len(d.Rows) == 0 {
		if board.Limited {
			return d, invalid("平台仅返回部分榜单，在可见范围内没有匹配的已核验账号。请核对访问范围或补录终榜，不能据此判定缺席")
		}
		return d, invalid("没有匹配的个人成绩，请核对参赛名单和已核验的平台账号")
	}
	return d, nil
}

// A batch token binds the normalized input, actor and protocol version to
// the observed state of the target. Encoding/json sorts all string map keys.
func hashes(actorID int64, d sourceData, t *target) (string, string, error) {
	digest := func(v any) (string, error) {
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%x", sha256.Sum256(b)), nil
	}
	input, err := digest([]any{"v1", actorID, d})
	if err != nil {
		return "", "", err
	}
	targetHash, err := digest(t)
	return input, input + "." + targetHash, err
}

func stage(ctx context.Context, tx pgx.Tx, actorID int64, channel string, d sourceData, t *target) (Preview, error) {
	p := evaluate(t, d, time.Now())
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
