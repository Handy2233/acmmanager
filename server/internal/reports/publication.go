package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/evaluation"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/selection"
	"github.com/jackc/pgx/v5"
)

type snapshot struct {
	ID          string          `json:"id"`
	Purpose     string          `json:"purpose"`
	MemberID    *string         `json:"memberId"`
	SelectionID *string         `json:"selectionId"`
	From        *string         `json:"from"`
	Until       *string         `json:"until"`
	Revision    int             `json:"revision"`
	AsOf        time.Time       `json:"asOf"`
	RuleVersion string          `json:"ruleVersion"`
	Note        string          `json:"note"`
	PublishedBy string          `json:"publishedBy"`
	Data        json.RawMessage `json:"data,omitempty"`
}

func (s service) reports(w http.ResponseWriter, r *http.Request) {
	if !canRead(w, r) {
		return
	}
	actor := httpx.Actor(r)
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = httpx.ID(w, r, "id"); !ok {
			return
		}
	}
	// Do not read live metrics here. A later import must not change a
	// previously published score or reveal another candidate's evidence.
	rows, err := list[snapshot](r.Context(), s.db, `SELECT a.id::text,a.purpose,a.member_id::text,a.selection_id::text,
        to_char(a.starts_on,'YYYY-MM-DD'),to_char(a.until_on,'YYYY-MM-DD'),
        a.revision,a.as_of,a.rule_version,a.note,m.display_name,
        CASE WHEN $1::bigint<>0 THEN a.result_data END
        FROM report_snapshot a JOIN member m ON a.published_by=m.id
        WHERE ($1=0 OR a.id=$1) AND ($2 OR (a.member_id=$3 AND a.purpose<>'selection'))
        ORDER BY a.as_of DESC,a.id DESC`, id, actor.Role == "coach", actor.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if id != 0 {
		if len(rows) == 0 {
			fail(w, r, pgx.ErrNoRows)
			return
		}
		httpx.JSON(w, 200, rows[0])
		return
	}
	httpx.JSON(w, 200, rows)
}

type request struct {
	Purpose, MemberID, SelectionID, From, Until, Note string
}
type scope struct {
	key                   string
	memberID, selectionID int64
	from, until           time.Time
}

func (in request) parse() (scope, error) {
	var p scope
	var err error
	if in.Purpose == "selection" {
		p.selectionID, err = httpx.ParseID(in.SelectionID)
		if err != nil || in.MemberID != "" || in.From != "" || in.Until != "" {
			return p, invalid("选拔报告须指定一个选拔批次")
		}
		p.key = "selection:" + in.SelectionID
		return p, nil
	}
	if (in.Purpose != "assessment" && in.Purpose != "growth") || in.SelectionID != "" {
		return p, invalid("请选择有效的报告类型")
	}
	p.memberID, err = httpx.ParseID(in.MemberID)
	if err != nil {
		return p, invalid("请指定队员")
	}
	p.from, p.until, err = evaluation.Period(in.From, in.Until, time.Now())
	if err != nil {
		return p, invalid(err.Error())
	}
	p.key = fmt.Sprintf("member:%d:%s:%s", p.memberID, in.From, in.Until)
	return p, nil
}

func (s service) publish(w http.ResponseWriter, r *http.Request) {
	var in request
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note != "" && !text(in.Note) {
		fail(w, r, invalid("发布备注最多 1000 字"))
		return
	}
	scope, err := in.parse()
	if err != nil {
		fail(w, r, err)
		return
	}
	actor := httpx.Actor(r)
	ctx := r.Context()
	var id int64
	// Results, source evidence and revision number come from one consistent
	// snapshot. The unique key prevents two coaches publishing the same revision.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		p := publication{scope: scope, request: in}
		err := tx.QueryRow(ctx, `SELECT coalesce(max(revision),0)+1,now() FROM report_snapshot
            WHERE purpose=$1 AND scope_key=$2`, in.Purpose, scope.key).Scan(&p.revision, &p.asOf)
		if err != nil {
			return err
		}
		if p.revision > 1 && in.Note == "" {
			return invalid(revisionReason)
		}
		if err = p.evaluate(ctx, tx); err != nil {
			return err
		}
		id, err = p.store(ctx, tx, actor.ID)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, id, 201)
}

