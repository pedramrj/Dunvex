//go:build !linux

package selfupdate

func diskOf(string) (string, int64, bool) { return "", 0, false }
