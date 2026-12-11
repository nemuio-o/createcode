//go:build !windows

package config

func dpapiProtect(data []byte) ([]byte, error) {
	return append([]byte(nil), data...), nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	return append([]byte(nil), data...), nil
}
