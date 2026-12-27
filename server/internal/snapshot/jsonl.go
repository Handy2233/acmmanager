// Package snapshot defines the versioned JSON Lines format for replaying
// individual standings. Unknown fields survive a round trip through a filter.
package snapshot

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

type Record map[string]any

func (r Record) Text(key string) string {
	s, _ := r[key].(string)
	return s
}

var (
	platformCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	keyPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

func ValidAccount(platform, uid string) bool {
	return platformCode.MatchString(platform) && keyPattern.MatchString(uid)
}

func ValidCode(code string) bool { return keyPattern.MatchString(code) }

func Read(src io.Reader, visit func(Record) error) error {
	scan := bufio.NewScanner(src)
	scan.Buffer(make([]byte, 4096), 1024*1024)
	for n := 1; scan.Scan(); n++ {
		var r Record
		dec := json.NewDecoder(bytes.NewReader(scan.Bytes()))
		dec.UseNumber()
		if err := dec.Decode(&r); err != nil || dec.Decode(new(any)) != io.EOF {
			return fmt.Errorf("line %d: expected exactly one JSON object", n)
		}
		if err := r.validate(); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		if err := visit(r); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
	}
	return scan.Err()
}

func (r Record) validate() error {
	if r["v"] != json.Number("1") || !ValidAccount(r.Text("platform"), r.Text("uid")) {
		return errors.New("invalid snapshot version or account")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.Text("at")); err != nil {
		return errors.New("invalid observation time")
	}
	if r.Text("kind") != "standing" {
		return errors.New("unknown record type")
	}
	if !ValidCode(r.Text("contest")) {
		return errors.New("missing contest ID")
	}
	for _, k := range []string{"rank", "solved", "score", "penalty"} {
		if r[k] != nil && r.Text(k) == "" {
			return fmt.Errorf("expected %s as nonempty string or null", k)
		}
	}
	return nil
}
