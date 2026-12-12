//go:build linux

package bgjob

import (
	"os"
	"strconv"
	"strings"
)

const startTokenSupported = true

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

	if len(fields) < 20 {
		return "", false
	}
	return fields[19], true
}
