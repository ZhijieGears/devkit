package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ZhijieGears/devkit/go/candidates"
	"github.com/ZhijieGears/devkit/go/internal/comments"
	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

const (
	oasdiff     = "github.com/oasdiff/oasdiff@v1.41.0"
	golangci    = "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0"
	govulncheck = "golang.org/x/vuln/cmd/govulncheck@v1.10.0"
	golicenses  = "github.com/google/go-licenses/v2@v2.0.1"
)

var allowedLicenses = []string{"MIT", "MIT-0", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "Zlib", "CC0-1.0", "PSF-2.0"}

//go:embed golangci.yml
var golangciConfig []byte

//go:embed licenses.txt
var licensesTxt []byte

type failure string

func (f failure) Error() string { return string(f) }

func main() {
	all := flag.Bool("all", false, "run every step")
	since := flag.String("since", "", "run the steps the changes since this commit need (CI: the commit before the push)")
	race := flag.Bool("race", false, "run the tests with the race detector")
	tag := flag.String("tag", "", "a release tag to check against the contract's info.version")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage, in the root of a Gear's or shared library's clone or worktree:\n  gearcheck [-all | -since REV] [-race] [-tag vX.Y.Z]\nby default it runs the steps the changes since the branch left origin/main need")
		flag.PrintDefaults()
	}
	flag.Parse()
	if err := run(*all, *since, *race, *tag); err != nil {
		var f failure
		if errors.As(err, &f) {
			fmt.Printf("::error::%s\n", f)
		} else {
			fmt.Fprintln(os.Stderr, "gearcheck:", err)
		}
		os.Exit(1)
	}
	fmt.Println("\nall checks passed")
}

func step(name string) { fmt.Printf("\n== %s\n", name) }

func sh(dir string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return failure(fmt.Sprintf("%s %s (in %s): %v", name, strings.Join(args, " "), dir, err))
	}
	return nil
}

func out(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(b)), nil
}

