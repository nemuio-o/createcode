//go:build !windows && !linux

package sandbox

import (
	"context"
	"fmt"
	"runtime"
)

func runPlatform(ctx context.Context, profile Profile, argv []string, cwd, _ string) (Result, error) {
	if profile.RequireAppContainer {
		return Result{}, fmt.Errorf("%w: AppContainer is only supported on Windows", ErrUnsupported)
	}
	return Result{}, fmt.Errorf("%w: %s", ErrUnsupported, runtime.GOOS)
}
