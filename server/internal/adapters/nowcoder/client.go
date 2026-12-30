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
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type failure struct {
	msg   string
	retry bool
}

func (f *failure) Error() string               { return f.msg }
func (f *failure) SyncFailure() (string, bool) { return f.msg, f.retry }

var (
	invalid     = &failure{"牛客返回的比赛或榜单数据不完整，请核对比赛编号与来源", false}
	denied      = &failure{"当前身份无法查看牛客榜单，请检查服务端授权或使用成绩表补录", false}
	unavailable = &failure{"牛客服务暂时不可用，请稍后重试", true}
	pending     = &failure{"牛客尚未完成评测或未公开赛时总榜，暂不采纳", false}
	digits      = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
	pageData    = regexp.MustCompile(`window\.pageInfo\s*=\s*`)
)

const baseURL = "https://ac.nowcoder.com"
const pageSize = 50
const maxPages = 40

type Client struct {
	http                *http.Client
	school, sessionFile string
	turn                chan struct{}
	interval            time.Duration
	next                time.Time
}

// One shared instance per server. No client-supplied URLs, login information,
// or credentials in job payloads. Without a session only the public view is used.
func New(school, sessionFile string) *Client {
	return &Client{
		school: strings.TrimSpace(school), sessionFile: sessionFile,
		turn: make(chan struct{}, 1), interval: 2 * time.Second,
		http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (c *Client) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	return c.request(ctx, path, limit, true)
}

// The public calendar never needs the optional standings session.
func (c *Client) request(ctx context.Context, path string, limit int64, withSession bool) ([]byte, error) {
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.turn }()
	if d := time.Until(c.next); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", baseURL+path, nil)
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("User-Agent", "ACM-Manager/1.0")
	if withSession && c.sessionFile != "" {
		// An optional, operator-provisioned site session is read only here.
		// Never follow redirects, propagate response headers, or log secrets.
		f, err := os.Open(c.sessionFile)
		if err != nil {
			return nil, denied
		}
		data, err := io.ReadAll(io.LimitReader(f, 8193))
		_ = f.Close()
		raw := strings.TrimSpace(string(data))
		if err != nil || raw == "" || len(data) > 8192 || strings.ContainsAny(raw, "\r\n") {
			return nil, denied
		}
		cookies, err := http.ParseCookie(raw)
		if err != nil || len(cookies) == 0 {
			return nil, denied
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
	}
	c.next = time.Now().Add(c.interval)
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unavailable
	}
	defer response.Body.Close()
	if response.StatusCode == 429 || response.StatusCode >= 500 {
		return nil, unavailable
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
}

func (c *Client) event(ctx context.Context, id string) (eventInfo, error) {
	var event eventInfo
	if !digits.MatchString(id) {
		return event, invalid
	}
	html, err := c.get(ctx, "/acm/contest/"+id, 3<<20)
	if err != nil {
		return event, err
	}
	match := pageData.FindIndex(html)
	if match == nil {
		return event, denied
	}
	if err = json.NewDecoder(bytes.NewReader(html[match[1]:])).Decode(&event); err != nil ||
		strconv.FormatInt(event.ContestID, 10) != id || event.Name == "" || utf8.RuneCountInString(event.Name) > 160 ||
		event.StartTime <= 0 || event.EndTime <= event.StartTime {
		return event, invalid
	}
	return event, nil
}
func (c *Client) page(ctx context.Context, id string, n int) (ranking, error) {
	// ALL includes both official and starred contestants. The contest-time flag
	// excludes later practice, which can otherwise look like participation.
	args := url.Values{"id": {id}, "rankScope": {"ALL"}, "onlyContestRank": {"true"}, "page": {strconv.Itoa(n)}, "limit": {strconv.Itoa(pageSize)}}
	if c.school != "" && c.sessionFile != "" {
		args.Set("searchUserName", c.school)
	}
	data, err := c.get(ctx, "/acm-heavy/acm/contest/real-time-rank-data?"+args.Encode(), 8<<20)
	if err != nil {
		return ranking{}, err
	}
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
	if c.sessionFile != "" && i.BasicUID <= 0 {
		return ranking{}, denied
	}
	if !d.IsContestFinished || !i.OnlyContestRankApplied || i.PostContestRankEnabled || i.PostContestAppendEnabled {
		return ranking{}, pending
	}
	if strconv.FormatInt(i.ContestID, 10) != id || i.RankScope != "ALL" || i.PageCurrent != n ||
		i.PageSize != pageSize || i.PageCount < 0 || i.RankCount < 0 || i.PageCount != (i.RankCount+pageSize-1)/pageSize ||
		d.RankData == nil || len(d.ProblemData) == 0 || len(d.ProblemData) > 200 ||
		len(d.RankData) != min(pageSize, i.RankCount-(n-1)*pageSize) {
		return ranking{}, invalid
	}
	return *d, nil
}