const revisionReason = "该范围已有历史版本，请填写本次修订说明"

// A publication contains the exact result and private evidence observed in
// one database snapshot. Single and batch publication share all gates.
type publication struct {
	scope
	request
	revision    int
	asOf        time.Time
	payload     any
	proof       any
	version     string
	blocked     string
	openAppeals []int64
}

func (p *publication) store(ctx context.Context, tx pgx.Tx, actorID int64) (int64, error) {
	if p.blocked != "" {
		return 0, invalid(p.blocked)
	}
	if p.revision > 1 && p.Note == "" {
		return 0, invalid(revisionReason)
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO report_snapshot(purpose,scope_key,revision,as_of,rule_version,
            input_evidence,result_data,published_by,member_id,selection_id,starts_on,until_on,note)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9::bigint,0),nullif($10::bigint,0),
                 nullif($11::text,'')::date,nullif($12::text,'')::date,$13) RETURNING id`,
		p.Purpose, p.key, p.revision, p.asOf, p.version, p.proof, p.payload, actorID, p.memberID, p.selectionID, p.From, p.Until, p.Note).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, httpx.Audit(ctx, tx, actorID, "report.publish", "report:"+strconv.FormatInt(id, 10),
		map[string]any{"revision": p.revision, "scope": p.key, "purpose": p.Purpose})
}

func (p *publication) evaluate(ctx context.Context, tx pgx.Tx) error {
	if p.from.After(p.asOf) {
		return invalid("不能发布尚未开始的周期")
	}
	switch p.Purpose {
	case "selection":
		result, err := selection.Summary(ctx, tx, p.selectionID)
		if err != nil {
			return err
		}
		if result.Provisional {
			return invalid("本次选拔仍为试算，请先核对场次、候选人和缺失的成绩")
		}
		var pending bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM appeal a
            JOIN selection_member sm ON a.member_id=sm.member_id
            JOIN selection_round sr ON sr.selection_id=sm.selection_id AND sr.contest_id=a.object_id
            WHERE sm.selection_id=$1 AND a.kind='result' AND a.resolved_at IS NULL)`, p.selectionID).Scan(&pending)
		if err != nil {
			return err
		}
		if pending {
			return invalid("该批次仍有比赛成绩更正申请待处理")
		}
		p.payload, p.version = result, result.RuleVersion
		p.proof = map[string]any{"minimumRounds": result.MinRounds, "contestIds": result.ContestIDs,
			"memberIds": result.MemberIDs, "candidates": result.Candidates}
		return nil
	case "assessment":
		result, err := evaluation.Assessment(ctx, tx, p.memberID, p.from, p.until, p.asOf)
		if err != nil {
			return err
		}
		if result.HasPending() {
			p.blocked = "考核仍有出勤或任务待核，不能发布"
		} else if result.Attendance.Eligible+result.Attendance.Excused+result.Tasks.Eligible+result.Tasks.Excused == 0 {
			p.blocked = "本期没有已结束的应到场次或已到期的任务"
		}
		p.payload, p.version = result, result.Meta.RuleVersion
		p.proof, err = p.evidence(ctx, tx, p.asOf, assessmentEvidence)
		if err != nil {
			return err
		}
	case "growth":
		result, err := evaluation.Growth(ctx, tx, p.memberID, p.from, p.until, p.asOf)
		if err != nil {
			return err
		}
		// A fully covered period with no attempts is an observed zero. A
		// calendar entry or a waiting log alone supplies no training facts.
		if result.ActiveDays == nil && result.Contests == 0 && result.Upsolve.Eligible <= result.Upsolve.Unknown {
			p.blocked = "本期没有已核实的训练记录、个人终榜或补题结论，且训练来源未完整覆盖"
		}
		p.payload, p.version = result, result.Meta.RuleVersion
		p.proof, err = p.evidence(ctx, tx, p.asOf, growthEvidence)
		if err != nil {
			return err
		}
	default:
		return invalid("请选择有效的报告类型")
	}
	err := tx.QueryRow(ctx, activeAppeals, p.memberID, p.from, p.until, p.asOf, p.Purpose).Scan(&p.openAppeals)
	if err != nil {
		return err
	}
	if len(p.openAppeals) > 0 {
		if p.Purpose == "growth" {
			p.blocked = "该队员在本期仍有未处理的成长、成绩或补题异议"
		} else {
			p.blocked = "该队员在本期仍有未处理的考核异议"
		}
	}
	return nil
}

