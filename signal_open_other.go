//go:build !unix

package kite

import "os"

func openSignal(path string) (*os.File, error) {
	return os.Open(path)
}
