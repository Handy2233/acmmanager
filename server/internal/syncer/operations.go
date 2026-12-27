package syncer

import (
	"context"
	"net/http"
	"time"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

// SetAccountInterval sets the expected freshness before serving requests.
// Use the same value as Run. Zero disables overdue warnings for manual sync.
func (s *Service) SetAccountInterval(interval time.Duration) {
	s.accountInterval = max(interval, 0)
}

type syncReport struct {
	AsOf      time.Time      `json:"asOf"`
	Platforms []syncPlatform `json:"platforms"`
}

type syncPlatform struct {
	Platform               string     `json:"platform"`
	Name                   string     `json:"name"`
	CanDiscover            bool       `json:"canDiscover"`
	CanSyncAccounts        bool       `json:"canSyncAccounts"`
	CanSyncStandings       bool       `json:"canSyncStandings"`
	AccountIntervalSeconds int64      `json:"accountIntervalSeconds"`
	ContestIntervalSeconds int64      `json:"contestIntervalSeconds"`
	VerifiedAccounts       int        `json:"verifiedAccounts"`
	PendingAccounts        int        `json:"pendingAccounts"`
	CoveredAccounts        int        `json:"coveredAccounts"`
	DelayedAccounts        int        `json:"delayedAccounts"`
	LastAccountSuccess     *time.Time `json:"lastAccountSuccess"`
	LastCalendarSuccess    *time.Time `json:"lastCalendarSuccess"`
	CalendarError          string     `json:"calendarError"`
	CalendarEvents         int        `json:"calendarEvents"`
	BoardsReady            int        `json:"boardsReady"`
	BoardsFailed           int        `json:"boardsFailed"`
	Queued                 int        `json:"queued"`
	Running                int        `json:"running"`
	Failed24h              int        `json:"failed24h"`
	LastFailure            string     `json:"lastFailure"`
	LastFailureAt          *time.Time `json:"lastFailureAt"`
}

func (s *Service) operations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user := httpx.Actor(r)
	if user.ID <= 0 || user.Archived || (user.Role != "coach" && user.Role != "admin") {
		httpx.Error(w, r, http.StatusForbidden, "FORBIDDEN", "仅教练和管理员可查看同步状态")
		return
	}
	report, err := s.syncReport(r.Context())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

// One statement gives all counters the same snapshot. Aggregate each source
// separately so that contests, accounts and jobs cannot multiply one another.
// Fetch only an error flag and failure times, never stored messages or payloads.
const syncReportSQL = `WITH accounts AS (
    SELECT a.platform,
           count(*) FILTER (WHERE a.verified_at IS NOT NULL) AS verified,
           count(*) FILTER (WHERE a.verified_at IS NULL) AS pending,
           count(*) FILTER (WHERE a.verified_at IS NOT NULL AND
               (p.observed_at IS NOT NULL OR (a.covered_from IS NOT NULL AND a.covered_until IS NOT NULL))) AS covered,
           count(*) FILTER (WHERE a.verified_at IS NOT NULL AND
               coalesce(p.observed_at,a.covered_until,a.verified_at)<$2::timestamptz-$3::float8*interval '1 second') AS delayed,
           max(coalesce(p.observed_at,a.covered_until)) FILTER (WHERE a.verified_at IS NOT NULL) AS success
    FROM oj_account a JOIN member m ON m.id=a.member_id LEFT JOIN account_practice p ON p.account_id=a.id
    WHERE a.disabled_at IS NULL AND m.role='member' AND m.archived_at IS NULL
    GROUP BY a.platform
), boards AS (
    SELECT c.platform,
           count(*) FILTER (WHERE a.last_error='' AND a.board IS NOT NULL AND a.fetched_at IS NOT NULL
               AND (a.attempted_at IS NULL OR a.attempted_at<=a.fetched_at)) AS ready,
           count(*) FILTER (WHERE a.last_error<>'') AS failed
    FROM contest c JOIN contest_automation a ON a.contest_id=c.id
    WHERE c.format='solo' AND c.kind='official' AND c.phase IN ('scheduled','provisional')
      AND c.ends_at<=$2 AND c.starts_at>=$2-interval '28 days'
    GROUP BY c.platform
), jobs AS (
    SELECT payload->>'platform' AS platform,
           count(*) FILTER (WHERE status='queued' OR (status='running' AND lease_until<=$2)) AS queued,
           count(*) FILTER (WHERE status='running' AND lease_until>$2) AS running,
           count(*) FILTER (WHERE status='failed' AND run_after>=$2-interval '24 hours') AS failed_24h,
           max(run_after) FILTER (WHERE status='failed' AND kind='sync_account') AS account_failure,
           max(run_after) FILTER (WHERE status='failed' AND kind='refresh_contest') AS contest_failure
    FROM job
    WHERE kind IN ('sync_account','refresh_contest')
      AND (status IN ('queued','running') OR (status='failed' AND run_after<=$2))
    GROUP BY payload->>'platform'
)
SELECT p.platform,coalesce(a.verified,0),coalesce(a.pending,0),coalesce(a.covered,0),coalesce(a.delayed,0),
       a.success,f.synced_at,coalesce(f.last_error<>'',false),coalesce(f.event_count,0),
       coalesce(b.ready,0),coalesce(b.failed,0),coalesce(j.queued,0),coalesce(j.running,0),
       coalesce(j.failed_24h,0),j.account_failure,j.contest_failure
FROM unnest($1::text[]) WITH ORDINALITY p(platform,position)
LEFT JOIN accounts a USING (platform)
LEFT JOIN contest_feed f USING (platform)
LEFT JOIN boards b USING (platform)
LEFT JOIN jobs j USING (platform)
ORDER BY p.position`

// Coverage counts successful scans even with no submissions. A verified
// account is due one interval after verification or the last successful scan.
// A ready board is a current cache, including zero matches, not a published
// result. The queue includes delayed retries and expired leases awaiting claim.
// Terminal jobs record their failure time in run_after; retries are not failures.
func (s *Service) syncReport(ctx context.Context) (syncReport, error) {
	info := s.registry.List()
	codes := make([]string, 0, len(info))
	modules := make(map[string]platform.Info, len(info))
	for _, item := range info {
		codes = append(codes, item.Code)
		modules[item.Code] = item
	}
	report := syncReport{AsOf: time.Now().UTC(), Platforms: make([]syncPlatform, 0, len(info))}
	rows, err := s.db.Query(ctx, syncReportSQL, codes, report.AsOf, s.accountInterval.Seconds())
	if err != nil {
		return syncReport{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item syncPlatform
		var calendarFailed bool
		var accountFailure, contestFailure *time.Time
		if err := rows.Scan(&item.Platform, &item.VerifiedAccounts, &item.PendingAccounts, &item.CoveredAccounts,
			&item.DelayedAccounts, &item.LastAccountSuccess, &item.LastCalendarSuccess, &calendarFailed, &item.CalendarEvents,
			&item.BoardsReady, &item.BoardsFailed, &item.Queued, &item.Running, &item.Failed24h, &accountFailure, &contestFailure); err != nil {
			return syncReport{}, err
		}
		mod := modules[item.Platform]
		item.Name = mod.Name
		item.CanSyncAccounts = mod.SyncSubmissions || mod.SyncPractice
		item.CanDiscover = mod.DiscoverContests
		item.CanSyncStandings = mod.SyncStandings
		if item.CanSyncAccounts && s.accountInterval > 0 {
			item.AccountIntervalSeconds = int64(s.accountInterval / time.Second)
		} else {
			item.DelayedAccounts = 0
		}
		if mod.DiscoverContests {
			item.ContestIntervalSeconds = int64(s.contestInterval / time.Second)
		}
		if calendarFailed {
			item.CalendarError = "最近一次赛程刷新失败"
		}
		switch {
		case accountFailure != nil && (contestFailure == nil || accountFailure.After(*contestFailure)):
			item.LastFailureAt = accountFailure
			item.LastFailure = "个人提交同步失败"
			if mod.SyncPractice {
				item.LastFailure = "个人练习汇总同步失败"
			}
		case contestFailure != nil:
			item.LastFailureAt = contestFailure
			item.LastFailure = "手动同步榜单失败"
		}
		report.Platforms = append(report.Platforms, item)
	}
	return report, rows.Err()
}