// Appeals on reports apply only to that member and reporting period. For
// underlying facts, the contest end or task deadline defines the period.
const activeAppeals = `SELECT coalesce(array_agg(a.id ORDER BY a.id),'{}'::bigint[])
    FROM appeal a
    LEFT JOIN contest c ON c.id=a.object_id AND a.kind IN ('contest','result')
    LEFT JOIN task t ON t.id=a.object_id AND a.kind='task'
    LEFT JOIN contest tc ON tc.id=t.contest_id
    LEFT JOIN report_snapshot h ON h.id=a.object_id AND a.kind='growth'
    WHERE a.member_id=$1 AND a.resolved_at IS NULL AND (
        ($5='growth' AND h.member_id=a.member_id AND h.purpose='growth'
            AND h.starts_on=($2::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
            AND h.until_on=($3::timestamptz AT TIME ZONE 'Asia/Shanghai')::date)
        OR (c.ends_at>=$2 AND c.ends_at<$3 AND c.ends_at<=$4 AND c.phase<>'cancelled'
            AND ($5='assessment' OR (a.kind='result' AND c.format='solo' AND c.kind<>'virtual')))
        OR (t.member_id=a.member_id AND t.due_at>=$2 AND t.due_at<$3 AND t.due_at<=$4
            AND (tc.id IS NULL OR tc.phase<>'cancelled') AND ($5='assessment' OR t.kind='upsolve'))
    )`

func (p scope) evidence(ctx context.Context, tx pgx.Tx, at time.Time, q string) (json.RawMessage, error) {
	var data json.RawMessage
	err := tx.QueryRow(ctx, q, p.memberID, p.from, p.until, at).Scan(&data)
	return data, err
}

// Persist facts needed for review, but no password, session, code, or raw
// submission body. These details are not exposed via the report list.
const assessmentEvidence = `SELECT jsonb_build_object(
 'attendance',(SELECT jsonb_agg(jsonb_build_object('contestId',c.id::text,'endsAt',c.ends_at,
       'status',a.status,'reviewedBy',a.reviewed_by::text) ORDER BY c.id)
    FROM attendance a JOIN contest c ON a.contest_id=c.id
    WHERE a.member_id=$1 AND c.ends_at >= $2 AND c.ends_at < $3 AND c.ends_at <= $4 AND c.phase<>'cancelled'),
 'tasks',(SELECT jsonb_agg(jsonb_build_object('taskId',t.id::text,'problemId',t.problem_id::text,
       'kind',t.kind,'dueAt',t.due_at,'decision',t.decision,'evidence',t.evidence) ORDER BY t.id)
    FROM task t LEFT JOIN contest c ON c.id=t.contest_id WHERE t.member_id=$1
    AND t.due_at >= $2 AND t.due_at < $3 AND t.due_at <= $4 AND (c.id IS NULL OR c.phase<>'cancelled')))`

