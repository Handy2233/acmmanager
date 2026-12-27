// Package collectorfile isolates operator-provided collector authorization
// from the database and HTTP layer. Errors never contain a path or file data.
package collectorfile

import (
	"errors"
	"time"
)

var errUnavailable = errors.New("采集授权文件不可用，请检查目录、权限和单行内容")

// Ready validates the same file as Read, without returning authorization data.
// A valid file does not establish that the provider accepts the session.
func Ready(dir, platform string, grantID int64) (time.Time, bool) {
	data, modified, err := Read(dir, platform, grantID)
	clear(data)
	return modified, err == nil
}
