//go:build !windows

package main

func newNativeDraftStore() (*draftStore, error) {
	return nil, errDraftStorageUnavailable
}
