//go:build !windows

package keepawake

// osSetAwake is a no-op outside Windows; only the reference count is kept.
func osSetAwake(bool) {}
