//go:build !unix

// Package restart starts this program again in its own process.
package restart

import "errors"

// Here starts the program again in the same process, which this system cannot do.
func Here() error {
	return errors.New("this system cannot start a program again in its own process")
}
