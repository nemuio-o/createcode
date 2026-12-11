//go:build !windows

package main

import "os"

func replaceDraft(source, target string) error {
	return os.Rename(source, target)
}
