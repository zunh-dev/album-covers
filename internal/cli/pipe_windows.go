//go:build windows

package cli

import (
	"errors"
	"syscall"
)

func isBrokenPipe(err error) bool {
	const (
		errBrokenPipe = syscall.Errno(109) // ERROR_BROKEN_PIPE
		errNoData     = syscall.Errno(232) // ERROR_NO_DATA ("The pipe is being closed.")
	)
	return errors.Is(err, errBrokenPipe) || errors.Is(err, errNoData)
}
