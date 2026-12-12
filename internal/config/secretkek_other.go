//go:build !windows && !darwin && !linux

package config

func platformKEKBackends(string) []kekBackend { return nil }
