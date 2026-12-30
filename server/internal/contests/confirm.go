package contests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

func (s *service) confirm(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "batchId")
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 && !httpx.Decode(w, r, &body) {
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if !validText(reason, 500) {
		failure(w, r, invalid("更正理由应在 500 字以内"))
		return
	}
	ctx := r.Context()
	actor := httpx.Actor(r)
	err := s.write(ctx, func(tx pgx.Tx) error {
		return s.commitBatch(ctx, tx, id, actor.ID, r.Header.Get("If-Match"), reason)
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	replyID(w, 200, id)
}

func stale() error {
	return &ValidationError{412, "STALE_PREVIEW", "成绩、名册或任务已发生变化，请重新预览"}
}

func (s *service) commitBatch(ctx context.Context, tx pgx.Tx, id, actorID int64, etag, reason string) error {
	// A full refresh locks the contest before retiring older drafts. Use the
	// same order on confirmation so a concurrent refresh cannot deadlock it.
	if _, err := tx.Exec(ctx, `SELECT c.id FROM source_batch b
        JOIN contest c ON c.platform=b.platform AND b.scope_key='results:'||c.id::text
        WHERE b.id=$1 AND b.created_by=$2 AND b.channel='api' AND b.phase='preview'
        FOR UPDATE OF c`, id, actorID); err != nil {
		return err
	}
	var channel, platformCode, scope, phase, fingerprint string
	var staged []byte
	err := tx.QueryRow(ctx, `SELECT channel,platform,scope_key,phase,fingerprint,staged
        FROM source_batch WHERE id=$1 AND created_by=$2 FOR UPDATE`, id, actorID).
		Scan(&channel, &platformCode, &scope, &phase, &fingerprint, &staged)
	if err != nil {
		return err
	}
	if etag != quoteTag(fingerprint) {
		return stale()
	}
	if phase == "committed" {
		return nil
	}
	if phase != "preview" {
		return conflict("该批次有校验错误，不能确认")
	}
	var d sourceData
	if json.Unmarshal(staged, &d) != nil || !d.wellFormed() || scope != d.scope() {
		return stale()
	}
	if channel == "file" {
		if err := s.registry.CheckImport(platformCode, platform.ImportKind(d.Kind)); err != nil {
			return &ValidationError{422, "CAPABILITY_UNSUPPORTED", "该平台已不支持此类导入"}
		}
	} else if channel != "api" || d.Kind != "results" {
		return stale()
	}
	t, err := loadTarget(ctx, tx, platformCode, idString(d.ContestID), d)
	var ve *ValidationError
	if errors.As(err, &ve) {
		return stale()
	}
	if err != nil {
		return err
	}
	if d.CacheKey != "" {
		var key string
		err = tx.QueryRow(ctx, "SELECT coalesce(board->'data'->>'cacheKey','')"+availableCollection, t.ContestID).Scan(&key)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && key != d.CacheKey) {
			return stale()
		}
		if err != nil {
			return err
		}
	}
	_, current, err := hashes(actorID, d, t)
	if err != nil {
		return err
	}
	if current != fingerprint {
		return stale()
	}
	p := evaluate(t, d, time.Now())
	if len(p.Issues) > 0 {
		return stale()
	}
	if p.Changed > 0 && reason == "" {
		return invalid("修改已有记录需要填写更正理由")
	}
	if err = p.apply(ctx, tx, t, id, actorID); err != nil {
		return err
	}
	// Drafts may be edited in multiple batches. A correction on an already
	// published board must remain consistent or roll back with its audit.
	if t.ContestID != 0 && (len(p.results) > 0 || len(p.cells) > 0) {
		var published bool
		if err = tx.QueryRow(ctx, "SELECT phase='final' FROM contest WHERE id=$1", t.ContestID).Scan(&published); err != nil {
			return err
		}
		if published {
			if err = validateTotals(ctx, tx, t.ContestID, t.Verified); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE source_batch SET phase='committed', committed_at=now(), staged=NULL WHERE id=$1`, id); err != nil {
		return err
	}
	return httpx.Audit(ctx, tx, actorID, "import.confirm", "batch:"+idString(id), map[string]any{
		"platform": t.Platform, "scope": scope, "added": p.Added, "changed": p.Changed,
		"unchanged": p.Unchanged, "reason": reason, "changes": p.Changes,
	})
}

// Each collection is written in a single set-based statement. The target and
// referenced rows are locked by loadTarget in this same transaction.
func (p *plan) apply(ctx context.Context, tx pgx.Tx, t *target, batchID, actorID int64) error {
	if len(p.results) > 0 {
		tag, err := tx.Exec(ctx, `
            INSERT INTO result(contest_id,platform,entry_key,format,member_id,rank_no,solved,score,penalty_minutes,batch_id)
            SELECT $1,$2,"EntryKey",'solo',"MemberID","Rank","Solved","Score","Penalty",$3
            FROM jsonb_to_recordset($4::jsonb) AS x(
                "EntryKey" text,"MemberID" bigint,"Rank" int,"Solved" int,"Score" numeric,"Penalty" int)
            ON CONFLICT(contest_id,entry_key) DO UPDATE SET
              rank_no=EXCLUDED.rank_no, solved=EXCLUDED.solved, score=EXCLUDED.score,
              penalty_minutes=EXCLUDED.penalty_minutes,batch_id=EXCLUDED.batch_id
            WHERE result.member_id=EXCLUDED.member_id`, t.ContestID, t.Platform, batchID, p.results)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(len(p.results)) {
			return stale()
		}
		if _, err = tx.Exec(ctx, `UPDATE contest SET phase='provisional' WHERE id=$1 AND phase='scheduled'`, t.ContestID); err != nil {
			return err
		}
	}
	if len(p.cells) > 0 {
		_, err := tx.Exec(ctx, `
            INSERT INTO result_cell(contest_id,platform,entry_key,label,outcome,score,wrong_before_ac,first_ac_seconds,batch_id)
            SELECT $1,$2,"EntryKey","Label","Outcome","Score","WrongBeforeAC","FirstACSeconds",$3
            FROM jsonb_to_recordset($4::jsonb) AS x(
                "EntryKey" text,"Label" text,"Outcome" text,"Score" numeric,"WrongBeforeAC" int,"FirstACSeconds" int)
            ON CONFLICT(contest_id,entry_key,label) DO UPDATE SET
                outcome=EXCLUDED.outcome,score=EXCLUDED.score,wrong_before_ac=EXCLUDED.wrong_before_ac,
                first_ac_seconds=EXCLUDED.first_ac_seconds,batch_id=EXCLUDED.batch_id`, t.ContestID, t.Platform, batchID, p.cells)
		if err != nil {
			return err
		}
		if err = p.recheckUpsolves(ctx, tx, t, batchID, actorID); err != nil {
			return err
		}
	}
	if len(p.tasks) > 0 {
		tag, err := tx.Exec(ctx, `UPDATE task t SET decision=x."Decision", evidence=jsonb_build_object(
                'reviewerId',$1::text,'batchId',$2::text,'text',x."Evidence")
            FROM jsonb_to_recordset($3::jsonb) AS x("TaskID" bigint,"Decision" text,"Evidence" text)
            WHERE t.id=x."TaskID"`, idString(actorID), idString(batchID), p.tasks)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(len(p.tasks)) {
			return stale()
		}
	}
	return nil
}

// A solved/unsolved transition changes whether the original upsolve was
// warranted. Re-open the decision without changing explicit exemptions or
// the member's own statement. Record exactly which decision was superseded.
func (p *plan) recheckUpsolves(ctx context.Context, tx pgx.Tx, t *target, batchID, actorID int64) error {
	var changes []cellValue
	for _, c := range p.cells {
		old := t.Cells[cellKey(c.EntryKey, c.Label)].Outcome
		if (old == "solved") != (c.Outcome == "solved") {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH affected AS (
        SELECT t.id,t.decision,t.evidence,x."Outcome" AS outcome
        FROM jsonb_to_recordset($2::jsonb) AS x("EntryKey" text,"Label" text,"Outcome" text)
        JOIN result r ON r.contest_id=$1 AND r.entry_key=x."EntryKey"
        JOIN contest_problem cp ON cp.contest_id=r.contest_id AND cp.label=x."Label"
        JOIN task t ON t.contest_id=r.contest_id AND t.member_id=r.member_id AND t.problem_id=cp.problem_id
        WHERE t.kind='upsolve' AND t.decision<>'excused' ORDER BY t.id FOR UPDATE OF t
    ), revised AS (
        UPDATE task t SET decision='unknown',evidence=jsonb_build_object(
            'batchId',$3::text,'text','赛内结果已更正，请重新核对补题任务')
        FROM affected a WHERE t.id=a.id
        RETURNING a.id,a.decision,a.evidence,a.outcome
    )
    INSERT INTO audit_event(actor_id,action,object_key,detail)
    SELECT $4,'task.recheck','task:'||id,jsonb_build_object(
        'batchId',$3::text,'previousDecision',decision,'previousEvidence',evidence,'outcome',outcome)
    FROM revised`, t.ContestID, changes, idString(batchID), actorID)
	return err
}
