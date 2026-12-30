package ojhttp

import (
	"bytes"
	"errors"
	"net/http"
)

var errFormat = errors.New("invalid session format")

const MaxSessionBytes = 8192

// ValidSession validates the format offline before a credential rotation.
func ValidSession(data []byte) bool {
	_, err := Cookies(data)
	return err == nil
}

func Cookies(data []byte) ([]*http.Cookie, error) {
	if len(data) > MaxSessionBytes {
		return nil, errFormat
	}
	// Accept one conventional file terminator, never embedded headers.
	if bytes.HasSuffix(data, []byte("\n")) {
		data = bytes.TrimSuffix(data, []byte("\n"))
		data = bytes.TrimSuffix(data, []byte("\r"))
	}
	if bytes.ContainsAny(data, "\r\n") {
		return nil, errFormat
	}
	cookies, err := http.ParseCookie(string(bytes.TrimSpace(data)))
	if err != nil || len(cookies) == 0 {
		return nil, errFormat
	}
	return cookies, nil
}
