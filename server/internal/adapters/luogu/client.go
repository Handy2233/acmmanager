// Package luogu reads public and authorized Luogu pages. Only the small,
// typed subset needed by the team is decoded from the page's JSON context.
package luogu

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/adapters/ojhttp"
	"acmmanager/server/internal/platform"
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
	invalid     = &failure{msg: "洛谷页面或数据结构不完整，已保留上次有效结果"}
	denied      = &failure{msg: "当前账号无法查看洛谷数据，请核对公开范围或平台权限", status: "limited"}
	expired     = &failure{msg: "洛谷授权不可用或已失效，请更新授权后重试", status: "expired"}
	mismatch    = &failure{msg: "洛谷登录身份与组长绑定的 UID 不符，请核对授权", status: "mismatch"}
	rateLimited = &failure{msg: "洛谷请求频率受限，已暂停该平台后续请求", retry: true}
	unavailable = &failure{msg: "洛谷暂时无法访问，请稍后重试", retry: true}
	pending     = &failure{msg: "洛谷尚未公布可复核的赛时榜单，请等待比赛结束并解封后重试"}
	limited     = &failure{msg: "洛谷公开范围或数据量受限，暂未取得完整结果", status: "limited"}
	siteBudget  = ojhttp.NewLimiter(3 * time.Second)
	contextTag  = regexp.MustCompile(`(?i)<script\s+[^>]*\bid\s*=\s*["']lentille-context["'][^>]*>`)
	pagePath    = regexp.MustCompile(`^/(contest/(list|[1-9][0-9]{0,11}(/scoreboard)?)|user/[1-9][0-9]{0,11}(/practice)?)$`)
)

const maxPageBytes = 8 << 20

func validID(s string) bool {
	n, e := strconv.ParseInt(s, 10, 64)
	return e == nil && n > 0 && len(s) <= 12 && strconv.FormatInt(n, 10) == s
}

type Client struct {
	http  *http.Client
	limit *ojhttp.Limiter
}

func New() *Client {
	return &Client{limit: siteBudget, http: &http.Client{
		Timeout:       18 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Each page has its own request identity. No redirect, cookie jar or
// response header is reused by another request.
func (c *Client) raw(ctx context.Context, path string, query url.Values, access *platform.Access, maxBytes int64) ([]byte, error) {
	if !pagePath.MatchString(path) || maxBytes <= 0 || maxBytes > 64<<20 {
		return nil, invalid
	}
	endpoint := url.URL{Scheme: "https", Host: "www.luogu.com.cn", Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, invalid
	}
	if strings.HasSuffix(path, "/scoreboard") {
		req.Header.Set("Accept", "application/json,application/octet-stream,*/*")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
	}
	req.Header.Set("User-Agent", "ACM-Manager/1.2")
	var check func(context.Context) error
	if access != nil {
		if !validID(access.ExternalKey) {
			return nil, mismatch
		}
		cookies, err := ojhttp.Cookies(access.Session)
		if err != nil {
			return nil, expired
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		check = access.Check
	}
	if err = c.limit.Start(ctx, check); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, denied
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unavailable
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusAccepted:
		return nil, pending
	case res.StatusCode == http.StatusTooManyRequests:
		c.limit.Backoff(res.Header.Get("Retry-After"))
		return nil, rateLimited
	case res.StatusCode >= 500:
		return nil, unavailable
	case res.StatusCode == http.StatusUnauthorized && access != nil:
		return nil, expired
	case res.StatusCode != http.StatusOK:
		return nil, denied
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, unavailable
	}
	if int64(len(body)) > maxBytes {
		return nil, limited
	}
	return body, nil
}

func (c *Client) page(ctx context.Context, path string, query url.Values, access *platform.Access, template string, out any) error {
	if template == "" || out == nil {
		return invalid
	}
	body, err := c.raw(ctx, path, query, access, maxPageBytes)
	if err != nil {
		return err
	}
	defer clear(body)
	open := contextTag.FindIndex(body)
	if open == nil {
		return denied
	}
	tail := body[open[1]:]
	closeAt := bytes.Index(tail, []byte("</script>"))
	if closeAt < 0 || contextTag.Match(tail[closeAt:]) {
		return invalid
	}
	var page struct {
		Template string
		Status   int
		Data     json.RawMessage
		User     *struct{ UID int64 }
	}
	if err = json.Unmarshal(tail[:closeAt], &page); err != nil {
		return invalid
	}
	// The viewer is the top-level user, not the profile under data.user.
	if access != nil {
		if page.User == nil || page.User.UID <= 0 {
			return expired
		}
		if strconv.FormatInt(page.User.UID, 10) != access.ExternalKey {
			return mismatch
		}
	}
	if page.Status == 401 || page.Status == 403 {
		return denied
	}
	if page.Status != 200 || !slices.Contains(strings.Split(template, "|"), page.Template) || len(page.Data) == 0 || bytes.Equal(page.Data, []byte("null")) {
		return invalid
	}
	if err = json.Unmarshal(page.Data, out); err != nil {
		return invalid
	}
	return nil
}
