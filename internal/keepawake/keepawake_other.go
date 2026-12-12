//go:build !windows

package keepawake

func osSetAwake(bool) {}
