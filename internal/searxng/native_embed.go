package searxng

import _ "embed"

//go:embed native/run.py
var nativeRunPy []byte

//go:embed native/requirements.lock
var nativeRequirements []byte
