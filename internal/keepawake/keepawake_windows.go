//go:build windows

package keepawake

import (
	"runtime"
	"sync"

	"golang.org/x/sys/windows"
)

const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

var procSetThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

var (
	awakeCh   = make(chan bool, 8)
	awakeOnce sync.Once
)

func osSetAwake(active bool) {
	awakeOnce.Do(func() {
		go func() {
			runtime.LockOSThread()
			for on := range awakeCh {
				flags := uintptr(esContinuous)
				if on {
					flags |= esSystemRequired
				}
				_, _, _ = procSetThreadExecutionState.Call(flags)
			}
		}()
	})
	awakeCh <- active
}
