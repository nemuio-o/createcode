//go:build darwin && !cgo

package config

// platformKEKBackends returns no OS backends when cgo is disabled.
// github.com/keybase/go-keychain links the Security framework through cgo, so
// it cannot be used in a pure-Go build. The caller appends the generic file
// backend, which still keeps the master key out of secrets.json.
func platformKEKBackends(string) []kekBackend { return nil }
