package config

import (
	"encoding/base64"
	"encoding/json"
	"runtime"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
func isWindows() bool                   { return runtime.GOOS == "windows" }
func b64(s string) string               { return base64.StdEncoding.EncodeToString([]byte(s)) }
