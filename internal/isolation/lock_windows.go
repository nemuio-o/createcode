//go:build windows

package isolation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/windows"
)

// acquirePlatformIsolateLock coordinates independent CreateCode processes
// that target the same named clone. The mutex is released by Windows if a
// process exits unexpectedly; cancellation is checked while waiting.
func acquirePlatformIsolateLock(ctx context.Context, key string) (func(), error) {
	// Windows mutex ownership is thread-affine. Keep the caller on this thread
	// until Run releases the mutex, otherwise Go could resume it on another
	// thread and leave the named clone locked.
	runtime.LockOSThread()
	lockedThread := true
	defer func() {
		if lockedThread {
			runtime.UnlockOSThread()
		}
	}()
	sum := sha256.Sum256([]byte(key))
	name, err := windows.UTF16PtrFromString(`Local\CreateCode-Isolate-` + hex.EncodeToString(sum[:]))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return nil, fmt.Errorf("isolate: create cross-process lock: %w", err)
	}
	if handle == 0 {
		return nil, errors.New("isolate: create cross-process lock returned an invalid handle")
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = windows.CloseHandle(handle)
			return nil, err
		}
		state, err := windows.WaitForSingleObject(handle, 100)
		if err != nil {
			_ = windows.CloseHandle(handle)
			return nil, fmt.Errorf("isolate: wait for cross-process lock: %w", err)
		}
		switch state {
		case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
			if err := ctx.Err(); err != nil {
				_ = windows.ReleaseMutex(handle)
				_ = windows.CloseHandle(handle)
				lockedThread = false
				runtime.UnlockOSThread()
				return nil, err
			}
			lockedThread = false
			return func() {
				_ = windows.ReleaseMutex(handle)
				_ = windows.CloseHandle(handle)
				runtime.UnlockOSThread()
			}, nil
		case uint32(windows.WAIT_TIMEOUT):
			continue
		default:
			_ = windows.CloseHandle(handle)
			return nil, fmt.Errorf("isolate: unexpected cross-process lock state 0x%x", state)
		}
	}
}
