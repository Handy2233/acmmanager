// Package codeforces reads public Codeforces API data. It never accepts a
// caller-supplied origin, authentication key or source-code request.
package codeforces

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

// failure is the safe, actionable part of a failed synchronization. Only
// fixed summaries are exposed to users, never API comments or credentials.
type failure struct {
	message string
	retry   bool
}

func (f *failure) Error() string               { return f.message }
func (f *failure) SyncFailure() (string, bool) { return f.message, f.retry }

var (
	ErrHandle      = &failure{"Codeforces 账号无效或已更名，请核验账号", false}
	ErrContest     = &failure{"无法获取 Codeforces 公开榜单，请检查比赛编号和可见范围", false}
	ErrPending     = &failure{"Codeforces 终榜尚未公布，请稍后再试", false}
	ErrRateLimited = &failure{"Codeforces 请求频率受限", true}
	ErrUnavailable = &failure{"Codeforces 暂时无法访问", true}
	ErrInvalid     = &failure{"Codeforces 数据格式异常，未推进同步进度", false}
	ErrCursor      = &failure{"Codeforces 同步进度无效，请联系管理员", false}

	handlePattern  = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,100}$`)
	contestPattern = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
	indexPattern   = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)

	// One budget for all accounts, manual requests, retries and standings.
	publicRequests = &limiter{turn: make(chan struct{}, 1), interval: 2500 * time.Millisecond}
)

// Adapter returns the same matching and CSV capabilities when sync is disabled.
func Adapter(enabled bool) platform.Adapter {
	a := platform.Adapter{
		Code: "codeforces", Name: "Codeforces", NormalizeAccount: normalize,
		ImportKinds: []platform.ImportKind{platform.Results, platform.Cells},
	}
	if enabled {
		c := New()
		a.FetchSubmissions = c.Submissions
		a.FetchStandings = c.Standings
		a.DiscoverContests = c.DiscoverContests
	}
	return a
}

func normalize(handle string) (string, error) {
	handle = strings.TrimSpace(handle)
	if !handlePattern.MatchString(handle) {
		return "", ErrHandle
	}
	return strings.ToLower(handle), nil
}

type Client struct {
	http     *http.Client
	limit    *limiter
	pageSize int
}

func New() *Client {
	return &Client{
		http: &http.Client{
			Timeout:       45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		limit:    publicRequests,
		pageSize: 500,
	}
}

type limiter struct {
	turn     chan struct{}
	next     time.Time
	interval time.Duration
}

func (l *limiter) wait(ctx context.Context) error {
	select {
	case l.turn <- struct{}{}:
		defer func() { <-l.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if delay := time.Until(l.next); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.next = time.Now().Add(l.interval)
	return nil
}

type envelope[T any] struct {
	Status  string
	Comment string
	Result  *T
}

// Do not expose upstream bodies or user-supplied transport error text.
func request[T any](ctx context.Context, c *Client, method string, query url.Values, maxBytes int64) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://codeforces.com/api/"+method+"?"+query.Encode(), nil)
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ACM-Manager/1.0")
	if err := c.limit.wait(ctx); err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrRateLimited
	case resp.StatusCode >= 500:
		return nil, ErrUnavailable
	case resp.StatusCode >= 400 && resp.StatusCode != http.StatusBadRequest:
		if method == "user.status" && resp.StatusCode == http.StatusNotFound {
			return nil, ErrHandle
		}
		if method == "contest.standings" && resp.StatusCode == http.StatusNotFound {
			return nil, ErrContest
		}
		return nil, ErrUnavailable
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest:
		return nil, ErrUnavailable
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxBytes))
	var data envelope[T]
	if err := dec.Decode(&data); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrInvalid
	}
	if data.Status == "FAILED" {
		reason := strings.ToLower(data.Comment)
		switch {
		case strings.Contains(reason, "limit exceeded"), strings.Contains(reason, "too many requests"):
			return nil, ErrRateLimited
		case method == "user.status" && (strings.Contains(reason, "handle") || strings.Contains(reason, "not found")):
			return nil, ErrHandle
		case method == "contest.standings" && (strings.Contains(reason, "contest") || strings.Contains(reason, "access")):
			return nil, ErrContest
		default:
			return nil, ErrUnavailable
		}
	}
	if resp.StatusCode != http.StatusOK || data.Status != "OK" || data.Result == nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrInvalid
	}
	return data.Result, nil
}

// A single-member team, ghost or manager is not an individual contestant.
type party struct {
	ContestID       int64
	TeamID          *int64
	TeamName        string
	Ghost           bool
	ParticipantType string
	Members         []struct{ Handle string }
}

func (p party) personal() bool {
	return !p.Ghost && p.TeamID == nil && p.TeamName == "" && len(p.Members) == 1
}

type problem struct {
	ContestID         int64
	ProblemsetName    string
	Index, Name, Type string
	Points            *float64
	Rating            int
	Tags              []string
}
