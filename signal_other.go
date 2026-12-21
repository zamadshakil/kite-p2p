//go:build !aix && !android && !darwin && !dragonfly && !freebsd && !hurd && !illumos && !ios && !linux && !netbsd && !openbsd && !solaris && !windows && !zos

package kite

import "os"

// Non-Unix platforms without Windows reparse points retain ordinary file
// opening; awaitSignal still validates the opened descriptor before reading.
func openSignal(path string) (*os.File, error) {
	return os.Open(path)
}
