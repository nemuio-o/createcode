//go:build !windows && !darwin && !linux

package config

// platformKEKBackends returns no OS backends on platforms without a supported
// credential store. The caller appends the generic file backend.
func platformKEKBackends(string) []kekBackend { return nil }
