package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/update"
)

func currentUpdateVersion() string {
	if value := strings.TrimSpace(buildVersion); value != "" && value != "dev" && value != "0.0.0-test" {
		return value
	}
	return buildinfo.Version
}

func displayVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "v") {
		return value
	}
	return "v" + value
}

func updateCmd(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	check := fs.Bool("check", false, "check for an update without installing it")
	force := fs.Bool("force", false, "install even when the release is not newer")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	dir := fs.String("dir", "", "install directory (default: the running executable's directory)")
	manifestURL := fs.String("url", "", "update manifest URL (default: CREATECODE_UPDATE_URL or GitHub Releases)")
	repo := fs.String("repo", update.DefaultRepo, "GitHub repository for release lookup (empty disables GitHub)")
	yes := fs.Bool("yes", false, "do not prompt (the command installs without prompting by default)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	_ = *yes

	current := currentUpdateVersion()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	res, err := update.Check(ctx, update.Options{
		CurrentVersion: current,
		URL:            *manifestURL,
		Repo:           *repo,
		NoCache:        true,
		Timeout:        25 * time.Second,
	})
	if err != nil {
		return err
	}
	if !res.Configured {
		return fmt.Errorf("no update source is configured; set CREATECODE_UPDATE_URL or publish a GitHub release")
	}
	if res.Incomparable && !*force {
		return fmt.Errorf("cannot compare the current version %q with %q; pass --force to install anyway", res.Current, res.Latest)
	}

	type output struct {
		Current         string                 `json:"current"`
		Latest          string                 `json:"latest"`
		UpdateAvailable bool                   `json:"updateAvailable"`
		Installed       bool                   `json:"installed"`
		Dir             string                 `json:"dir,omitempty"`
		Files           []update.InstalledFile `json:"files,omitempty"`
		RestartRequired bool                   `json:"restartRequired,omitempty"`
	}
	payload := output{Current: res.Current, Latest: res.Latest, UpdateAvailable: res.UpdateAvailable}

	if !res.UpdateAvailable && !*force {
		if *asJSON {
			return writeUpdateJSON(payload)
		}
		fmt.Printf("CreateCode is up to date (%s).\n", displayVersion(current))
		return nil
	}
	if *check {
		if *asJSON {
			return writeUpdateJSON(payload)
		}
		fmt.Printf("Update available: %s (current %s).\n", displayVersion(res.Latest), displayVersion(current))
		if res.Manifest != nil && strings.TrimSpace(res.Manifest.Notes) != "" {
			fmt.Println()
			fmt.Println(trimNotes(res.Manifest.Notes))
		}
		fmt.Println()
		fmt.Println("Run `createcode update` to install it.")
		return nil
	}
	if res.Manifest == nil {
		return fmt.Errorf("update manifest is missing")
	}

	result, err := update.Install(ctx, update.InstallOptions{
		Manifest:       *res.Manifest,
		Dir:            *dir,
		CurrentVersion: current,
		Force:          *force,
	})
	if err != nil {
		return err
	}
	payload.Installed = true
	payload.Dir = result.Dir
	payload.Files = result.Files
	payload.RestartRequired = result.RestartRequired
	if *asJSON {
		return writeUpdateJSON(payload)
	}
	fmt.Printf("Updated CreateCode to %s.\n", displayVersion(result.Version))
	fmt.Printf("Installed in %s\n", result.Dir)
	for _, file := range result.Files {
		fmt.Printf("  %s\n", file.Name)
	}
	if result.RestartRequired {
		fmt.Println()
		fmt.Println("Restart CreateCode to use the new version.")
	}
	return nil
}

func writeUpdateJSON(value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func trimNotes(notes string) string {
	notes = strings.TrimSpace(notes)
	runes := []rune(notes)
	if len(runes) > 1200 {
		return string(runes[:1200]) + "…"
	}
	return notes
}
