package session

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var qpc = kernel.NewProc("QueryPerformanceCounter")
var frequency = readCounter(kernel.NewProc("QueryPerformanceFrequency"))

func readCounter(p *windows.LazyProc) int64 {
	var v int64
	ok, _, e := p.Call(uintptr(unsafe.Pointer(&v)))
	if ok == 0 {
		panic(e)
	}
	return v
}
func TickNS() int64 {
	v := readCounter(qpc)
	return (v/frequency)*1e9 + (v%frequency)*1e9/frequency
}
