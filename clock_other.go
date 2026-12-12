//go:build !windows

package main

import "time"

func tickNS() int64 { return time.Since(epoch).Nanoseconds() }
