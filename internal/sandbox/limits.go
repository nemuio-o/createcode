package sandbox

import "strconv"

// linuxLimitScript applies the profile limits through the shell's ulimit
// builtin and fails closed: if a limit cannot be applied, the command is not
// executed and the wrapper exits with 125.
const linuxLimitScript = `if [ "${SANDBOX_RLIMIT_AS_KB:-0}" -gt 0 ]; then
  ulimit -v "$SANDBOX_RLIMIT_AS_KB" || { echo "sandbox: failed to apply memory limit" >&2; exit 125; }
fi
if [ "${SANDBOX_RLIMIT_CPU_SEC:-0}" -gt 0 ]; then
  ulimit -t "$SANDBOX_RLIMIT_CPU_SEC" || { echo "sandbox: failed to apply CPU limit" >&2; exit 125; }
fi
unset SANDBOX_RLIMIT_AS_KB SANDBOX_RLIMIT_CPU_SEC
exec "$@"`

// linuxLimitSetup returns the environment variables for the Linux wrapper and
// whether a wrapper is needed. A CPU percentage cannot be expressed as an
// rlimit, so it is only approximated when TimeoutSec is present.
func linuxLimitSetup(profile Profile) ([]string, bool) {
	asKB := 0
	if profile.MaxMemoryMB > 0 {
		asKB = profile.MaxMemoryMB * 1024
	}
	cpuSec := 0
	if profile.MaxCPUPercent > 0 && profile.TimeoutSec > 0 {
		cpuSec = profile.TimeoutSec * profile.MaxCPUPercent / 100
		if cpuSec < 1 {
			cpuSec = 1
		}
	}
	env := make([]string, 0, 2)
	if asKB > 0 {
		env = append(env, "SANDBOX_RLIMIT_AS_KB="+strconv.Itoa(asKB))
	}
	if cpuSec > 0 {
		env = append(env, "SANDBOX_RLIMIT_CPU_SEC="+strconv.Itoa(cpuSec))
	}
	if len(env) == 0 {
		return nil, false
	}
	return env, true
}
