//go:build !windows

package session

import "time"

var epoch = time.Now()

func TickNS() int64 { return time.Since(epoch).Nanoseconds() }
