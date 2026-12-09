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
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/ZhijieGears/devkit/go/candidates"
	"github.com/ZhijieGears/devkit/go/internal/benchlist"
	"github.com/ZhijieGears/devkit/go/internal/comments"
	"github.com/ZhijieGears/devkit/go/internal/gearroot"
	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

const (
	oasdiff     = "github.com/oasdiff/oasdiff@v1.41.0"
	golangci    = "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0"
	govulncheck = "golang.org/x/vuln/cmd/govulncheck@v1.10.0"
	golicenses  = "github.com/google/go-licenses/v2@v2.0.1"
)

var allowedLicenses = []string{"MIT", "MIT-0", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "Zlib", "CC0-1.0", "PSF-2.0", "Unlicense"}

//go:embed golangci.yml
var golangciConfig []byte

//go:embed licenses.txt
var licensesTxt []byte

//go:embed init-allocations.txt
var initAllocationsShared []byte

type failure string

func (f failure) Error() string { return string(f) }

func main() {
	all := flag.Bool("all", false, "run every step")
	since := flag.String("since", "", "run the steps the changes since this commit need (CI: the commit before the push)")
	race := flag.Bool("race", false, "run the tests with the race detector")
	tag := flag.String("tag", "", "a release tag to check against the contract's info.version")
	mutateFlag := flag.Bool("mutate", false, "only the mutation check (by hand, not in CI) of the own ops/ files changed since -since (default: since the branch left origin/main; -all: every one)")
	wait := flag.Duration("wait", 0, "most time to wait for a running measurement (gearbench) to finish, e.g. 15m; 0: no bound. Past it gearcheck exits with status 3")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage, anywhere in a Gear's or shared library's clone or worktree:\n  gearcheck [-all | -since REV] [-race] [-tag vX.Y.Z] [-wait DURATION]\n  gearcheck -mutate [-all | -since REV] [-wait DURATION]\nby default it runs the steps the changes since the branch left origin/main need")
		flag.PrintDefaults()
	}
	flag.Parse()
	if err := gearroot.Enter("gear.yaml", ".git"); err != nil {
		fmt.Fprintln(os.Stderr, "gearcheck: run it inside a Gear's or shared library's clone or worktree:", err)
		os.Exit(1)
	}
	if *mutateFlag {
		if err := mutate(*all, *since, *wait); err != nil {
			fmt.Fprintln(os.Stderr, "gearcheck:", err)
			os.Exit(exitStatus(err))
		}
		return
	}
	failed, err := run(*all, *since, *race, *tag, *wait)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gearcheck:", err)
		os.Exit(exitStatus(err))
	}
	if len(failed) > 0 {
		fmt.Printf("\n%d checks failed:\n  %s\n", len(failed), strings.Join(failed, "\n  "))
		os.Exit(1)
	}
	fmt.Println("\nall checks passed")
}

func exitStatus(err error) int {
	if errors.Is(err, machinelock.ErrWaited) {
		return 3
	}
	return 1
}

type checks struct {
	failed []string
}

func (c *checks) run(name string, f func() error) {
	step(name)
	err := f()
	if err == nil {
		return
	}
	var fl failure
	for _, e := range unjoin(err) {
		if errors.As(e, &fl) {
			fmt.Printf("::error::%s\n", fl)
		} else {
			fmt.Printf("::error::%s: %v\n", name, e)
		}
	}
	c.failed = append(c.failed, name)
}

func unjoin(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

func step(name string) { fmt.Printf("\n== %s\n", name) }

func sh(dir string, name string, args ...string) error {
	cmd := exec.Command(name, args...) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return failure(fmt.Sprintf("%s %s (in %s): %v", name, strings.Join(args, " "), dir, err))
	}
	return nil
}

