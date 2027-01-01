//go:build !windows

package fsutil

import "os"

// RenameInRoot atomically renames oldname to newname within root.
func RenameInRoot(root *os.Root, oldname, newname string) error {
	return root.Rename(oldname, newname)
}
