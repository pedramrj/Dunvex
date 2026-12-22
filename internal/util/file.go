package util

import (
	"os"
	"path/filepath"
)

// ReplaceFile writes a file whole or not at all, also when the power goes.
func ReplaceFile(p string, b []byte) error {
	part := p + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(part, p)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	Flush(filepath.Dir(p)) // its name too
	return nil
}
