package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	gpuNever    = "never"
	gpuOnDemand = "on-demand"
	gpuAlways   = "always"
	gpuAuto     = "auto"
)

type gpuChoice struct {
	Policy application.WebviewGpuPolicy
	Source string
	Reason string
}

func parseGPUPolicy(value string) (application.WebviewGpuPolicy, bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", gpuAuto:
		return 0, false, nil
	case gpuNever, "off", "false", "0":
		return application.WebviewGpuPolicyNever, true, nil
	case gpuOnDemand, "ondemand":
		return application.WebviewGpuPolicyOnDemand, true, nil
	case gpuAlways, "on", "true", "1":
		return application.WebviewGpuPolicyAlways, true, nil
	}
	return 0, false, fmt.Errorf("unknown webview GPU policy %q (use never, on-demand, always or auto)", value)
}

func resolveGPUPolicy(flagValue, envValue, savedValue string, nvidia bool) (gpuChoice, error) {
	if p, set, err := parseGPUPolicy(flagValue); err != nil {
		return gpuChoice{}, err
	} else if set {
		return gpuChoice{Policy: p, Source: "flag"}, nil
	}
	if p, set, err := parseGPUPolicy(envValue); err == nil && set {
		return gpuChoice{Policy: p, Source: "env"}, nil
	}
	if p, set, err := parseGPUPolicy(savedValue); err == nil && set {
		return gpuChoice{Policy: p, Source: "saved"}, nil
	}
	if nvidia {
		return gpuChoice{Policy: application.WebviewGpuPolicyNever, Source: "auto", Reason: "Nvidia proprietary driver detected"}, nil
	}
	return gpuChoice{Policy: application.WebviewGpuPolicyOnDemand, Source: "auto"}, nil
}

func nvidiaDriverLoaded(stat func(string) (os.FileInfo, error)) bool {
	_, err := stat("/proc/driver/nvidia/version")
	return err == nil
}

type desktopPrefs struct {
	WebviewGPU string `json:"webviewGpu,omitempty"`
}

func desktopPrefsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "CreateCode", "desktop-prefs.json"), nil
}

func loadDesktopPrefs(path string) desktopPrefs {
	var prefs desktopPrefs
	data, err := os.ReadFile(path)
	if err != nil {
		return prefs
	}
	if json.Unmarshal(data, &prefs) != nil {
		return desktopPrefs{}
	}
	return prefs
}

func saveDesktopPrefs(path string, prefs desktopPrefs) error {
	if path == "" {
		return errors.New("no preferences path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".desktop-prefs-*.tmp")
	if err != nil {
		return err
	}

	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func gpuPolicyName(p application.WebviewGpuPolicy) string {
	switch p {
	case application.WebviewGpuPolicyNever:
		return gpuNever
	case application.WebviewGpuPolicyAlways:
		return gpuAlways
	default:
		return gpuOnDemand
	}
}
