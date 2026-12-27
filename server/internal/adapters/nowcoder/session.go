package nowcoder

import (
	"context"
	"io"
	"net/http"
	"os"
	"strconv"

	"acmmanager/server/internal/adapters/ojhttp"
	"acmmanager/server/internal/platform"
)

// A session belongs to exactly one read, never the shared client. Pin the
// original cookies and expected identity for the entire paginated operation.
type session struct {
	expectedUID int64
	cookies     []*http.Cookie
	recheck     func(context.Context) error
}

func (c *Client) session(access *platform.Access) (session, error) {
	var auth session
	if access != nil {
		uid, err := strconv.ParseInt(access.ExternalKey, 10, 64)
		if err != nil || uid <= 0 || strconv.FormatInt(uid, 10) != access.ExternalKey {
			return auth, mismatch
		}
		cookies, err := ojhttp.Cookies(access.Session)
		if err != nil {
			return auth, expired
		}
		return session{expectedUID: uid, cookies: cookies, recheck: access.Check}, nil
	}
	if c.sessionFile == "" {
		return auth, nil
	}
	f, err := os.Open(c.sessionFile)
	if err != nil {
		return auth, denied
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, ojhttp.MaxSessionBytes+1))
	if err != nil {
		return auth, denied
	}
	defer clear(data)
	cookies, err := ojhttp.Cookies(data)
	if err != nil {
		return auth, denied
	}
	return session{cookies: cookies}, nil
}

func (s session) check(uid int64) error {
	if s.expectedUID != 0 {
		if uid <= 0 {
			return expired
		}
		if uid != s.expectedUID {
			return mismatch
		}
	} else if len(s.cookies) > 0 && uid <= 0 {
		return denied
	}
	return nil
}
