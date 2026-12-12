//go:build darwin && !cgo

package config

func platformKEKBackends(string) []kekBackend { return nil }
