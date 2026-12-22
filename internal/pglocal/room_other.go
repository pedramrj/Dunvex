//go:build !linux

package pglocal

func freeRoom(string) (int64, bool) { return 0, false }
