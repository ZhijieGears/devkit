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
	Functions map[string][]Part `yaml:"functions" json:"functions"`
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
	Chosen  bool     `yaml:"chosen,omitempty" json:"chosen,omitempty"`
	Why     string   `yaml:"why,omitempty" json:"why,omitempty"`
	Uses    []string `yaml:"uses,omitempty" json:"uses,omitempty"`
	Note    string   `yaml:"note,omitempty" json:"note,omitempty"`
}

// OwnName is the name bench/list prints and gearbench writes for the Gear's own implementation.
const OwnName = "自己写"

func (c Candidate) ListedName() string {
	if c.Own && c.Name == "" {
		return OwnName
	}
	return c.Name
}

type Rounds struct {
	NS    []int64 `yaml:"ns,omitempty" json:"ns,omitempty"`
	CPU   []int64 `yaml:"cpu,omitempty" json:"cpu,omitempty"`
	Alloc []int64 `yaml:"alloc,omitempty" json:"alloc,omitempty"`
	Mem   []int64 `yaml:"mem,omitempty" json:"mem,omitempty"`
	GPU   []int64 `yaml:"gpu,omitempty" json:"gpu,omitempty"`
	VRAM  []int64 `yaml:"vram,omitempty" json:"vram,omitempty"`
}

// Cases come from the tests and may be known before measuring; readings need cases, and a released
// part's chosen candidate needs readings.
func (c Candidate) measurementProblem(released bool) string {
	r := c.Rounds
	if len(r.NS)+len(r.CPU)+len(r.Alloc)+len(r.Mem)+len(r.GPU)+len(r.VRAM) == 0 {
		if c.Chosen && released {
			return "chosen without readings from at least two rounds"
		}
		return ""
	}
	if c.Cases == "" {
		return "has readings without cases"
	}
	n := len(r.NS)
	if n < 2 {
		return "needs ns, cpu, alloc and mem from at least two rounds"
	}
	for _, m := range [][]int64{r.CPU, r.Alloc, r.Mem} {
		if len(m) != n {
			return "needs ns, cpu, alloc and mem from the same rounds"
		}
	}
	if (len(r.GPU) > 0 || len(r.VRAM) > 0) && (len(r.GPU) != n || len(r.VRAM) != n) {
		return "gpu and vram go together, from the same rounds as ns"
	}
	return ""
}

// Read returns nil, nil when the clone has no candidates.yaml. functions are the Gear's functions
// in launchpad's catalog; nil skips the checks that need the catalog.
func Read(clone string, functions []string) (*File, []string) {
	path := filepath.Join(clone, "candidates.yaml")
	b, err := os.ReadFile(path)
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
				if !c.Own && (c.Name == "" || c.Project == "" || c.Version == "" || c.License == "") {
					errs = append(errs, label+": a library candidate needs name, project, version and license")
				}
				if !c.Chosen && c.Why == "" && p.Status == "已发布" {
					errs = append(errs, fmt.Sprintf("%s: %q not chosen without a why", label, c.Name))
				}
				if m := c.measurementProblem(p.Status == "已发布"); m != "" {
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
