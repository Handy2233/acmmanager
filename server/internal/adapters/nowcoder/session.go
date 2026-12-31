package nowcoder

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"regexp"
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
	dedicated   bool
}

// Chrome's reduced Android phone UA uses a fixed OS version and model.
// https://www.chromium.org/updates/ua-reduction/
const androidChromeUA = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Mobile Safari/537.36"

// Choose per read so concurrent calendar and individual requests keep their
// existing headers even when the same client uses a dedicated account.
func (s session) userAgent() string {
	if s.dedicated {
		return androidChromeUA
	}
	return "ACM-Manager/1.0"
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
	return session{cookies: cookies, dedicated: true}, nil
}

var (
	loginScript = regexp.MustCompile(`<script(?:\s+type=(?:"text/javascript"|'text/javascript'))?\s*>\s*window\.isLogin\s*=\s*(true|false)\s*;\s*window\.globalInfo\s*=\s*\{`)
	ownerField  = regexp.MustCompile(`^\s*(?:ownerId|"ownerId"|'ownerId')\s*:\s*(["']?)([1-9][0-9]{0,18})(["']?)\s*[,}]`)
)

// The site's viewer is globalInfo.ownerId. The contest's uid and the rank
// response's basicUid are not evidence that the current reader is signed in.
// Read only the bootstrap preceding pageInfo, never execute page scripts.
func (s session) viewer(header []byte) (int64, error) {
	if len(s.cookies) == 0 {
		return 0, nil
	}
	blocks := loginScript.FindAllSubmatchIndex(header, 2)
	if len(blocks) != 1 {
		return 0, denied
	}
	m := blocks[0]
	if !bytes.Equal(header[m[2]:m[3]], []byte("true")) {
		return 0, expired
	}
	// In the signed-in bootstrap ownerId is the first property. Reject
	// unfamiliar layouts rather than finding an ID inside arbitrary text.
	script, _, closed := bytes.Cut(header[m[1]:], []byte("</script>"))
	if !closed || !bytes.Contains(script, []byte("}")) || bytes.Count(script, []byte("ownerId")) != 1 {
		return 0, denied
	}
	owner := ownerField.FindSubmatch(script)
	if owner == nil || !bytes.Equal(owner[1], owner[3]) {
		return 0, denied
	}
	uid, err := strconv.ParseInt(string(owner[2]), 10, 64)
	if err != nil {
		return 0, denied
	}
	if s.expectedUID != 0 && s.expectedUID != uid {
		return 0, mismatch
	}
	return uid, nil
}
