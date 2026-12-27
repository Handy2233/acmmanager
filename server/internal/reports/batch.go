package reports

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type batchRequest struct {
	Purpose   string   `json:"purpose"`
	From      string   `json:"from"`
	Until     string   `json:"until"`
	MemberIDs []string `json:"memberIds"`
	Note      string   `json:"note"`
}

type batchRow struct {
	MemberID string `json:"memberId"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Revision int    `json:"revision"`
}

type batchPreview struct {
	ETag string     `json:"etag"`
	Rows []batchRow `json:"rows"`
}

type publishedItem struct {
	MemberID string `json:"memberId"`
	ID       string `json:"id"`
	Revision int    `json:"revision"`
}

type batchReceipt struct {
	Items []publishedItem `json:"items"`
}

func (in *batchRequest) parse() ([]publication, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.Note != "" && !text(in.Note) {
		return nil, invalid("发布备注最多 1000 字")
	}
	if in.Purpose != "growth" && in.Purpose != "assessment" {
		return nil, invalid("仅成长和考核报告支持批量发布")
	}
	if len(in.MemberIDs) < 1 || len(in.MemberIDs) > 100 {
		return nil, invalid("每批请选择 1 至 100 名队员")
	}
	seen := map[int64]bool{}
	people := make([]publication, 0, len(in.MemberIDs))
	for _, id := range in.MemberIDs {
		r := request{Purpose: in.Purpose, MemberID: id, From: in.From, Until: in.Until, Note: in.Note}
		p, err := r.parse()
		if err != nil {
			return nil, err
		}
		if seen[p.memberID] {
			return nil, invalid("批量发布的队员编号不可重复")
		}
		seen[p.memberID] = true
		people = append(people, publication{scope: p, request: r})
	}
	return people, nil
}

func (s service) previewBatch(w http.ResponseWriter, r *http.Request) {
	s.batch(w, r, false)
}

func (s service) confirmBatch(w http.ResponseWriter, r *http.Request) {
	s.batch(w, r, true)
}

var errStaleBatch = errors.New("stale report preview")

func (s service) batch(w http.ResponseWriter, r *http.Request, confirm bool) {
	var in batchRequest
	if !httpx.Decode(w, r, &in) {
		return
	}
	people, err := in.parse()
	if err != nil {
		fail(w, r, err)
		return
	}
	actor := httpx.Actor(r).ID
	ctx := r.Context()
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	tag := r.Header.Get("If-Match")
	var receiptKey string
	if confirm {
		opts.AccessMode = pgx.ReadWrite
		if len(tag) != 2*sha256.Size+2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
			staleBatch(w, r)
			return
		}
		// Include the actor and request separately so reusing a previously
		// successful tag with a different request cannot return its receipt.
		key, err := digest([]any{actor, in, tag})
		if err != nil {
			fail(w, r, err)
			return
		}
		receiptKey = "report-batch:" + key
	}
	var preview batchPreview
	var receipt batchReceipt
	err = pgx.BeginTxFunc(ctx, s.db, opts, func(tx pgx.Tx) error {
		if confirm {
			saved, err := readReceipt(ctx, tx, actor, receiptKey)
			if err == nil {
				receipt = saved
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		next, ready, err := planBatch(ctx, tx, actor, in, people, confirm)
		if err != nil {
			return err
		}
		if !confirm {
			preview = next
			return nil
		}
		if next.ETag != tag {
			return errStaleBatch
		}
		if len(ready) == 0 {
			return invalid("本批没有可发布的新报告，请先处理待核项或调整发布范围")
		}
		receipt, err = writeBatch(ctx, tx, actor, receiptKey, ready)
		return err
	})
	// Another identical confirmation may commit while we are reading an
	// older snapshot. Its unique revision wins; read its durable receipt in
	// a fresh snapshot only after this entire transaction has rolled back.
	var pe *pgconn.PgError
	if confirm && errors.As(err, &pe) && (pe.Code == "23505" || pe.Code == "40001" || pe.Code == "40P01") {
		if prior, lookup := readReceipt(ctx, s.db, actor, receiptKey); lookup == nil {
			receipt, err = prior, nil
		}
	}
	if errors.Is(err, errStaleBatch) {
		staleBatch(w, r)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if confirm {
		httpx.JSON(w, http.StatusCreated, receipt)
		return
	}
	w.Header().Set("ETag", preview.ETag)
	httpx.JSON(w, http.StatusOK, preview)
}

func staleBatch(w http.ResponseWriter, r *http.Request) {
	httpx.Error(w, r, http.StatusPreconditionFailed, "STALE_PREVIEW", "报告范围、证据或版本已变化，请重新预览")
}

type rowReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readReceipt(ctx context.Context, db rowReader, actor int64, key string) (batchReceipt, error) {
	var receipt batchReceipt
	err := db.QueryRow(ctx, `SELECT detail FROM audit_event
	    WHERE object_key=$1 AND actor_id=$2 AND action='report.batch'
	    ORDER BY recorded_at DESC LIMIT 1`, key, actor).Scan(&receipt)
	return receipt, err
}

func writeBatch(ctx context.Context, tx pgx.Tx, actor int64, key string, ready []publication) (batchReceipt, error) {
	order := make([]int, len(ready))
	for i := range order {
		order[i] = i
	}
	// Acquire unique (scope, revision) keys in the same order across
	// overlapping batches while keeping the caller's order in the receipt.
	slices.SortFunc(order, func(i, j int) int { return cmp.Compare(ready[i].memberID, ready[j].memberID) })
	out := batchReceipt{Items: make([]publishedItem, len(ready))}
	for _, i := range order {
		p := &ready[i]
		id, err := p.store(ctx, tx, actor)
		if err != nil {
			return batchReceipt{}, err
		}
		out.Items[i] = publishedItem{MemberID: p.MemberID, ID: strconv.FormatInt(id, 10), Revision: p.revision}
	}
	return out, httpx.Audit(ctx, tx, actor, "report.batch", key, out)
}

// Per-member state is used only in the ETag. Scores, evidence and unresolved
// appeals are never part of the preview or the public audit summary.
type reviewState struct {
	LatestID int64
	Facts    string
	Appeals  []int64
}

func planBatch(ctx context.Context, tx pgx.Tx, actor int64, in batchRequest, people []publication, keep bool) (batchPreview, []publication, error) {
	var asOf time.Time
	if err := tx.QueryRow(ctx, "SELECT now()").Scan(&asOf); err != nil {
		return batchPreview{}, nil, err
	}
	preview := batchPreview{Rows: make([]batchRow, len(people))}
	state := make([]reviewState, len(people))
	var ready []publication
	for i, p := range people {
		p.asOf = asOf
		row, review, err := p.review(ctx, tx)
		if err != nil {
			return batchPreview{}, nil, err
		}
		preview.Rows[i], state[i] = row, review
		if keep && row.Status == "ready" {
			ready = append(ready, p)
		}
	}
	d, err := digest([]any{"batch-v1", actor, in, preview.Rows, state})
	preview.ETag = `"` + d + `"`
	return preview, ready, err
}

func (p *publication) review(ctx context.Context, tx pgx.Tx) (batchRow, reviewState, error) {
	row := batchRow{MemberID: p.MemberID, Status: "blocked"}
	var state reviewState
	var oldEvidence, oldData json.RawMessage
	var oldVersion string
	err := tx.QueryRow(ctx, `SELECT id,revision,rule_version,input_evidence,result_data
	    FROM report_snapshot WHERE purpose=$1 AND scope_key=$2
	    ORDER BY revision DESC LIMIT 1`, p.Purpose, p.key).
		Scan(&state.LatestID, &row.Revision, &oldVersion, &oldEvidence, &oldData)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return row, state, err
	}
	err = p.evaluate(ctx, tx)
	if errors.Is(err, pgx.ErrNoRows) {
		row.Reason = "未找到有效的在队队员"
		return row, state, nil
	}
	if err != nil {
		return row, state, err
	}
	state.Appeals = p.openAppeals
	state.Facts, err = p.content(p.version, p.proof, p.payload)
	if err != nil {
		return row, state, err
	}
	if p.blocked != "" {
		row.Reason = p.blocked
		return row, state, nil
	}
	if state.LatestID != 0 {
		prior, err := p.content(oldVersion, oldEvidence, oldData)
		if err != nil {
			return row, state, err
		}
		if state.Facts == prior {
			row.Status = "unchanged"
			row.Reason = "与已发布的最新版本一致"
			return row, state, nil
		}
		if p.Note == "" {
			row.Reason = revisionReason
			return row, state, nil
		}
	}
	row.Status = "ready"
	row.Revision++
	p.revision = row.Revision
	return row, state, nil
}

// A live calculation and an immutable JSONB snapshot may serialize fields in
// different orders. Ignore only the read time and coverage outside the period.
// Keep source status, in-period coverage, rule versions and evidence intact.
func (p scope) content(version string, proof, payload any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var data map[string]any
	if err = json.Unmarshal(raw, &data); err != nil {
		return "", err
	}
	meta, _ := data["meta"].(map[string]any)
	delete(meta, "asOf")
	sources, _ := meta["sources"].([]any)
	for _, source := range sources {
		fields, _ := source.(map[string]any)
		for _, name := range []string{"coveredFrom", "coveredUntil"} {
			value, ok := fields[name].(string)
			if !ok {
				continue
			}
			t, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				continue
			}
			if t.Before(p.from) {
				t = p.from
			}
			if t.After(p.until) {
				t = p.until
			}
			fields[name] = t.UTC().Format(time.RFC3339Nano)
		}
	}
	return digest([]any{version, proof, data})
}

func digest(value any) (string, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
