-- v1 读模型。仅查询当前已核实的事实；历史正式结论从 report_snapshot 读取。
BEGIN;

-- 日常训练以人、统一题号、校历日去重。两种证据同日出现也只计一次。
CREATE VIEW practice_day AS
WITH observations AS (
    SELECT a.member_id, p.problem_id,
           (s.submitted_at AT TIME ZONE 'Asia/Shanghai')::date AS practiced_on,
           s.verdict = 'AC' AS solved
    FROM submission s
    JOIN oj_account a ON a.id = s.account_id
    JOIN problem_ref p ON p.platform = s.platform AND p.external_key = s.problem_key
    JOIN source_batch b ON b.id = s.batch_id
    WHERE a.verified_at IS NOT NULL AND s.is_final AND b.phase = 'committed'
      AND (a.disabled_at IS NULL OR s.submitted_at < a.disabled_at)
    UNION ALL
    SELECT member_id, problem_id, practiced_on, outcome = 'solved'
    FROM training_log WHERE reviewed_by IS NOT NULL
)
SELECT member_id, problem_id, practiced_on, bool_or(solved) AS solved
FROM observations
GROUP BY member_id, problem_id, practiced_on;

-- 先对全部已覆盖历史求最早日期，再选报表窗口。回填和重判会自然改变归属周。
CREATE VIEW first_observed_solve AS
SELECT member_id, problem_id, min(practiced_on) AS first_on
FROM practice_day WHERE solved GROUP BY member_id, problem_id;

-- 题单本身须完整。只有总榜时无法推断哪些题没做，保留 unknown。
CREATE VIEW solo_problem_outcome AS
SELECT r.member_id, c.id AS contest_id, cp.problem_id,
       CASE WHEN cb.phase = 'committed' THEN rc.outcome ELSE 'unknown' END AS outcome
FROM contest c
JOIN result r ON r.contest_id = c.id
JOIN source_batch b ON b.id = r.batch_id AND b.phase = 'committed'
JOIN contest_problem cp ON cp.contest_id = c.id
LEFT JOIN result_cell rc ON rc.contest_id = c.id AND rc.entry_key = r.entry_key AND rc.label = cp.label
LEFT JOIN source_batch cb ON cb.id = rc.batch_id
WHERE c.format = 'solo' AND c.phase = 'final' AND c.kind <> 'virtual' AND c.problem_list_verified;

-- 专题统计按指定场次、专题和分层汇总，多标签题在专题内部去重。
CREATE VIEW solo_topic_opportunity AS
SELECT o.member_id, o.contest_id, o.problem_id, t.topic, p.band, o.outcome
FROM solo_problem_outcome o JOIN problem p ON p.id = o.problem_id
CROSS JOIN LATERAL (SELECT DISTINCT unnest(p.topics) AS topic) t;

-- 结束/到期时间落在 [p_from, p_until) 且已经结束/到期的记录才进入分母。
-- unknown 仍是应到/应交项目，返回计数但暂不返回百分比。upsolve 是 tasks 的子集。
CREATE FUNCTION assessment_counts(p_member bigint, p_from timestamptz, p_until timestamptz, p_as_of timestamptz)
RETURNS TABLE(metric text, eligible bigint, met bigint, unknown_count bigint, excused bigint, pct numeric)
LANGUAGE sql STABLE AS $$
    WITH observations AS (
        SELECT 'attendance'::text AS metric, a.status AS state
        FROM attendance a JOIN contest c ON c.id = a.contest_id
        WHERE a.member_id = p_member AND c.phase <> 'cancelled'
          AND c.ends_at >= p_from AND c.ends_at < p_until AND c.ends_at <= p_as_of
        UNION ALL
        SELECT m.metric, t.decision
        FROM task t
        CROSS JOIN (VALUES ('tasks'), ('upsolve')) AS m(metric)
        LEFT JOIN contest c ON c.id = t.contest_id
        WHERE t.member_id = p_member AND (m.metric = 'tasks' OR t.kind = 'upsolve')
          AND (t.contest_id IS NULL OR c.phase <> 'cancelled')
          AND t.due_at >= p_from AND t.due_at < p_until AND t.due_at <= p_as_of
    ), totals AS (
        SELECT m.metric,
            count(*) FILTER (WHERE state <> 'excused') AS eligible,
            count(*) FILTER (WHERE state IN ('present','on_time')) AS met,
            count(*) FILTER (WHERE state = 'unknown') AS unknown_count,
            count(*) FILTER (WHERE state = 'excused') AS excused
        FROM (VALUES ('attendance'), ('tasks'), ('upsolve')) AS m(metric)
        LEFT JOIN observations o ON o.metric = m.metric
        GROUP BY m.metric
    )
    SELECT *, CASE WHEN unknown_count = 0 THEN 100.0 * met / nullif(eligible, 0) END AS pct
    FROM totals;
$$;

