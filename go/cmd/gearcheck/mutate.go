package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ZhijieGears/devkit/go/internal/comments"
	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

// gremlins mutates the code and runs the tests per mutant (launchpad docs/platform/gears.md section 2.4). Chosen
// over go-mutesting and a mutator of our own: kb知识库 11.08.09 makes it Go's default; v0.7.0 (2026-12-01) is
// maintained, where go-mutesting's original stopped and its fork has no release; it has what the check needs
// (--coverpkg so the root package's case tests cover ops/, --integration to run them per mutant, --exclude-files,
// JSON output). A run's cost is a go test per mutant whichever tool makes the mutant, so a mutator of our own would
// add code to keep without making it cheaper. Measured on taxcalc's ops/ (1205 lines, Go 1.27.4, 2 workers, without INVERT_LOGICAL): 280
// mutants in 177 s, 229 MB at most. Two workers, not gremlins' default of one per core: each worker runs the whole
// suite per mutant, about 1.2 GB per test process in a Gear with data, and gremlins ignores GOFLAGS -p.
const gremlins = "github.com/go-gremlins/gremlins/cmd/gremlins@v0.7.0"

// A mutant such as i++ -> i-- can grow its test process without bound. Each test process gremlins starts inherits
// this cap on its address space (RLIMIT_AS), so a runaway one dies with "out of memory", its test fails and the
// mutant counts as killed, instead of filling the shared memory budget (heavy.slice) and getting the whole run
// stopped. 4 GiB: Go 1.27.4 programs reserve little address space beyond what they use (no -race here, whose
// shadow memory would need far more), a test process of a Gear with data takes about 1.2 GB, and Gear agents ran
// gearcheck -mutate under ulimit -v 4194304 without a false kill. Only the soft limit is lowered (Linux
// setrlimit, man-pages 6.9): an unprivileged process cannot raise a lowered hard limit again.
const mutantMemory = 4 << 30

func capMemory(bytes uint64) (restore func(), err error) {
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &old); err != nil {
		return nil, err
	}
	capped := old
	capped.Cur = min(bytes, old.Max)
	if err := syscall.Setrlimit(syscall.RLIMIT_AS, &capped); err != nil {
		return nil, err
	}
	return func() { _ = syscall.Setrlimit(syscall.RLIMIT_AS, &old) }, nil
}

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

var equivalentComment = regexp.MustCompile(`//\s*(equivalent mutant: .*)$`)

func equivalents(lived []string, read func(string) ([]byte, error)) (open, explained []string, err error) {
	files := map[string][]string{}
	for _, l := range lived {
		var file, op string
		var line, col int
		at, op, _ := strings.Cut(l, " ")
		parts := strings.Split(at, ":")
		if len(parts) != 3 {
			return nil, nil, fmt.Errorf("survivor %q is not file:line:col operator", l)
		}
		file = parts[0]
		if _, err := fmt.Sscanf(parts[1]+" "+parts[2], "%d %d", &line, &col); err != nil {
			return nil, nil, fmt.Errorf("survivor %q: %w", l, err)
		}
		if files[file] == nil {
			b, err := read(file)
			if err != nil {
				return nil, nil, err
			}
			files[file] = strings.Split(string(b), "\n")
		}
		if names(files[file], line, op) || names(files[file], line-1, op) && strings.HasPrefix(strings.TrimSpace(files[file][line-2]), "//") {
			explained = append(explained, l)
		} else {
			open = append(open, l)
		}
	}
	return open, explained, nil
}

func names(lines []string, line int, op string) bool {
	if line < 1 || line > len(lines) {
		return false
	}
	m := equivalentComment.FindStringSubmatch(lines[line-1])
	if m == nil {
		return false
	}
	e := comments.Equivalent.FindStringSubmatch(m[1])
	return e != nil && slices.Contains(strings.Split(e[1], ", "), op)
}

// mutate is gearcheck -mutate: the mutation check of the own ops/ files changed since the last check (-since, by
// default since the branch left origin/main; -all for every one), run by hand before a release, not in CI
// (launchpad docs/platform/gears.md section 2.4).
func mutate(all bool, since string, wait time.Duration) error {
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
	restore, err := capMemory(mutantMemory)
	if err != nil {
		return err
	}
	defer restore()
	if err := sh(".", "go", "run", gremlins, "unleash", "--integration", "--workers", "2", "--coverpkg", "./ops/...", "--invert-logical",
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
	lived, explained, err := equivalents(lived, os.ReadFile)
	if err != nil {
		return err
	}
	for _, l := range explained {
		fmt.Println("equivalent:", l)
	}
	for _, l := range lived {
		fmt.Println("lived:", l)
	}
	for _, u := range uncovered {
		fmt.Println("not covered:", u)
	}
	fmt.Printf("checked at %s: next time gearcheck -mutate -since %s\n", head, head)
	if n := len(lived) + len(uncovered); n > 0 {
		return failure(fmt.Sprintf("%d mutants survive: add a case that kills each, or say why it equals the original in a comment '// equivalent mutant: <OPERATOR>: <why>' on its line or the line above", n))
	}
	return nil
}
