//go:build windows

package fsutil

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

const (
	errAccessDenied     syscall.Errno = 5
	errSharingViolation syscall.Errno = 32
	errLockViolation    syscall.Errno = 33
)

func isTransientLockError(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	return errno == errAccessDenied || errno == errSharingViolation || errno == errLockViolation
}

// RenameInRoot renames oldname over newname within root, retrying briefly on
// transient Windows sharing/access violations (e.g. while a viewer has the file open).
func RenameInRoot(root *os.Root, oldname, newname string) error {
	delays := []time.Duration{
		25 * time.Millisecond,
		50 * time.Millisecond,
		75 * time.Millisecond,
		100 * time.Millisecond,
		150 * time.Millisecond,
		200 * time.Millisecond,
		250 * time.Millisecond,
		300 * time.Millisecond,
		400 * time.Millisecond,
	}

	var lastErr error
	for attempt := 0; attempt <= len(delays); attempt++ {
		lastErr = root.Rename(oldname, newname)
		if lastErr == nil {
			return nil
		}
		if !isTransientLockError(lastErr) || attempt == len(delays) {
			break
		}
		time.Sleep(delays[attempt])
	}
	if isTransientLockError(lastErr) {
		return fmt.Errorf("file is in use or locked on Windows (close any other viewer and retry): %w", lastErr)
	}
	return lastErr
}
