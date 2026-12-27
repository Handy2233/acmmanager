//go:build !linux

package collectorfile

import (
	"io"
	"time"
)

// File-backed authorization is disabled where the required Linux descriptor
// semantics are unavailable. Unrelated services can still be built and run.
func Configured(string) bool                                { return false }
func Read(string, string, int64) ([]byte, time.Time, error) { return nil, time.Time{}, errUnavailable }
func Install(string, string, int64, io.Reader) error        { return errUnavailable }
