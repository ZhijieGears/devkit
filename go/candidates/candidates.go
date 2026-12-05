// Package candidates reads and checks a Gear's candidates.yaml (launchpad docs/platform/gears.md 2.3).
package candidates

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

var Statuses = []string{"未开始", "进行中", "已发布"}

var langs = []string{"go", "python", "rust"}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

type File struct {
	Lang      string            `yaml:"lang" json:"lang"`
	Load      *Load             `yaml:"load,omitempty" json:"load,omitempty"`
	Functions map[string][]Part `yaml:"functions" json:"functions"`
}

// Load holds the load readings of the Gear's own implementation (launchpad docs/platform/gears.md section 2.3):
// every installed unit loaded together at startup, and each unit alone.
type Load struct {
	All   LoadAll    `yaml:"all" json:"all"`
	Units []UnitLoad `yaml:"units,omitempty" json:"units,omitempty"`
}

type LoadAll struct {
	NS  []int64 `yaml:"ns" json:"ns"`
	Mem []int64 `yaml:"mem" json:"mem"`
}

type UnitLoad struct {
	Unit string  `yaml:"unit" json:"unit"`
	NS   []int64 `yaml:"ns" json:"ns"`
	CPU  []int64 `yaml:"cpu" json:"cpu"`
	Mem  []int64 `yaml:"mem" json:"mem"`
}

type Part struct {
	Part       string      `yaml:"part" json:"part"`
	Status     string      `yaml:"status" json:"status"`
	Country    string      `yaml:"country,omitempty" json:"country,omitempty"`
	Note       string      `yaml:"note,omitempty" json:"note,omitempty"`
	Refs       []Ref       `yaml:"refs,omitempty" json:"refs,omitempty"`
	Candidates []Candidate `yaml:"candidates,omitempty" json:"candidates,omitempty"`
}

type Ref struct {
	Title string `yaml:"title" json:"title"`
	URL   string `yaml:"url,omitempty" json:"url,omitempty"`
}

type Candidate struct {
	Own     bool   `yaml:"own,omitempty" json:"own,omitempty"`
	Name    string `yaml:"name,omitempty" json:"name,omitempty"`
	Project string `yaml:"project,omitempty" json:"project,omitempty"`
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
	Lang    string `yaml:"lang" json:"lang"`
	License string `yaml:"license,omitempty" json:"license,omitempty"`
	Cases   string `yaml:"cases,omitempty" json:"cases,omitempty"`
	Rounds  `yaml:",inline" json:",inline"`
	Same    *Same    `yaml:"same,omitempty" json:"same,omitempty"`
	Chosen  bool     `yaml:"chosen,omitempty" json:"chosen,omitempty"`
	Why     string   `yaml:"why,omitempty" json:"why,omitempty"`
	Uses    []string `yaml:"uses,omitempty" json:"uses,omitempty"`
	Note    string   `yaml:"note,omitempty" json:"note,omitempty"`
}

const OwnName = "自己写"

func (c Candidate) ListedName() string {
	if c.Own && c.Name == "" {
		return OwnName
	}
	return c.Name
}

type Same struct {
	NS    []int64 `yaml:"ns" json:"ns"`
	CPU   []int64 `yaml:"cpu" json:"cpu"`
	Alloc []int64 `yaml:"alloc" json:"alloc"`
	Own   SameOwn `yaml:"own" json:"own"`
}

type SameOwn struct {
	NS    []int64 `yaml:"ns" json:"ns"`
	CPU   []int64 `yaml:"cpu" json:"cpu"`
	Alloc []int64 `yaml:"alloc" json:"alloc"`
}

func sameRounds(lists ...[]int64) bool {
	if len(lists[0]) < 2 {
		return false
	}
	for _, l := range lists[1:] {
		if len(l) != len(lists[0]) {
			return false
		}
	}
	return true
}

func (c Candidate) sameProblem() string {
	s := c.Same
	if s == nil {
		return ""
	}
	if c.Own {
		return "is the own implementation and has same-case readings"
	}
	var passed, total int
	if _, err := fmt.Sscanf(c.Cases, "%d/%d", &passed, &total); err != nil || passed == 0 || passed == total {
		return "has same-case readings but does not pass some and fail some cases"
	}
	if !sameRounds(s.NS, s.CPU, s.Alloc, s.Own.NS, s.Own.CPU, s.Own.Alloc) {
		return "needs same-case ns, cpu and alloc, its own and the own implementation's, from the same two or more rounds"
	}
	return ""
}

func (l *Load) problems() []string {
	var out []string
	n := len(l.All.NS)
	if !sameRounds(l.All.NS, l.All.Mem) {
		out = append(out, "load: all needs ns and mem from the same two or more rounds")
	}
	seen := map[string]bool{}
	for _, u := range l.Units {
		switch {
		case u.Unit == "":
			out = append(out, "load: a unit without its name")
		case seen[u.Unit]:
			out = append(out, fmt.Sprintf("load: unit %q twice", u.Unit))
		case !sameRounds(u.NS, u.CPU, u.Mem) || len(u.NS) != n:
			out = append(out, fmt.Sprintf("load: unit %q needs ns, cpu and mem from the rounds of all", u.Unit))
		}
		seen[u.Unit] = true
	}
	return out
}

