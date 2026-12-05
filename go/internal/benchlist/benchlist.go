package benchlist

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ZhijieGears/devkit/go/candidates"
)

// Candidate is a line of bench/list: a candidate the Go benchmarks in bench/compare run.
type Candidate struct {
	Part, Name, Footprint string
	Index                 int
}

// Native is an entry of bench/native.yaml: a candidate measured in its own language by its own benchmark program
// (launchpad docs/platform/gears.md section 2.3, step one), whose command prints the readings in gearbench's
// line format. Dir is under bench/, bench/ itself when empty.
type Native struct {
	Part      string   `yaml:"part"`
	Candidate string   `yaml:"candidate"`
	Dir       string   `yaml:"dir,omitempty"`
	Run       []string `yaml:"run"`
}

// Listed is what bench/ measures: the Go candidates of bench/list and the native ones of bench/native.yaml.
type Listed struct {
	Go     []Candidate
	Native []Native
}

const nativeFile = "native.yaml"

// ReadNative reads bench/native.yaml, nil when there is none; with parts, only their entries.
func ReadNative(clone string, parts []string) ([]Native, error) {
	b, err := os.ReadFile(filepath.Join(clone, "bench", nativeFile)) //nolint:gosec // reads the files of the repository it is run in, as designed
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var all []Native
	if err := dec.Decode(&all); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("bench/%s: %w", nativeFile, err)
	}
	var out []Native
	for _, n := range all {
		if n.Part == "" || n.Candidate == "" || len(n.Run) == 0 || filepath.IsAbs(n.Dir) || strings.HasPrefix(filepath.Clean(n.Dir), "..") {
			return nil, fmt.Errorf("bench/%s: %+v needs part, candidate and run, and a dir under bench/", nativeFile, n)
		}
		if len(parts) == 0 || slices.Contains(parts, n.Part) {
			out = append(out, n)
		}
	}
	return out, nil
}

func Parse(r io.Reader) ([]Candidate, error) {
	var out []Candidate
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("list: %q is not part, index, candidate and footprint separated by tabs", line)
		}
		i, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, fmt.Errorf("list: %q: index: %w", line, err)
		}
		out = append(out, Candidate{Part: f[0], Index: i, Name: f[2], Footprint: f[3]})
	}
	return out, sc.Err()
}

// Exists is whether bench/ lists candidates: bench/list or bench/native.yaml.
func Exists(clone string) bool {
	for _, name := range []string{"list", nativeFile} {
		if _, err := os.Stat(filepath.Join(clone, "bench", name)); err == nil {
			return true
		}
	}
	return false
}

func Run(clone string, parts []string) ([]Candidate, error) {
	cmd := exec.Command("go", append([]string{"run", "./list"}, parts...)...) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
	cmd.Dir = filepath.Join(clone, "bench")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go run ./list in bench/: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return Parse(bytes.NewReader(out))
}

// Missing lists what bench/ measures and candidates.yaml lacks, and candidates both measure.
func Missing(f *candidates.File, listed Listed) []string {
	parts := map[string]map[string]bool{}
	for _, ps := range f.Functions {
		for _, p := range ps {
			names := map[string]bool{}
			for _, c := range p.Candidates {
				names[c.ListedName()] = true
			}
			parts[p.Part] = names
		}
	}
	type entry struct{ from, part, name string }
	var all []entry
	goNames := map[[2]string]bool{}
	for _, c := range listed.Go {
		all = append(all, entry{"bench/list prints", c.Part, c.Name})
		goNames[[2]string{c.Part, c.Name}] = true
	}
	var out []string
	for _, n := range listed.Native {
		all = append(all, entry{"bench/" + nativeFile + " lists", n.Part, n.Candidate})
		if goNames[[2]string{n.Part, n.Candidate}] {
			out = append(out, fmt.Sprintf("%q in part %q is in both bench/list and bench/%s: one entry is measured one way", n.Candidate, n.Part, nativeFile))
		}
	}
	for _, e := range all {
		names, ok := parts[e.part]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s part %q, which candidates.yaml does not have", e.from, e.part))
		case !names[e.name]:
			out = append(out, fmt.Sprintf("%s %q in part %q, which candidates.yaml does not list there", e.from, e.name, e.part))
		}
	}
	return out
}

// Check gives what bench/ measures in the parts (all when none) and what candidates.yaml lacks of it.
func Check(clone string, parts []string) (Listed, []string, error) {
	var l Listed
	var err error
	if _, statErr := os.Stat(filepath.Join(clone, "bench", "list")); statErr == nil {
		if l.Go, err = Run(clone, parts); err != nil {
			return l, nil, err
		}
	}
	if l.Native, err = ReadNative(clone, parts); err != nil {
		return l, nil, err
	}
	f, errs := candidates.Read(clone, nil)
	if f == nil && len(errs) == 0 {
		return l, nil, errors.New("bench/ lists candidates but candidates.yaml does not exist")
	}
	if f == nil {
		return l, nil, errors.New(strings.Join(errs, "\n"))
	}
	return l, Missing(f, l), nil
}