const growthEvidence = `SELECT jsonb_build_object(
 'submissions',(SELECT jsonb_agg(jsonb_build_object('platform',s.platform,'externalId',s.external_id,
           'problemKey',s.problem_key,'submittedAt',s.submitted_at,'batchId',s.batch_id::text,'verdict',s.verdict)
           ORDER BY s.submitted_at,s.external_id,s.platform)
    FROM submission s JOIN oj_account a ON a.id=s.account_id
    JOIN source_batch b ON b.id=s.batch_id AND b.phase='committed'
    WHERE a.member_id=$1 AND a.verified_at IS NOT NULL AND s.is_final
      AND (a.disabled_at IS NULL OR s.submitted_at<a.disabled_at)
      AND s.submitted_at>=$2 AND s.submitted_at<$3 AND s.submitted_at<=$4),
 'logs',(SELECT jsonb_agg(jsonb_build_object('id',l.id::text,'reviewedBy',l.reviewed_by::text,
           'problemId',l.problem_id::text,'date',l.practiced_on,'outcome',l.outcome) ORDER BY l.id)
    FROM training_log l WHERE l.member_id=$1 AND l.reviewed_by IS NOT NULL
      AND l.practiced_on>=($2::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
      AND l.practiced_on<($3::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
      AND l.practiced_on<=($4::timestamptz AT TIME ZONE 'Asia/Shanghai')::date),
 'practice',(SELECT jsonb_agg(jsonb_build_object('day',d.practiced_on,'problemId',d.problem_id::text,
           'solved',d.solved,'firstOn',s.first_on) ORDER BY d.practiced_on,d.problem_id)
   FROM practice_day d LEFT JOIN first_observed_solve s USING(member_id,problem_id)
   WHERE d.member_id=$1 AND d.practiced_on>=($2::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
     AND d.practiced_on<($3::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
     AND d.practiced_on<=($4::timestamptz AT TIME ZONE 'Asia/Shanghai')::date),
 'contests',(SELECT jsonb_agg(jsonb_build_object('contestId',c.id::text,'batchId',r.batch_id::text,
      'rank',r.rank_no,'score',r.score,'solved',r.solved,'verified',c.problem_list_verified,
      'platform',c.platform,'externalKey',c.external_key,'platformFullScore',c.platform_full_score,
      'scoringRevision',coalesce(cs.revision,0),'scoringLevel',cs.level,'manualFullScore',cs.full_score,
      'excluded',coalesce(cs.excluded,false),'problems',(
          SELECT jsonb_agg(jsonb_build_object('problemId',p.id::text,'band',p.band,'topics',p.topics,
                 'outcome',coalesce(rc.outcome,'unknown'),'batchId',rc.batch_id::text) ORDER BY cp.label)
          FROM contest_problem cp JOIN problem p ON p.id=cp.problem_id
          LEFT JOIN result_cell rc ON rc.contest_id=cp.contest_id AND rc.label=cp.label AND rc.entry_key=r.entry_key
          WHERE cp.contest_id=c.id)) ORDER BY c.id)
    FROM result r JOIN contest c ON r.contest_id=c.id JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
    LEFT JOIN contest_scoring cs ON cs.contest_id=c.id
    WHERE r.member_id=$1 AND c.format='solo' AND c.phase='final' AND c.kind<>'virtual'
      AND c.ends_at>=$2 AND c.ends_at<$3 AND c.ends_at<=$4),
 'upsolve',(SELECT jsonb_agg(jsonb_build_object('taskId',t.id::text,'decision',t.decision,
          'dueAt',t.due_at,'problemId',t.problem_id::text,'evidence',t.evidence) ORDER BY t.id)
    FROM task t JOIN contest c ON c.id=t.contest_id WHERE t.member_id=$1 AND t.kind='upsolve'
      AND t.due_at>=$2 AND t.due_at<$3 AND t.due_at<=$4 AND c.phase<>'cancelled'))`
