// Package nowcoder reads contest metadata and contest-time personal rankings
// from the competition site. These web endpoints are not a versioned API.
// Unknown response shapes or authorization limits must never become zero scores.
package nowcoder

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"acmmanager/server/internal/adapters/ojhttp"
)

type failure struct {
	msg    string
	retry  bool
	status string
}

func (f *failure) Error() string               { return f.msg }
func (f *failure) SyncFailure() (string, bool) { return f.msg, f.retry }
func (f *failure) CollectorStatus() string {
	if f.status == "" {
		return "error"
	}
	return f.status
}

var (
	invalid     = &failure{msg: "牛客返回的比赛或榜单数据不完整，请核对比赛编号与来源"}
	denied      = &failure{msg: "当前身份无法查看牛客榜单，请检查服务端授权或使用成绩表补录", status: "limited"}
	expired     = &failure{msg: "牛客采集授权不可用或已失效，请更新授权后重试", status: "expired"}
	mismatch    = &failure{msg: "牛客登录身份与已核验账号不符，请核对采集授权", status: "mismatch"}
	rateLimited = &failure{msg: "牛客请求频率受限，已暂停该平台的后续请求", retry: true}
	unavailable = &failure{msg: "牛客服务暂时不可用，请稍后重试", retry: true}
	pending     = &failure{msg: "牛客尚未完成评测或未公开赛时总榜，暂不采纳"}
	digits      = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
	pageData    = regexp.MustCompile(`window\.pageInfo\s*=\s*`)
)

const baseURL = "https://ac.nowcoder.com"
const pageSize = 50
const maxPages = 40

var siteBudget = ojhttp.NewLimiter(2 * time.Second)

type Client struct {
	http                *http.Client
	school, sessionFile string
	limit               *ojhttp.Limiter
}

// No client-supplied URLs, shared cookie jar or credentials in job payloads.
// Without a session only the public view is used.
func New(school, sessionFile string) *Client {
	return &Client{
		school: strings.TrimSpace(school), sessionFile: sessionFile,
		limit: siteBudget,
		http:  &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (c *Client) request(ctx context.Context, path string, limit int64, auth session) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", baseURL+path, nil)
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("User-Agent", auth.userAgent())
	for _, cookie := range auth.cookies {
		req.AddCookie(cookie)
	}
	if err := c.limit.Start(ctx, auth.recheck); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A grant check may contain storage details. Never forward it.
		return nil, expired
	}
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		c.limit.Backoff(response.Header.Get("Retry-After"))
		return nil, rateLimited
	}
	if response.StatusCode >= 500 {
		return nil, unavailable
	}
	if response.StatusCode == http.StatusUnauthorized && len(auth.cookies) > 0 {
		return nil, expired
	}
	if response.StatusCode != 200 {
		return nil, denied
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, unavailable
	}
	if int64(len(data)) > limit {
		return nil, invalid
	}
	return data, nil
}

type eventInfo struct {
	ContestID                  int64
	StartTime, EndTime         int64
	Name                       string
	IsFinished, RankingVisible bool
	SettingInfo                struct{ RankLimit int }
	viewerID                   int64
}

func (c *Client) event(ctx context.Context, id string, auth session) (eventInfo, error) {
	var event eventInfo
	if !digits.MatchString(id) {
		return event, invalid
	}
	html, err := c.request(ctx, "/acm/contest/"+id, 3<<20, auth)
	if err != nil {
		return event, err
	}
	defer clear(html)
	match := pageData.FindIndex(html)
	if match == nil {
		return event, denied
	}
	if err = json.NewDecoder(bytes.NewReader(html[match[1]:])).Decode(&event); err != nil ||
		strconv.FormatInt(event.ContestID, 10) != id || event.Name == "" || utf8.RuneCountInString(event.Name) > 160 ||
		event.StartTime <= 0 || event.EndTime <= event.StartTime || event.SettingInfo.RankLimit < 0 {
		return event, invalid
	}
	event.viewerID, err = auth.viewer(html[:match[0]])
	return event, err
}

func (c *Client) page(ctx context.Context, id string, n int, auth session, event eventInfo) (ranking, error) {
	// ALL includes both official and starred contestants. The contest-time flag
	// excludes later practice, which can otherwise look like participation.
	args := url.Values{"id": {id}, "rankScope": {"ALL"}, "onlyContestRank": {"true"}}
	// limit caps the ranked population, not the size of an individual page.
	// Respect the contest's own cap and keep unfiltered public reads small.
	limit := event.SettingInfo.RankLimit
	if c.school != "" {
		args.Set("searchUserName", c.school)
	} else if event.viewerID == 0 && (limit == 0 || limit > pageSize) {
		limit = pageSize
	}
	args.Set("limit", strconv.Itoa(limit))
	if n > 1 || c.school == "" {
		args.Set("page", strconv.Itoa(n))
	}
	data, err := c.request(ctx, "/acm-heavy/acm/contest/real-time-rank-data?"+args.Encode(), 8<<20, auth)
	if err != nil {
		return ranking{}, err
	}
	defer clear(data)
	var envelope struct {
		Code *int
		Data *ranking
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Code == nil {
		return ranking{}, invalid
	}
	if *envelope.Code != 0 {
		return ranking{}, denied
	}
	if envelope.Data == nil {
		return ranking{}, invalid
	}
	d := envelope.Data
	i := d.BasicInfo
	if !d.IsContestFinished || !i.OnlyContestRankApplied || (i.OnlyContestRank != nil && !*i.OnlyContestRank) || i.PostContestRankEnabled || i.PostContestAppendEnabled {
		return ranking{}, pending
	}
	if i.ContestID != event.ContestID || i.RankScope != "ALL" || i.PageCurrent != n || i.SearchUserName != c.school ||
		i.PageSize != pageSize || i.PageCount < 0 || i.RankCount < 0 || i.PageCount != (i.RankCount+pageSize-1)/pageSize ||
		d.RankData == nil || len(d.ProblemData) == 0 || len(d.ProblemData) > 200 ||
		len(d.RankData) != min(pageSize, i.RankCount-(n-1)*pageSize) {
		return ranking{}, invalid
	}
	// The ranking response cannot attest to the viewer. Bracket each page
	// with the same session and verify the event is still visible and stable.
	if event.viewerID != 0 {
		after, err := c.event(ctx, id, auth)
		if err != nil {
			return ranking{}, err
		}
		if after.viewerID != event.viewerID {
			return ranking{}, mismatch
		}
		if after != event {
			return ranking{}, invalid
		}
	}
	return *d, nil
}