-- 同一选拔批次内，先求每场都有个人有效终榜名次的交集，后续每场使用同一分母。
-- 缺场者仍保留在 selection_summary，供教练补证。虚拟赛无法产生有效名次。
CREATE VIEW selection_coverage AS
SELECT sm.selection_id, sm.member_id, s.min_rounds,
       count(sr.contest_id) AS required_rounds,
       count(r.rank_no) FILTER (WHERE b.phase = 'committed') AS valid_rounds
FROM selection_member sm
JOIN selection s ON s.id = sm.selection_id
LEFT JOIN selection_round sr ON sr.selection_id = sm.selection_id
LEFT JOIN contest c ON c.id = sr.contest_id AND c.phase = 'final' AND c.kind <> 'virtual'
LEFT JOIN result r ON r.contest_id = c.id AND r.member_id = sm.member_id
LEFT JOIN source_batch b ON b.id = r.batch_id
GROUP BY sm.selection_id, sm.member_id, s.min_rounds;

CREATE VIEW selection_round_score AS
WITH ranked AS (
    SELECT v.selection_id, v.member_id, sr.contest_id, r.rank_no,
        count(*) OVER w AS cohort_size,
        rank() OVER (w ORDER BY r.rank_no) AS place,
        count(*) OVER (PARTITION BY v.selection_id, sr.contest_id, r.rank_no) AS ties
    FROM selection_coverage v
    JOIN selection_round sr ON sr.selection_id = v.selection_id
    JOIN result r ON r.contest_id = sr.contest_id AND r.member_id = v.member_id
    WHERE v.valid_rounds = v.required_rounds AND v.required_rounds >= v.min_rounds
    WINDOW w AS (PARTITION BY v.selection_id, sr.contest_id)
)
SELECT *, 100.0 * (cohort_size - place - (ties - 1) * 0.5) / nullif(cohort_size - 1, 0) AS pct
FROM ranked;

CREATE VIEW selection_summary AS
WITH stats AS (
    SELECT selection_id, member_id, max(cohort_size) AS cohort_size,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY pct::double precision) AS median_pct,
           percentile_cont(0.25) WITHIN GROUP (ORDER BY pct::double precision) AS q1_pct
    FROM selection_round_score GROUP BY selection_id, member_id
)
SELECT v.*, coalesce(max(s.cohort_size) OVER (PARTITION BY v.selection_id), 0) AS cohort_size,
       CASE WHEN v.required_rounds < v.min_rounds THEN 'insufficient_rounds'
            WHEN v.valid_rounds < v.required_rounds THEN 'missing_results'
            WHEN s.cohort_size < 2 THEN 'insufficient_peers'
            ELSE 'comparable' END AS status,
       s.median_pct, s.q1_pct
FROM selection_coverage v LEFT JOIN stats s USING (selection_id, member_id);

-- 请求层校验 3 个不同的候选人，数据库也拒绝组外成员。按题而非标签计算覆盖。
-- 一人已通过即可判断覆盖，只有其余两人结果也明确时才能称为独有题。
CREATE FUNCTION lineup_coverage(p_selection bigint, p_members bigint[])
RETURNS TABLE(problem_id bigint, solved_by bigint[], unknown_for bigint[], category text)
LANGUAGE sql STABLE AS $$
    WITH trio AS (
        SELECT sm.member_id FROM selection_member sm
        WHERE sm.selection_id = p_selection AND sm.member_id = ANY(p_members)
    ), shared_problems AS (
        SELECT sr.contest_id, o.problem_id
        FROM selection_round sr JOIN solo_problem_outcome o USING (contest_id)
        JOIN trio t ON t.member_id = o.member_id
        WHERE sr.selection_id = p_selection AND cardinality(p_members) = 3
        GROUP BY sr.contest_id, o.problem_id HAVING count(*) = 3
    ), observed AS (
        SELECT sp.problem_id, t.member_id,
               bool_or(o.outcome = 'solved') AS solved, bool_or(o.outcome = 'unknown') AS missing
        FROM shared_problems sp
        JOIN solo_problem_outcome o USING (contest_id, problem_id)
        JOIN trio t ON t.member_id = o.member_id
        GROUP BY sp.problem_id, t.member_id
    ), totals AS (
        SELECT o.problem_id,
          coalesce(array_agg(member_id ORDER BY member_id) FILTER (WHERE solved), '{}') AS solved_by,
          coalesce(array_agg(member_id ORDER BY member_id) FILTER (WHERE missing AND NOT solved), '{}') AS unknown_for
        FROM observed o GROUP BY o.problem_id
    )
    SELECT *, CASE
        WHEN cardinality(solved_by) >= 2 THEN 'shared'
        WHEN cardinality(solved_by) = 1 AND cardinality(unknown_for) = 0 THEN 'unique'
        WHEN cardinality(solved_by) = 1 THEN 'covered_unconfirmed'
        WHEN cardinality(unknown_for) > 0 THEN 'unknown'
        ELSE 'uncovered' END
    FROM totals;
$$;

COMMIT;
