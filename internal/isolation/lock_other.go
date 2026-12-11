//go:build !windows

package isolation

import "context"

// Run rejects non-Windows hosts before an OS-level lock is needed.
func acquirePlatformIsolateLock(context.Context, string) (func(), error) {
	return func() {}, nil
}
