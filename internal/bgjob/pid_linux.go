//go:build linux

package bgjob

import (
	"os"
	"strconv"
	"strings"
)

const startTokenSupported = true

// processStartToken returns the kernel start-time tick from /proc/<pid>/stat,
// which distinguishes a live job from a different process that reused its PID.
func processStartToken(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	text := string(data)
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		return "", false
	}
	fields := strings.Fields(text[end+1:])
	// fields[0] is stat field 3 (state); starttime is stat field 22.
	if len(fields) < 20 {
		return "", false
	}
	return fields[19], true
}
