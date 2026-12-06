package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

// gremlins mutates the code and runs the tests per mutant (launchpad docs/platform/gears.md section 2.4). Chosen
// over go-mutesting and a mutator of our own: kb知识库 11.08.09 makes it Go's default; v0.7.0 (2026-12-01) is
// maintained, where go-mutesting's original stopped and its fork has no release; it has what the check needs
// (--coverpkg so the root package's case tests cover ops/, --integration to run them per mutant, --exclude-files,
// JSON output). A run's cost is a go test per mutant whichever tool makes the mutant, so a mutator of our own would
// add code to keep without making it cheaper. Measured on taxcalc's ops/ (1205 lines, Go 1.27.4, 2 workers): 280
// mutants in 177 s, 229 MB at most.
const gremlins = "github.com/go-gremlins/gremlins/cmd/gremlins@v0.7.0"

// mutationTargets is the Gear's own ops/ code to mutate: every non-test Go file under ops/ when changed is nil
// (-all), else those of them among the changed files.
func mutationTargets(changed, tracked []string) []string {
	var out []string
	for _, f := range tracked {
		if strings.HasPrefix(f, "ops/") && strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") &&
			(changed == nil || slices.Contains(changed, f)) {
			out = append(out, f)
		}
	}
	return out
}

// mutationExclusion is the gremlins --exclude-files pattern for every tracked file but the targets.
func mutationExclusion(targets, tracked []string) string {
	var others []string
	for _, f := range tracked {
		if !slices.Contains(targets, f) {
			others = append(others, regexp.QuoteMeta(f))
		}
	}
	if len(others) == 0 {
		return "^$"
	}
	return "^(?:" + strings.Join(others, "|") + ")$"
}

// survivors reads gremlins' JSON output: the mutants the tests let live, and those no test reaches.
func survivors(r io.Reader) (lived, uncovered []string, err error) {
	var res struct {
		Files []struct {
			Name      string `json:"file_name"`
			Mutations []struct {
				Type, Status string
				Line, Column int
			} `json:"mutations"`
		} `json:"files"`
	}
	if err := json.NewDecoder(r).Decode(&res); err != nil {
		return nil, nil, fmt.Errorf("gremlins output: %w", err)
	}
	for _, f := range res.Files {
		for _, m := range f.Mutations {
			at := fmt.Sprintf("%s:%d:%d %s", f.Name, m.Line, m.Column, m.Type)
			switch m.Status {
			case "LIVED":
				lived = append(lived, at)
			case "NOT COVERED":
				uncovered = append(uncovered, at)
			}
		}
	}
	return lived, uncovered, nil
}

// mutate is gearcheck -mutate: the mutation check of the own ops/ files changed since the last check (-since, by
// default since the branch left origin/main; -all for every one), run by hand before a release, not in CI.
func mutate(all bool, since string, wait time.Duration) error {
	if _, err := os.Stat(".git"); err != nil {
		return errors.New("run it in the root of a clone or worktree")
	}
	unlock, err := machinelock.Take(false, "gearcheck -mutate", "", wait, os.Stderr)
	if err != nil {
		return err
	}
	defer unlock()
	changed, err := changedFiles(all, since)
	if err != nil {
		return err
	}
	s, err := out(".", "git", "ls-files", "--", "*.go")
	if err != nil {
		return err
	}
	tracked := lines(s)
	targets := mutationTargets(changed, tracked)
	head, err := out(".", "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		fmt.Printf("no own ops/ file to mutate; checked at %s\n", head)
		return nil
	}
	fmt.Printf("mutating %s\n", strings.Join(targets, ", "))
	dir, err := os.MkdirTemp("", "gearcheck-mutate")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	result := filepath.Join(dir, "result.json")
	if err := sh(".", "go", "run", gremlins, "unleash", "--integration", "--coverpkg", "./ops/...", "--invert-logical",
		"--exclude-files", mutationExclusion(targets, tracked), "--output", result, "."); err != nil {
		return err
	}
	f, err := os.Open(result) //nolint:gosec // the file gremlins just wrote in our temporary directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	lived, uncovered, err := survivors(f)
	if err != nil {
		return err
	}
	for _, l := range lived {
		fmt.Println("lived:", l)
	}
	for _, u := range uncovered {
		fmt.Println("not covered:", u)
	}
	fmt.Printf("checked at %s: next time gearcheck -mutate -since %s\n", head, head)
	if n := len(lived) + len(uncovered); n > 0 {
		return failure(fmt.Sprintf("%d mutants survive: add a case that kills each, or say in the code why it equals the original", n))
	}
	return nil
}
