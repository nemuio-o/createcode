package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/providerpreset"
)

func TestSaveProviderSetupStoresPresetAndCredential(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(root, "secrets.json"))
	t.Setenv("CREATECODE_DB", filepath.Join(root, "createcode.db"))

	preset, ok := providerpreset.Find("deepseek")
	if !ok {
		t.Fatal("DeepSeek preset missing")
	}
	if err := saveProviderSetup(preset, "synthetic-deepseek-key"); err != nil {
		t.Fatal(err)
	}

	settings, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["base_url"] != preset.BaseURL || settings["model"] != preset.Model {
		t.Fatalf("saved settings = %#v, want preset endpoint and model", settings)
	}
	keys, err := config.KeyPool(preset.KeyName)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "synthetic-deepseek-key" {
		t.Fatalf("saved key pool = %#v, want the synthetic key", keys)
	}
	data, err := os.ReadFile(config.UserConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("provider config was not written")
	}
	if strings.Contains(string(data), "synthetic-deepseek-key") {
		t.Fatal("API key was written into the user config file")
	}
}
