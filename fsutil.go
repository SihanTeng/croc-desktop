package main

import (
	"os"
	"path/filepath"
)

// writeFileAtomic replaces path with data so a crash or a full disk never
// leaves a truncated file behind: the data goes to a temp file in the same
// directory, which is synced and then renamed over the original.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, perm); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// quarantineCorrupt moves an unreadable data file aside so it is not
// overwritten by defaults, keeping it for the user to recover by hand.
func quarantineCorrupt(path string) (string, error) {
	backup := path + ".corrupt"
	if err := os.Rename(path, backup); err != nil {
		return "", err
	}
	return backup, nil
}
