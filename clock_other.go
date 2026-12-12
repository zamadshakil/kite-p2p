//go:build !windows

package kite

import "time"

func tickNS() int64 { return time.Since(epoch).Nanoseconds() }
