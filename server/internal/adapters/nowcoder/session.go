package nowcoder

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strconv"

	"acmmanager/server/internal/platform"
)

// A session belongs to exactly one read, never the shared client. Pin the
// original cookies and expected identity for the entire paginated operation.
type session struct {
	expectedUID int64
	cookies     []*http.Cookie
	recheck     func(context.Context) error
}

const maxSessionBytes = 8192

// ValidSession validates the format offline before a credential rotation.
func ValidSession(data []byte) bool {
	_, err := parseCookies(data)
	return err == nil
}

func parseCookies(data []byte) ([]*http.Cookie, error) {
	if len(data) > maxSessionBytes {
		return nil, expired
	}
	// Accept one conventional file terminator, never embedded headers.
	if bytes.HasSuffix(data, []byte("\n")) {
		data = bytes.TrimSuffix(data, []byte("\n"))
		data = bytes.TrimSuffix(data, []byte("\r"))
	}
	if bytes.ContainsAny(data, "\r\n") {
		return nil, expired
	}
	cookies, err := http.ParseCookie(string(bytes.TrimSpace(data)))
	if err != nil || len(cookies) == 0 {
		return nil, expired
	}
	return cookies, nil
}

func (c *Client) session(access *platform.Access) (session, error) {
	var auth session
	if access != nil {
		uid, err := strconv.ParseInt(access.ExternalKey, 10, 64)
		if err != nil || uid <= 0 || strconv.FormatInt(uid, 10) != access.ExternalKey {
			return auth, mismatch
		}
		cookies, err := parseCookies(access.Session)
		if err != nil {
			return auth, err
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
	data, err := io.ReadAll(io.LimitReader(f, maxSessionBytes+1))
	if err != nil {
		return auth, denied
	}
	defer clear(data)
	cookies, err := parseCookies(data)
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
