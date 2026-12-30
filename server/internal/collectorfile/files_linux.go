//go:build linux

package collectorfile

import (
	"bytes"
	"crypto/rand"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const maxBytes = 8192

var platformCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Pin each path component before resolving the next one. O_NOFOLLOW alone
// would only protect the final component of a multi-component pathname.
func openBase(dir string) (int, error) {
	if strings.TrimSpace(dir) == "" {
		return -1, errUnavailable
	}
	flags := unix.O_PATH | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_DIRECTORY
	start := "."
	if strings.HasPrefix(dir, "/") {
		start = "/"
	}
	fd, err := unix.Open(start, flags, 0)
	if err != nil {
		return -1, errUnavailable
	}
	for part := range strings.SplitSeq(dir, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			unix.Close(fd)
			return -1, errUnavailable
		}
		next, err := unix.Openat(fd, part, flags, 0)
		unix.Close(fd)
		if err != nil {
			return -1, errUnavailable
		}
		fd = next
	}
	if !safeDir(fd) {
		unix.Close(fd)
		return -1, errUnavailable
	}
	return fd, nil
}

func safeDir(fd int) bool {
	var st unix.Stat_t
	return unix.Fstat(fd, &st) == nil && st.Mode&0022 == 0 && st.Mode&0111 != 0 &&
		unix.Faccessat(fd, ".", unix.X_OK, unix.AT_EACCESS) == nil
}

// Configured reports whether an existing authorization directory is usable.
// Neither this check nor reading a grant requires a writable mount.
func Configured(dir string) bool {
	fd, err := openBase(dir)
	if err != nil {
		return false
	}
	unix.Close(fd)
	return true
}

func openPlatform(dir, platform string, create bool) (int, error) {
	base, err := openBase(dir)
	if err != nil {
		return -1, errUnavailable
	}
	defer unix.Close(base)
	if create {
		if err := unix.Mkdirat(base, platform, 0700); err != nil && err != unix.EEXIST {
			return -1, errUnavailable
		}
	}
	flags := unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if !create {
		// Readers need only search permission, not a listing of other grants.
		flags |= unix.O_PATH
	}
	fd, err := unix.Openat(base, platform, flags, 0)
	if err != nil {
		return -1, errUnavailable
	}
	if !safeDir(fd) {
		unix.Close(fd)
		return -1, errUnavailable
	}
	return fd, nil
}

func safeFile(st *unix.Stat_t) bool {
	perm := st.Mode & 07777
	// An open file can have zero links after an overlapping atomic install.
	return st.Mode&unix.S_IFMT == unix.S_IFREG && st.Nlink <= 1 && (perm == 0600 || perm == 0640)
}

func readLine(input io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		clear(data)
		return nil, errUnavailable
	}
	if bytes.HasSuffix(data, []byte("\n")) {
		data = bytes.TrimSuffix(data, []byte("\n"))
		data = bytes.TrimSuffix(data, []byte("\r"))
	}
	if len(bytes.TrimSpace(data)) == 0 || bytes.ContainsAny(data, "\x00\r\n\v\f\u0085\u2028\u2029") {
		clear(data)
		return nil, errUnavailable
	}
	return data, nil
}

// Read returns one line without its optional LF or CRLF terminator. The caller
// owns the slice and should clear it after the platform request completes.
func Read(dir, platform string, grantID int64) ([]byte, time.Time, error) {
	if grantID <= 0 || !platformCode.MatchString(platform) {
		return nil, time.Time{}, errUnavailable
	}
	fd, err := openPlatform(dir, platform, false)
	if err != nil {
		return nil, time.Time{}, errUnavailable
	}
	defer unix.Close(fd)
	name := strconv.FormatInt(grantID, 10) + ".session"
	// Reject special files before opening and check the actual descriptor
	// again. Nonblocking mode also protects against a concurrent FIFO swap.
	var st unix.Stat_t
	if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || !safeFile(&st) {
		return nil, time.Time{}, errUnavailable
	}
	raw, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, time.Time{}, errUnavailable
	}
	f := os.NewFile(uintptr(raw), "collector")
	defer f.Close()
	if unix.Fstat(raw, &st) != nil || !safeFile(&st) || st.Size <= 0 || st.Size > maxBytes {
		return nil, time.Time{}, errUnavailable
	}
	data, err := readLine(f)
	if err != nil {
		return nil, time.Time{}, errUnavailable
	}
	return data, time.Unix(st.Mtim.Unix()).UTC(), nil
}

// Install is for the operator CLI. It requires a provisioned base directory,
// creates only the platform directory and never truncates a live grant.
func Install(dir, platform string, grantID int64, input io.Reader) error {
	if input == nil || grantID <= 0 || !platformCode.MatchString(platform) {
		return errUnavailable
	}
	data, err := readLine(input)
	if err != nil {
		return errUnavailable
	}
	defer clear(data)
	fd, err := openPlatform(dir, platform, true)
	if err != nil {
		return errUnavailable
	}
	defer unix.Close(fd)
	name := strconv.FormatInt(grantID, 10) + ".session"
	var st unix.Stat_t
	err = unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err != unix.ENOENT && (err != nil || !safeFile(&st)) {
		return errUnavailable
	}
	tmp := ".install-" + rand.Text()
	raw, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errUnavailable
	}
	defer unix.Unlinkat(fd, tmp, 0)
	f := os.NewFile(uintptr(raw), "collector")
	if f.Chmod(0600) != nil {
		f.Close()
		return errUnavailable
	}
	_, err = f.Write(data)
	if err != nil || f.Sync() != nil {
		f.Close()
		return errUnavailable
	}
	if f.Close() != nil || unix.Renameat(fd, tmp, fd, name) != nil || unix.Fsync(fd) != nil {
		return errUnavailable
	}
	return nil
}
