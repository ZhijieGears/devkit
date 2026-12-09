package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const fragmentCmd = gearkitModule + "/cmd/fragment"

// A Gear's contract is contract/openapi.yaml (launchpad docs/platform/gears.md section 2.1) plus the gearkit
// fragments it references, each a copy of the one in the gearkit version that go.mod requires (gearkit go/v0.6.0
// README, section 契约片段). That version's cmd/fragment, run in the Gear's module, writes the expected copies.
func fragments() error {
	entries, err := os.ReadDir("contract")
	if err != nil {
		return err
	}
	var names []string
	var problems []string
	for _, e := range entries {
		switch name := e.Name(); {
		case name == "openapi.yaml":
		case e.IsDir() || !strings.HasSuffix(name, ".yaml"):
			problems = append(problems, fmt.Sprintf("contract/%s: contract/ holds openapi.yaml and gearkit's contract fragments (<name>.yaml) only", name))
		default:
			names = append(names, strings.TrimSuffix(name, ".yaml"))
		}
	}
	if len(names) > 0 {
		problems = append(problems, staleFragments(names)...)
	}
	if len(problems) > 0 {
		return failure(strings.Join(problems, "\n"))
	}
	return nil
}

func staleFragments(names []string) []string {
	version, err := out(".", "go", "list", "-m", "-f", "{{.Version}}", gearkitModule)
	if err != nil {
		return []string{fmt.Sprintf("contract/ has %s besides openapi.yaml, but the module does not require %s, whose fragments they must be: %v", strings.Join(names, ".yaml, ")+".yaml", gearkitModule, err)}
	}
	dir, err := os.MkdirTemp("", "fragments-*")
	if err != nil {
		return []string{err.Error()}
	}
	defer func() { _ = os.RemoveAll(dir) }()
	refresh := fmt.Sprintf("refresh it with go generate ./gen/... (gen/generate.go runs go run %s ../contract <fragment>, gearkit README \"契约片段\") and commit it", fragmentCmd)
	var problems []string
	for _, name := range names {
		path := "contract/" + name + ".yaml"
		cmd := exec.Command("go", "run", fragmentCmd, dir, name) //nolint:gosec // runs gearkit's fragment command at the version the Gear requires, as designed
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			problems = append(problems, fmt.Sprintf("%s is no contract fragment of %s %s (contract/ holds openapi.yaml and gearkit's fragments only): %v: %s", path, gearkitModule, version, err, strings.TrimSpace(stderr.String())))
			continue
		}
		want, err := os.ReadFile(filepath.Join(dir, name+".yaml")) //nolint:gosec // the copy cmd/fragment just wrote
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		have, err := os.ReadFile(path) //nolint:gosec // the Gear's own contract directory
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if !bytes.Equal(have, want) {
			problems = append(problems, fmt.Sprintf("%s differs from the %s fragment of %s %s that go.mod requires: %s", path, name, gearkitModule, version, refresh))
		}
	}
	return problems
}