type Rounds struct {
	NS    []int64 `yaml:"ns,omitempty" json:"ns,omitempty"`
	CPU   []int64 `yaml:"cpu,omitempty" json:"cpu,omitempty"`
	Alloc []int64 `yaml:"alloc,omitempty" json:"alloc,omitempty"`
	Mem   []int64 `yaml:"mem,omitempty" json:"mem,omitempty"`
	GPU   []int64 `yaml:"gpu,omitempty" json:"gpu,omitempty"`
	VRAM  []int64 `yaml:"vram,omitempty" json:"vram,omitempty"`
}

func (r Rounds) empty() bool {
	return len(r.NS)+len(r.CPU)+len(r.Alloc)+len(r.Mem)+len(r.GPU)+len(r.VRAM) == 0
}

func (c Candidate) run() bool { return c.Cases != "" || !c.Rounds.empty() }

func (c Candidate) measurementProblem(released bool) string {
	r := c.Rounds
	if r.empty() {
		if c.Chosen && released {
			return "chosen without readings"
		}
		return ""
	}
	if c.Cases == "" {
		return "has readings without cases"
	}
	n := len(r.NS)
	if n < 2 {
		return "needs ns, cpu and alloc from at least two rounds"
	}
	for _, m := range [][]int64{r.CPU, r.Alloc} {
		if len(m) != n {
			return "needs ns, cpu and alloc from the same rounds"
		}
	}
	if len(r.Mem) == 0 || len(r.Mem) > n {
		return "needs mem from one of its rounds (or more)"
	}
	if (len(r.GPU) > 0 || len(r.VRAM) > 0) && (len(r.GPU) != n || len(r.VRAM) != n) {
		return "gpu and vram go together, from the same rounds as ns"
	}
	return ""
}

func Read(clone string, functions []string) (*File, []string) {
	path := filepath.Join(clone, "candidates.yaml")
	b, err := os.ReadFile(path) //nolint:gosec // reads the files of the repository it is run in, as designed
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	var errs []string
	if !slices.Contains(langs, f.Lang) {
		errs = append(errs, fmt.Sprintf("%s: lang=%q", path, f.Lang))
	}
	if f.Load != nil {
		for _, p := range f.Load.problems() {
			errs = append(errs, fmt.Sprintf("%s: %s", path, p))
		}
	}
	for _, name := range sortedKeys(f.Functions) {
		if functions != nil && !slices.Contains(functions, name) {
			errs = append(errs, fmt.Sprintf("%s: %q is not a function of this Gear in the catalog", path, name))
		}
	}
	for _, name := range functions {
		if _, ok := f.Functions[name]; !ok {
			errs = append(errs, fmt.Sprintf("%s: catalog function %q missing", path, name))
		}
	}
	for _, name := range sortedKeys(f.Functions) {
		for _, p := range f.Functions[name] {
			label := fmt.Sprintf("%s: %s / %s", path, name, p.Part)
			if !slices.Contains(Statuses, p.Status) {
				errs = append(errs, fmt.Sprintf("%s: status=%q", label, p.Status))
			}
			if p.Country != "" && !countryCode.MatchString(p.Country) {
				errs = append(errs, fmt.Sprintf("%s: country=%q is not an ISO 3166-1 alpha-2 code", label, p.Country))
			}
			for _, r := range p.Refs {
				if r.Title == "" || r.URL != "" && !strings.HasPrefix(r.URL, "https://") {
					errs = append(errs, fmt.Sprintf("%s: ref %q needs a title and an https URL or none", label, r.Title))
				}
			}
			chosen := 0
			for _, c := range p.Candidates {
				if c.Chosen {
					chosen++
				}
				if c.Lang == "" {
					errs = append(errs, fmt.Sprintf("%s: candidate needs a lang (any language)", label))
				}
				switch {
				case !c.Own && c.run() && (c.Name == "" || c.Project == "" || c.Version == "" || c.License == ""):
					errs = append(errs, label+": a library candidate needs name, project, version and license")
				case !c.Own && !c.run() && (c.Name == "" || c.Project == ""):
					errs = append(errs, label+": a library candidate not run needs name and project (version and license if known)")
				case !c.Own && !c.run() && (c.Why == "" || c.Chosen):
					errs = append(errs, fmt.Sprintf("%s: %q is not run: it needs the why that rules it out, and cannot be chosen", label, c.Name))
				}
				if !c.Chosen && c.Why == "" && p.Status == "已发布" {
					errs = append(errs, fmt.Sprintf("%s: %q not chosen without a why", label, c.Name))
				}
				if m := c.measurementProblem(p.Status == "已发布"); m != "" {
					errs = append(errs, fmt.Sprintf("%s: %q %s", label, c.Name, m))
				}
				if m := c.sameProblem(); m != "" {
					errs = append(errs, fmt.Sprintf("%s: %q %s", label, c.Name, m))
				}
				if c.Cases != "" && !validCases(c.Cases) {
					errs = append(errs, fmt.Sprintf("%s: cases=%q is not passed/total", label, c.Cases))
				}
			}
			if p.Status == "已发布" && chosen != 1 {
				errs = append(errs, fmt.Sprintf("%s: released with %d chosen candidates", label, chosen))
			}
		}
	}
	return &f, errs
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func validCases(s string) bool {
	a, b, ok := strings.Cut(s, "/")
	var x, y int
	if !ok || a == "" || b == "" {
		return false
	}
	_, e1 := fmt.Sscanf(a, "%d", &x)
	_, e2 := fmt.Sscanf(b, "%d", &y)
	return e1 == nil && e2 == nil && x >= 0 && x <= y
}
