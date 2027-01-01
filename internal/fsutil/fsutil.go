package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
)

// RandomTempName generates a hidden temporary filename inside the same directory.
func RandomTempName(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate temp filename: %w", err)
	}
	return fmt.Sprintf(".%s-%s.tmp", prefix, hex.EncodeToString(b[:])), nil
}

// WriteFileAtomicInRoot writes data to a temporary file inside root, syncs it,
// closes it, and renames it over targetName (retrying on Windows lock errors).
// On failure, the temporary file is removed so no partial file is left behind.
func WriteFileAtomicInRoot(root *os.Root, targetName string, data []byte, perm os.FileMode) error {
	tmpName, err := RandomTempName("icai-write")
	if err != nil {
		return err
	}

	f, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpName)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}

	if err := RenameInRoot(root, tmpName, targetName); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteFileAtomic writes data atomically into dir/name using os.Root confinement.
func WriteFileAtomic(dir, name string, data []byte, perm os.FileMode) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open root %s: %w", dir, err)
	}
	defer root.Close()
	return WriteFileAtomicInRoot(root, name, data, perm)
}
