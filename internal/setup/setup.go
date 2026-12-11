package setup

import (
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/devserver"
)

// Step is one environment-setup action: a human name and the shell command to run.
type Step struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

// Detect inspects dir and returns the setup steps needed to prepare the
// environment (dependency installs). It is purely local: no commands run.
func Detect(dir string) []Step {
	if dir == "" {
		dir = "."
	}
	var steps []Step
	if exists(dir, "package.json") {
		steps = append(steps, Step{
			Name:    "install node dependencies",
			Command: devserver.Manager(dir) + " install",
		})
	}
	if exists(dir, "go.mod") {
		steps = append(steps, Step{Name: "download go modules", Command: "go mod download"})
	}
	if exists(dir, "requirements.txt") {
		steps = append(steps, Step{Name: "install python dependencies", Command: "pip install -r requirements.txt"})
	}
	if exists(dir, "Cargo.toml") {
		steps = append(steps, Step{Name: "fetch rust dependencies", Command: "cargo fetch"})
	}
	return steps
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}
