package contests

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/platform"
)

// The official-only unique index cannot serialize a feed import against a
// coach concurrently creating a training event with the same upstream ID.
func lockSchedule(ctx context.Context, tx pgx.Tx, code string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('contest-feed:'||$1::text,0))", code)
	return err
}

func externalContestKey(code, raw string) string {
	key := strings.TrimSpace(raw)
	if (code == "codeforces" || code == "nowcoder" || code == "luogu") && strings.Trim(key, "0123456789") == "" {
		return strings.TrimLeft(key, "0")
	}
	return key
}

func checkManualSource(ctx context.Context, tx pgx.Tx, in createInput) error {
	if in.Platform == "local" || in.Kind == "virtual" || in.ExternalKey == "" {
		return nil
	}
	if err := lockSchedule(ctx, tx, in.Platform); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM contest c
	    JOIN contest_automation a ON a.contest_id=c.id
	    WHERE c.platform=$1 AND c.external_key=$2 AND c.phase<>'cancelled')`, in.Platform, in.ExternalKey).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return conflict("该场比赛已自动收录，请直接设置应到名单。重做原题可另建虚拟赛")
	}
	return nil
}

func validRuleset(value string) bool {
	return slices.Contains([]string{"icpc", "cf", "oi", "ioi", "other"}, value)
}

// Discover updates the public calendar only. An event becomes a training
// obligation solely through a separate, coach-authored attendance roster.
func Discover(ctx context.Context, tx pgx.Tx, code string, events []platform.ScheduledContest) error {
	if code == "" || code == "local" {
		return invalid("比赛日程缺少外站平台")
	}
	items := make([]platform.ScheduledContest, 0, len(events))
	seen := map[string]bool{}
	for _, e := range events {
		e.ExternalKey = externalContestKey(code, e.ExternalKey)
		e.Title = strings.TrimSpace(e.Title)
		e.Series = strings.TrimSpace(e.Series)
		if e.Ruleset == "" {
			e.Ruleset = "other"
		}
		if e.ExternalKey == "" || !validText(e.ExternalKey, 100) || e.Title == "" || !validText(e.Title, 160) ||
			e.Series == "" || !validText(e.Series, 100) || !validRuleset(e.Ruleset) ||
			e.StartsAt.IsZero() || !e.StartsAt.Truncate(time.Microsecond).Before(e.EndsAt.Truncate(time.Microsecond)) {
			return invalid("外站比赛编号、赛程或赛制无效")
		}
		if !seen[e.ExternalKey] {
			seen[e.ExternalKey] = true
			items = append(items, e)
		}
	}
	if err := lockSchedule(ctx, tx, code); err != nil {
		return err
	}
	// Existing manually created events, including cancellations, keep their
	// original identity. A virtual replay is independent of the real contest.
	const incoming = `WITH incoming AS (
	    SELECT "ExternalKey" AS key,"Title" AS title,"Ruleset" AS ruleset,"Series" AS series,
	           "StartsAt" AS starts_at,"EndsAt" AS ends_at
	    FROM jsonb_to_recordset($2::jsonb) AS e("ExternalKey" text,"Title" text,
	        "Ruleset" text,"Series" text,"StartsAt" timestamptz,"EndsAt" timestamptz)
	)`
	if _, err := tx.Exec(ctx, incoming+`, inserted AS (
	    INSERT INTO contest(event_key,platform,external_key,title,format,kind,ruleset,starts_at,ends_at,phase)
	    SELECT 'auto-'||$1::text||'-'||i.key,$1,i.key,i.title,'solo','official',i.ruleset,i.starts_at,i.ends_at,
	           CASE WHEN i.ends_at<=now() THEN 'provisional' ELSE 'scheduled' END
	    FROM incoming i
	    WHERE NOT EXISTS(
	        SELECT FROM contest c WHERE c.platform=$1 AND c.kind<>'virtual' AND c.format='solo'
	          AND (c.external_key=i.key OR ($1 IN ('nowcoder','codeforces','luogu') AND c.external_key~'^[0-9]+$'
	               AND ltrim(c.external_key,'0')=i.key)))
	    ON CONFLICT DO NOTHING RETURNING id,external_key
	) INSERT INTO contest_automation(contest_id,series)
	  SELECT n.id,i.series FROM inserted n JOIN incoming i ON i.key=n.external_key`, code, items); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, incoming+`, upcoming AS (
	    SELECT c.id,i.* FROM contest c JOIN contest_automation a ON a.contest_id=c.id
	    JOIN incoming i ON i.key=c.external_key
	    WHERE c.platform=$1 AND c.starts_at>now() AND c.phase='scheduled' AND NOT c.problem_list_verified
	      AND NOT EXISTS(SELECT FROM result WHERE contest_id=c.id)
	    ORDER BY c.id FOR UPDATE OF c
	), updated AS (
	    UPDATE contest c SET title=u.title,ruleset=u.ruleset,starts_at=u.starts_at,ends_at=u.ends_at
	    FROM upcoming u WHERE c.id=u.id
	      AND (c.title,c.ruleset,c.starts_at,c.ends_at) IS DISTINCT FROM (u.title,u.ruleset,u.starts_at,u.ends_at)
	) UPDATE contest_automation a SET series=u.series FROM upcoming u
	  WHERE a.contest_id=u.id AND a.series<>u.series`, code, items); err != nil {
		return err
	}
	// Some upstream calendars drop a contest as soon as it ends.
	_, err := tx.Exec(ctx, `UPDATE contest c SET phase='provisional' FROM contest_automation a
	    WHERE c.id=a.contest_id AND c.platform=$1 AND c.phase='scheduled' AND c.ends_at<=now()`, code)
	return err
}