func out(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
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
	if exec.Command("git", "cat-file", "-e", since+"^{commit}").Run() != nil { //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
		fmt.Printf("%s is not a commit here: every step runs\n", since)
		return nil, nil
	}
	files := []string{}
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
		b, err := os.ReadFile(p) //nolint:gosec // reads the files of the repository it is run in, as designed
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

func run(all bool, since string, race bool, tag string, wait time.Duration) ([]string, error) {
	unlock, err := machinelock.Take(false, "gearcheck", "", wait, os.Stderr)
	if err != nil {
		return nil, err
	}
	defer unlock()
	mods, err := modules()
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 {
		return nil, errors.New("no go.mod in this repository")
	}
	_, statErr := os.Stat(filepath.Join("contract", "openapi.yaml"))
	hasContract := statErr == nil
	files, err := changedFiles(all, since)
	if err != nil {
		return nil, err
	}
	s := plan(files, hasContract)
	fmt.Printf("contract steps: %v; dependency steps: %v; bench steps: %v\n", s.contract, s.deps, s.bench)

	var c checks
	if tag != "" {
		c.run("release tag matches the contract version", func() error { return checkTag(tag, hasContract) })
	}
	if s.contract {
		c.run("contract fragments are those of the gearkit version go.mod requires", fragments)
		c.run("generated code matches the contract", generated)
		c.run("no breaking contract change without a new major version (oasdiff)", breaking)
	}
	if s.deps {
		c.run("modules are tidy", func() error { return tidy(mods) })
		c.run("known vulnerabilities the code reaches (govulncheck)", func() error { return vulnerabilities(mods) })
		c.run("licenses of what ships (go-licenses; hand-checked modules in licenses.txt)", func() error { return licenses(mods) })
	}
	if hasContract {
		c.run("JSON property and parameter names in the contract are snake_case", contractNameStep)
		c.run("New, Open, Handler and Manifest have the template's shapes", goAPIStep)
	}
	tags, err := declaredBuildTags()
	if err != nil {
		return nil, err
	}
	c.run("build tags in the code are those gear.yaml build_tags declares", buildTagStep(tags))
	c.run("lint and format (golangci.yml)", func() error { return lint(mods, "") })
	c.run("comments name their source (commentcheck)", commentSources)
	c.run("candidates.yaml is well formed and its decided parts complete (launchpad checks the function names against its catalog)", candidatesFile)
	if s.bench && benchlist.Exists(".") {
		c.run("every candidate bench/list prints and bench/native.yaml lists is in candidates.yaml under the same part and name", candidateNames)
	}
	if cmds, _ := filepath.Glob(filepath.Join("cmd", "gear-*")); len(cmds) > 0 {
		c.run("what packages allocate at init (GODEBUG=inittrace=1; exemptions in init-allocations.txt)", initAllocations)
	}
	tested := mods
	if !s.bench {
		tested = slices.DeleteFunc(slices.Clone(mods), isBench)
	}
	c.run("tests", func() error { return tests(tested, race, "") })
	for _, tag := range tags {
		c.run("lint with build tag "+tag, func() error { return lint(mods, tag) })
		c.run("tests with build tag "+tag, func() error { return tests(tested, race, tag) })
	}
	return c.failed, nil
}

func checkTag(tag string, hasContract bool) error {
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

func generated() error {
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
	return nil
}

func breaking() error {
	last, err := out(".", "git", "describe", "--tags", "--abbrev=0", "--match", "v*", "HEAD^")
	if err != nil {
		fmt.Println("no earlier release")
		return nil
	}
	old, err := os.MkdirTemp("", "contract-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(old) }()
	if err := checkout(last, "contract", old); err != nil {
		return err
	}
	return sh(".", "go", "run", oasdiff, "breaking", filepath.Join(old, "openapi.yaml"), filepath.Join("contract", "openapi.yaml"), "--fail-on", "MISSING-VERSION-BUMP")
}

// oasdiff v1.41.0 resolves a relative $ref against the directory of the file it reads, so the old contract needs
// its fragments of the same release next to it (gearkit go/v0.6.0 README, section 契约片段).
func checkout(rev, dir, to string) error {
	s, err := out(".", "git", "ls-tree", "-r", "--name-only", "--full-tree", rev, "--", dir)
	if err != nil {
		return err
	}
	for _, p := range lines(s) {
		b, err := exec.Command("git", "show", rev+":"+p).Output() //nolint:gosec // reads the repository it is run in, as designed
		if err != nil {
			return fmt.Errorf("git show %s:%s: %w", rev, p, err)
		}
		rel, err := filepath.Rel(dir, filepath.FromSlash(p))
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func tidy(mods []string) error {
	before, err := digest("*go.mod", "*go.sum")
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range mods {
		errs = append(errs, sh(m, "go", "mod", "tidy"), sh(m, "go", "mod", "verify"))
	}
	if after, err := digest("*go.mod", "*go.sum"); err != nil {
		errs = append(errs, err)
	} else if after != before {
		errs = append(errs, failure("modules were not tidy: go mod tidy has rewritten them; commit the result"))
	}
	return errors.Join(errs...)
}

func vulnerabilities(mods []string) error {
	var errs []error
	for _, m := range mods {
		errs = append(errs, sh(m, "go", "run", govulncheck, "./..."))
	}
	return errors.Join(errs...)
}

func licenses(mods []string) error {
	entries, err := parseLicenses(bytes.NewReader(licensesTxt))
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range mods {
		if isBench(m) {
			continue
		}
		skip, err := ignored(entries, allowedLicenses, func(module string) string {
			v, _ := out(m, "go", "list", "-m", "-f", "{{.Version}}", module)
			return v
		})
		if err != nil {
			errs = append(errs, failure(err.Error()))
			continue
		}
		self, err := out(m, "go", "list", "-m")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		args := []string{"run", golicenses, "check", "./...", "--allowed_licenses=" + strings.Join(allowedLicenses, ","), "--ignore", self}
		for _, s := range skip {
			args = append(args, "--ignore", s)
		}
		errs = append(errs, sh(m, "go", args...))
	}
	return errors.Join(errs...)
}

func lint(mods []string, tag string) error {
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
	var errs []error
	for _, m := range mods {
		errs = append(errs, sh(m, lint[0], append(lint[1:], lintArgs(cfg.Name(), tag)...)...))
	}
	return errors.Join(errs...)
}

func lintArgs(config, tag string) []string {
	args := []string{"run", "-c", config}
	if tag != "" {
		args = append(args, "--build-tags", tag)
	}
	return append(args, "./...")
}

func commentSources() error {
	bad, err := comments.Check([]string{"."}, os.Stdout)
	if err != nil {
		return err
	}
	if bad > 0 {
		return failure(fmt.Sprintf("%d comments name no source", bad))
	}
	return nil
}

func candidatesFile() error {
	f, errs := candidates.Read(".", nil)
	if f != nil {
		for _, e := range f.Incomplete() {
			errs = append(errs, "candidates.yaml: decided record lacks "+e)
		}
		for _, e := range f.MissingReferenceOutputs(".") {
			errs = append(errs, "candidates.yaml: "+e)
		}
	}
	for _, e := range errs {
		fmt.Println(e)
	}
	if len(errs) > 0 {
		return failure(fmt.Sprintf("%d problems in candidates.yaml", len(errs)))
	}
	return nil
}

func candidateNames() error {
	_, missing, err := benchlist.Check(".", nil)
	if err != nil {
		return err
	}
	for _, m := range missing {
		fmt.Println(m)
	}
	if len(missing) > 0 {
		return failure(fmt.Sprintf("%d candidates of bench/list or bench/native.yaml do not match candidates.yaml", len(missing)))
	}
	return nil
}

func testArgs(race bool, tag string) []string {
	args := []string{"test", "-count=1"}
	if race {
		args = append(args, "-race")
	}
	if tag != "" {
		args = append(args, "-tags", tag)
	}
	return append(args, "./...")
}

func tests(mods []string, race bool, tag string) error {
	var errs []error
	for _, m := range mods {
		errs = append(errs, sh(m, "go", testArgs(race, tag)...))
	}
	return errors.Join(errs...)
}
