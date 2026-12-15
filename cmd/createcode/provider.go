package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/providerpreset"
)

func providerCmd(args []string) error {
	if len(args) == 0 || args[0] != "setup" || len(args) > 2 {
		return errors.New("usage: createcode provider setup [PROVIDER]")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("provider setup needs an interactive terminal so the API key can be entered without echo; run `createcode provider setup` in a terminal")
	}

	preset, err := chooseProvider(args[1:])
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "This will set the user-level endpoint and model to the %s preset; project or environment overrides still take precedence.\n", preset.Name)
	fmt.Fprintln(os.Stderr, "After saving, CreateCode will request the effective provider's model list once; no prompt will be sent. Press Ctrl+C to cancel before entering the key.")
	fmt.Fprintf(os.Stderr, "API key for %s (input hidden): ", preset.Name)
	keyBytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return fmt.Errorf("read API key: %w", err)
	}
	key := strings.TrimSpace(string(keyBytes))
	clear(keyBytes)
	if key == "" || len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		return errors.New("API key must be a non-empty single line no longer than 8 KiB")
	}

	if err := saveProviderSetup(preset, key); err != nil {
		return err
	}

	fmt.Printf("Saved provider preset: %s (%s)\n", preset.Name, preset.ModelName)
	fmt.Printf("API key saved as %s (%s).\n", preset.KeyName, config.MaskSecret(key))
	if checkProviderModelList(preset) {
		fmt.Println("Next: run `createcode chat` to start a conversation.")
	} else {
		fmt.Fprintln(os.Stderr, "The key is saved, but active configuration overrides prevent CreateCode from using it. Review the project/profile/environment provider settings before starting chat.")
	}
	return nil
}

func checkProviderModelList(preset providerpreset.Preset) bool {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Connection check not run: cannot read current directory: %v\n", err)
		return false
	}
	cfg := config.ResolveFor(cwd)
	if cfg.APIKey == "" {
		fmt.Fprintln(os.Stderr, "The key was saved, but project/profile/environment overrides leave the active configuration without a key; model-list check not run.")
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ids, err := model.FetchIDsForModel(ctx, cfg.BaseURL, cfg.APIKey, cfg.Model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "The key was saved, but the provider model-list check failed: %v. No prompt was sent.\n", err)
		return true
	}
	available := false
	for _, id := range ids {
		if id == cfg.Model {
			available = true
			break
		}
	}
	if available {
		fmt.Fprintf(os.Stdout, "Provider model list reachable (%d models); configured model %q is listed. Tool use was not tested.\n", len(ids), cfg.Model)
		return true
	}
	fmt.Fprintf(os.Stderr, "Provider model list reachable (%d models), but configured model %q is not listed. Run `createcode models` to inspect available IDs; tool use was not tested.\n", len(ids), cfg.Model)
	if cfg.Model != preset.Model {
		fmt.Fprintf(os.Stderr, "The active model differs from the selected %s preset because a higher-priority setting overrides it.\n", preset.Name)
	}
	return true
}

func saveProviderSetup(preset providerpreset.Preset, key string) error {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		return errors.New("API key must be a non-empty single line no longer than 8 KiB")
	}
	previous, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		return fmt.Errorf("read provider settings: %w", err)
	}
	baseURL, modelID := preset.BaseURL, preset.Model
	updatedETag, err := config.UpdateEditableUserSettingsIfMatch(etag, map[string]*string{
		"base_url": &baseURL,
		"model":    &modelID,
	})
	if err != nil {
		return fmt.Errorf("save provider defaults: %w", err)
	}
	if _, err := config.ReplaceSecretKey(preset.KeyName, key); err != nil {
		rollback := make(map[string]*string, 2)
		for _, field := range []string{"base_url", "model"} {
			if value, exists := previous[field]; exists {
				copyValue := value
				rollback[field] = &copyValue
			} else {
				rollback[field] = nil
			}
		}
		if _, rollbackErr := config.UpdateEditableUserSettingsIfMatch(updatedETag, rollback); rollbackErr != nil {
			return fmt.Errorf("save API key: %v; provider defaults could not be rolled back: %w", err, rollbackErr)
		}
		return fmt.Errorf("save API key; provider defaults were rolled back: %w", err)
	}
	return nil
}

func providerSetupCanPrompt() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func chooseProvider(args []string) (providerpreset.Preset, error) {
	items := providerpreset.WithDefaultModel()
	if len(args) == 1 {
		if preset, ok := providerpreset.Find(strings.TrimSpace(args[0])); ok && preset.Model != "" {
			return preset, nil
		}
		return providerpreset.Preset{}, fmt.Errorf("unknown provider %q; choose one of: %s", args[0], providerIDs(items))
	}

	fmt.Fprintln(os.Stdout, "Choose a provider:")
	fmt.Fprintln(os.Stdout, "Selecting one sets the user-level endpoint and default model; project/environment overrides remain higher priority.")
	for i, item := range items {
		fmt.Fprintf(os.Stdout, "  %d) %s — %s\n", i+1, item.Name, item.ModelName)
		if item.KeyURL != "" {
			fmt.Fprintf(os.Stdout, "     API key: %s\n", item.KeyURL)
		}
	}
	fmt.Fprint(os.Stdout, "Selection: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return providerpreset.Preset{}, fmt.Errorf("read provider selection: %w", err)
	}
	selection, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || selection < 1 || selection > len(items) {
		return providerpreset.Preset{}, errors.New("enter one of the listed provider numbers")
	}
	return items[selection-1], nil
}

func providerIDs(items []providerpreset.Preset) string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return strings.Join(ids, ", ")
}
