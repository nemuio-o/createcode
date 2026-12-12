//go:build !windows

package isolation

import "context"

func acquirePlatformIsolateLock(context.Context, string) (func(), error) {
	return func() {}, nil
}
