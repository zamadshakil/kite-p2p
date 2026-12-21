//go:build aix || android || darwin || dragonfly || freebsd || hurd || illumos || ios || linux || netbsd || openbsd || solaris || zos

package kite

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// openSignal makes opening a peer-controlled entry nonblocking and refuses to
// follow its final path component. awaitSignal validates the opened descriptor
// before reading from it.
func openSignal(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ELOOP) {
		return nil, errInvite
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}