func lines(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

func changedFiles(all bool, since string) ([]string, error) {
	if all {
		return nil, nil
	}
	if since == "" {
		_ = exec.Command("git", "fetch", "-q", "origin", "main").Run()
		base, err := out(".", "git", "merge-base", "HEAD", "origin/main")
		if err != nil {
			fmt.Println("no origin/main to compare with: every step runs")
			return nil, nil
		}
		since = base
	}
	if exec.Command("git", "cat-file", "-e", since+"^{commit}").Run() != nil {
		fmt.Printf("%s is not a commit here: every step runs\n", since)
		return nil, nil
	}
	var files []string
	for _, args := range [][]string{
		{"diff", "--name-only", since, "HEAD"},
		{"diff", "--name-only", "HEAD"},
		{"ls-files", "--others", "--exclude-standard"},
	} {
		s, err := out(".", "git", args...)
		if err != nil {
			return nil, err
		}
		files = append(files, lines(s)...)
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func digest(pathspecs ...string) (string, error) {
	s, err := out(".", "git", append([]string{"ls-files", "-co", "--exclude-standard", "--"}, pathspecs...)...)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range lines(s) {
		b, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", p, len(b))
		h.Write(b)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func modules() ([]string, error) {
	s, err := out(".", "git", "ls-files", "go.mod", "*/go.mod")
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, p := range lines(s) {
		dirs = append(dirs, filepath.Dir(p))
	}
	return dirs, nil
}

func run(all bool, since string, race bool, tag string) error {
	if _, err := os.Stat(".git"); err != nil {
		return errors.New("run it in the root of a clone or worktree")
	}
	unlock, err := machinelock.Take(false, "gearcheck: a timed measurement (gearbench) is running; waiting for it", os.Stderr)
	if err != nil {
		return err
	}
	defer unlock()
	mods, err := modules()
	if err != nil {
		return err
	}
	if len(mods) == 0 {
		return errors.New("no go.mod in this repository")
	}
	_, statErr := os.Stat(filepath.Join("contract", "openapi.yaml"))
	hasContract := statErr == nil
	files, err := changedFiles(all, since)
	if err != nil {
		return err
	}
	s := plan(files, hasContract)
	fmt.Printf("contract steps: %v; dependency steps: %v\n", s.contract, s.deps)

	if tag != "" {
		if err := checkTag(tag, hasContract); err != nil {
			return err
		}
	}
	if s.contract {
		if err := contractSteps(); err != nil {
			return err
		}
	}
	if s.deps {
		if err := dependencySteps(mods); err != nil {
			return err
		}
	}
	return everyTime(mods, race)
}

func checkTag(tag string, hasContract bool) error {
	step("release tag matches the contract version")
	if !hasContract {
		return failure("a release tag needs contract/openapi.yaml")
	}
	b, err := os.ReadFile(filepath.Join("contract", "openapi.yaml"))
	if err != nil {
		return err
	}
	var c struct {
		Info struct {
			Version string `yaml:"version"`
		} `yaml:"info"`
	}
	if err := yaml.Load(b, &c); err != nil {
		return fmt.Errorf("contract/openapi.yaml: %w", err)
	}
	if want := "v" + c.Info.Version; want != tag {
		return failure(fmt.Sprintf("tag %s but contract info.version gives %s", tag, want))
	}
	return nil
}

func contractSteps() error {
	step("generated code matches the contract")
	before, err := digest("gen")
	if err != nil {
		return err
	}
	if err := sh(".", "go", "generate", "./gen/..."); err != nil {
		return err
	}
	if after, err := digest("gen"); err != nil {
		return err
	} else if after != before {
		return failure("gen/ was out of date: go generate ./gen/... has rewritten it; commit the result")
	}
	step("no breaking contract change without a new major version (oasdiff)")
	last, err := out(".", "git", "describe", "--tags", "--abbrev=0", "--match", "v*", "HEAD^")
	if err != nil {
		fmt.Println("no earlier release")
		return nil
	}
	old, err := out(".", "git", "show", last+":contract/openapi.yaml")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "contract-*.yaml")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.WriteString(old + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return sh(".", "go", "run", oasdiff, "breaking", f.Name(), filepath.Join("contract", "openapi.yaml"), "--fail-on", "MISSING-VERSION-BUMP")
}

func dependencySteps(mods []string) error {
	step("modules are tidy")
	before, err := digest("*go.mod", "*go.sum")
	if err != nil {
		return err
	}
	for _, m := range mods {
		if err := sh(m, "go", "mod", "tidy"); err != nil {
			return err
		}
		if err := sh(m, "go", "mod", "verify"); err != nil {
			return err
		}
	}
	if after, err := digest("*go.mod", "*go.sum"); err != nil {
		return err
	} else if after != before {
		return failure("modules were not tidy: go mod tidy has rewritten them; commit the result")
	}
	step("known vulnerabilities the code reaches (govulncheck)")
	for _, m := range mods {
		if err := sh(m, "go", "run", govulncheck, "./..."); err != nil {
			return err
		}
	}
	step("licenses of what ships (go-licenses; hand-checked modules in licenses.txt)")
	entries, err := parseLicenses(bytes.NewReader(licensesTxt))
	if err != nil {
		return err
	}
	for _, m := range mods {
		if m == "bench" || strings.HasPrefix(m, "bench/") {
			continue
		}
		skip, err := ignored(entries, allowedLicenses, func(module string) string {
			v, _ := out(m, "go", "list", "-m", "-f", "{{.Version}}", module)
			return v
		})
		if err != nil {
			return failure(err.Error())
		}
		self, err := out(m, "go", "list", "-m")
		if err != nil {
			return err
		}
		args := []string{"run", golicenses, "check", "./...", "--allowed_licenses=" + strings.Join(allowedLicenses, ","), "--ignore", self}
		for _, s := range skip {
			args = append(args, "--ignore", s)
		}
		if err := sh(m, "go", args...); err != nil {
			return err
		}
	}
	return nil
}

func everyTime(mods []string, race bool) error {
	step("lint and format (golangci.yml)")
	cfg, err := os.CreateTemp("", "golangci-*.yml")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(cfg.Name()) }()
	if _, err := cfg.Write(golangciConfig); err != nil {
		_ = cfg.Close()
		return err
	}
	if err := cfg.Close(); err != nil {
		return err
	}
	lint := []string{"go", "run", golangci}
	want := strings.TrimPrefix(golangci[strings.LastIndex(golangci, "@")+1:], "v")
	if v, err := out(".", "golangci-lint", "version"); err == nil && strings.Contains(v, "version "+want+" ") {
		lint = []string{"golangci-lint"}
	}
	for _, m := range mods {
		if err := sh(m, lint[0], append(lint[1:], "run", "-c", cfg.Name(), "./...")...); err != nil {
			return err
		}
	}
	step("comments name their source (commentcheck)")
	bad, err := comments.Check([]string{"."}, os.Stdout)
	if err != nil {
		return err
	}
	if bad > 0 {
		return failure(fmt.Sprintf("%d comments name no source", bad))
	}
	step("candidates.yaml is well formed (launchpad checks the function names against its catalog)")
	if _, errs := candidates.Read(".", nil); len(errs) > 0 {
		for _, e := range errs {
			fmt.Println(e)
		}
		return failure(fmt.Sprintf("%d problems in candidates.yaml", len(errs)))
	}
	step("tests")
	args := []string{"test", "-count=1"}
	if race {
		args = append(args, "-race")
	}
	for _, m := range mods {
		if err := sh(m, "go", append(args, "./...")...); err != nil {
			return err
		}
	}
	return nil
}
