//go:build !windows && !linux

package bgjob

const startTokenSupported = false

func processStartToken(int) (string, bool) { return "", false }
