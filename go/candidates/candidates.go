// Package candidates reads and checks a Gear's candidates.yaml (launchpad docs/platform/gears.md 2.3).
package candidates

import (
	"bytes"
	"encoding/json"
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

// Statuses of a part (launchpad docs/platform/gears.md section 2.3): 已选定 is merged into main, 已发布 in a version
// with a successful Release. Both are decided, and their records are checked in full.
var Statuses = []string{"未开始", "进行中", "已选定", "已发布"}

// Decided tells whether the part's choice is merged into main (已选定) or released (已发布), launchpad
// docs/platform/gears.md section 2.3.
func (p Part) Decided() bool { return p.Status == "已选定" || p.Status == "已发布" }

var langs = []string{"go", "python", "rust"}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

type File struct {
	Lang      string            `yaml:"lang" json:"lang"`
	Load      *Load             `yaml:"load,omitempty" json:"load,omitempty"`
	Functions map[string][]Part `yaml:"functions" json:"functions"`

	benchLoad bool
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

// Part is one part of a catalog function and its record (launchpad docs/platform/gears.md section 2.3): the search
// for candidates in five classes (or, for an existing part already strong enough, the judgment that it is), the
// delivery form chosen for a leading candidate in another language, the rewrite decision, the data tables of
// gear.yaml it reads (Tables), the data sources per country or language, and the candidates. Provided says why the part is a table the project provides (section 3.3):
// there is no implementation to compare, so it records no candidates, search, strong, delivery or rewrite.
type Part struct {
	Part        string       `yaml:"part" json:"part"`
	Status      string       `yaml:"status" json:"status"`
	Country     string       `yaml:"country,omitempty" json:"country,omitempty"`
	Note        string       `yaml:"note,omitempty" json:"note,omitempty"`
	Refs        []Ref        `yaml:"refs,omitempty" json:"refs,omitempty"`
	Search      *Search      `yaml:"search,omitempty" json:"search,omitempty"`
	Strong      string       `yaml:"strong,omitempty" json:"strong,omitempty"`
	Rate        bool         `yaml:"rate,omitempty" json:"rate,omitempty"`
	Provided    string       `yaml:"provided,omitempty" json:"provided,omitempty"`
	Delivery    *Delivery    `yaml:"delivery,omitempty" json:"delivery,omitempty"`
	NoReference string       `yaml:"no_reference,omitempty" json:"no_reference,omitempty"`
	Rewrite     *Rewrite     `yaml:"rewrite,omitempty" json:"rewrite,omitempty"`
	Data        []string     `yaml:"data,omitempty" json:"data,omitempty"`
	DataSources []DataSource `yaml:"data_sources,omitempty" json:"data_sources,omitempty"`
	Candidates  []Candidate  `yaml:"candidates,omitempty" json:"candidates,omitempty"`
}

// Search holds the five classes and the sources of launchpad docs/platform/gears.md section 2.3.
type Search struct {
	Standard Found    `yaml:"standard" json:"standard"`
	Complete Found    `yaml:"complete" json:"complete"`
	Used     Found    `yaml:"used" json:"used"`
	Best     Best     `yaml:"best" json:"best"`
	New      Found    `yaml:"new" json:"new"`
	Sources  []string `yaml:"sources" json:"sources"`
}

// Best is the best implementation in each of the six languages section 2.3 names; CCpp is C or C++.
type Best struct {
	Go         Found `yaml:"go" json:"go"`
	Rust       Found `yaml:"rust" json:"rust"`
	CCpp       Found `yaml:"c_cpp" json:"c_cpp"`
	Python     Found `yaml:"python" json:"python"`
	Java       Found `yaml:"java" json:"java"`
	JavaScript Found `yaml:"javascript" json:"javascript"`
}

type Found struct {
	Names []string
	None  bool
}

func (f *Found) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Value == "none" {
		f.None = true
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		return fmt.Errorf("line %d: a class is a list of candidate names, or none", n.Line)
	}
	return n.Decode(&f.Names)
}

func (f Found) MarshalJSON() ([]byte, error) {
	if f.Names == nil {
		if f.None {
			return []byte("[]"), nil
		}
		return []byte("null"), nil
	}
	return json.Marshal(f.Names)
}

func (f Found) given() bool { return f.None || len(f.Names) > 0 }

func (s *Search) classes() map[string]Found {
	return map[string]Found{
		"standard": s.Standard, "complete": s.Complete, "used": s.Used, "new": s.New,
		"best.go": s.Best.Go, "best.rust": s.Best.Rust, "best.c_cpp": s.Best.CCpp,
		"best.python": s.Best.Python, "best.java": s.Best.Java, "best.javascript": s.Best.JavaScript,
	}
}

// Forms a candidate is delivered in besides its own (native) form, section 2.3 step two.
var Forms = []string{"wasm", "cgo", "service"}

type Delivery struct {
	Candidate string `yaml:"candidate" json:"candidate"`
	Form      string `yaml:"form" json:"form"`
	Why       string `yaml:"why" json:"why"`
}

// Rewrite conditions of section 2.3 step three: slow is the best candidate clearly too slow, cheap a rewrite
// that costs very little, flawed every candidate with a defect we can show ours lacks.
var RewriteConditions = []string{"none", "slow", "cheap", "flawed"}

type Rewrite struct {
	Condition string `yaml:"condition" json:"condition"`
	Why       string `yaml:"why" json:"why"`
}

// DataSource is where the data of one country (ISO 3166-1 alpha-2) or language (BCP 47) is built from.
type DataSource struct {
	For   string `yaml:"for" json:"for"`
	Title string `yaml:"title" json:"title"`
	URL   string `yaml:"url,omitempty" json:"url,omitempty"`
}

type Ref struct {
	Title string `yaml:"title" json:"title"`
	URL   string `yaml:"url,omitempty" json:"url,omitempty"`
}

type Candidate struct {
	Own     bool     `yaml:"own,omitempty" json:"own,omitempty"`
	Name    string   `yaml:"name,omitempty" json:"name,omitempty"`
	Project string   `yaml:"project,omitempty" json:"project,omitempty"`
	Version string   `yaml:"version,omitempty" json:"version,omitempty"`
	Lang    string   `yaml:"lang,omitempty" json:"lang,omitempty"`
	License string   `yaml:"license,omitempty" json:"license,omitempty"`
	Form    string   `yaml:"form,omitempty" json:"form,omitempty"`
	Roles   []string `yaml:"roles,omitempty" json:"roles,omitempty"`
	Fit     *Fit     `yaml:"fit,omitempty" json:"fit,omitempty"`
	Cases   string   `yaml:"cases,omitempty" json:"cases,omitempty"`
	Rounds  `yaml:",inline" json:",inline"`
	Same    *Same    `yaml:"same,omitempty" json:"same,omitempty"`
	Chosen  bool     `yaml:"chosen,omitempty" json:"chosen,omitempty"`
	Out     string   `yaml:"out,omitempty" json:"out,omitempty"`
	Why     string   `yaml:"why,omitempty" json:"why,omitempty"`
	Uses    []string `yaml:"uses,omitempty" json:"uses,omitempty"`
	Note    string   `yaml:"note,omitempty" json:"note,omitempty"`
}

const OwnName = "自己写"

// Roles a candidate plays (section 2.3): measured, the reference whose outputs ours are compared with, the
// blueprint a rewrite follows.
var Roles = []string{"measured", "reference", "blueprint"}

var LicenseUses = []string{"project", "blueprint", "none"}

// Outs say why a candidate that is not chosen lost (launchpad docs/platform/gears.md section 2.3): slower on the
// readings or clearly behind in speed, or one of the hard flaws that keep a candidate passing every case out of fit.
// Its behaviour is not one of them: a candidate dropped for its behaviour gets a case it fails.
var Outs = []string{"slower", "license", "deploy", "maintenance", "vulns"}

var hardFlaws = []string{"license", "deploy", "maintenance", "vulns"}

// Fit is the five fit items of section 2.3 for a library candidate, measured or not. Function scope is also the
// candidate's cases.
type Fit struct {
	Extras     string   `yaml:"extras" json:"extras"`
	Coverage   string   `yaml:"coverage,omitempty" json:"coverage,omitempty"`
	Released   string   `yaml:"released" json:"released"`
	Commits    *Commits `yaml:"commits" json:"commits"`
	LicenseUse string   `yaml:"license_use" json:"license_use"`
	Deploy     string   `yaml:"deploy" json:"deploy"`
	Vulns      string   `yaml:"vulns" json:"vulns"`
}

type Commits struct {
	N    int
	None bool
}

func (c *Commits) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Value == "none" {
		c.None = true
		return nil
	}
	if err := n.Decode(&c.N); err != nil {
		return fmt.Errorf("fit commits=%q is not a count of commits or none", n.Value)
	}
	return nil
}

func (c Commits) MarshalJSON() ([]byte, error) {
	if c.None {
		return []byte(`"none"`), nil
	}
	return json.Marshal(c.N)
}

var releasedDate = regexp.MustCompile(`^(none|\d{4}-\d{2}-\d{2})$`)

func (f *Fit) problems() []string {
	var out []string
	if f.Extras == "" || f.Released == "" || f.Commits == nil || f.LicenseUse == "" || f.Deploy == "" || f.Vulns == "" {
		out = append(out, "fit needs extras, released, commits, license_use, deploy and vulns")
	}
	if f.Released != "" && !releasedDate.MatchString(f.Released) {
		out = append(out, fmt.Sprintf("fit released=%q is not YYYY-MM-DD or none", f.Released))
	}
	if f.Commits != nil && !f.Commits.None && f.Commits.N < 0 {
		out = append(out, "fit commits is negative")
	}
	if f.LicenseUse != "" && !slices.Contains(LicenseUses, f.LicenseUse) {
		out = append(out, fmt.Sprintf("fit license_use=%q is not one of %v", f.LicenseUse, LicenseUses))
	}
	return out
}

func (c Candidate) ListedName() string {
	n := c.Name
	if c.Own && n == "" {
		n = OwnName
	}
	if c.Form != "" {
		n += "@" + c.Form
	}
	return n
}

// Measured tells whether the candidate has readings, that is, was timed; cases alone come from running it for fit
// (launchpad docs/platform/gears.md section 2.3).
func (c Candidate) Measured() bool { return !c.empty() }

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
	if !loadRounds(l.All.NS, l.All.Mem) {
		out = append(out, "load: all needs ns and mem from the same rounds (one or more)")
	}
	seen := map[string]bool{}
	for _, u := range l.Units {
		switch {
		case u.Unit == "":
			out = append(out, "load: a unit without its name")
		case seen[u.Unit]:
			out = append(out, fmt.Sprintf("load: unit %q twice", u.Unit))
		case !loadRounds(u.NS, u.CPU, u.Mem) || len(u.NS) != n:
			out = append(out, fmt.Sprintf("load: unit %q needs ns, cpu and mem from the rounds of all", u.Unit))
		}
		seen[u.Unit] = true
	}
	return out
}

// loadRounds: load readings take one round or more (launchpad docs/platform/gears.md section 2.3), the same in each list.
func loadRounds(lists ...[]int64) bool {
	for _, l := range lists {
		if len(l) == 0 || len(l) != len(lists[0]) {
			return false
		}
	}
	return true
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

func (c Candidate) measurementProblem(decided, fitDecided bool) string {
	r := c.Rounds
	if r.empty() {
		if c.Chosen && decided && (!fitDecided || (c.Note == "" && c.Why == "")) {
			return "chosen without readings (only when fewer than two candidates pass fit, the own implementation counting as one, and its note or why says so: 适配已定，不测)"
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
	if st, err := os.Stat(filepath.Join(clone, "bench", "load")); err == nil && st.IsDir() {
		f.benchLoad = true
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
			for _, e := range p.problems() {
				errs = append(errs, label+": "+e)
			}
		}
	}
	tables, err := Tables(clone)
	if err != nil {
		errs = append(errs, err.Error())
	}
	errs = append(errs, dataProblems(&f, tables, path)...)
	return &f, errs
}

func (p Part) problems() []string {
	var errs []string
	add := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	decided := p.Decided()
	if !slices.Contains(Statuses, p.Status) {
		add("status=%q", p.Status)
	}
	if p.Country != "" && !countryCode.MatchString(p.Country) {
		add("country=%q is not an ISO 3166-1 alpha-2 code", p.Country)
	}
	for _, r := range p.Refs {
		if r.Title == "" || !httpsOrNone(r.URL) {
			add("ref %q needs a title and an https URL or none", r.Title)
		}
	}
	for _, d := range p.DataSources {
		if d.For == "" || d.Title == "" || !httpsOrNone(d.URL) {
			add("data source %q needs for (a country or language), a title and an https URL or none", d.Title)
		}
	}
	libraries := map[string]Candidate{}
	listed := map[string]bool{}
	for _, c := range p.Candidates {
		if listed[c.ListedName()] {
			add("%q listed twice", c.ListedName())
		}
		listed[c.ListedName()] = true
		if c.Form == "" && !c.Own {
			libraries[c.Name] = c
		}
	}
	chosen := 0
	fitDecided := p.FitCount() < 2 && (p.Rewrite == nil || p.Rewrite.Condition != "slow")
	for _, c := range p.Candidates {
		n := c.ListedName()
		if c.Chosen {
			chosen++
		}
		for _, r := range c.Roles {
			if !slices.Contains(Roles, r) {
				add("%q role %q is not one of %v", n, r, Roles)
			}
		}
		if c.Fit != nil {
			for _, e := range c.Fit.problems() {
				add("%q %s", n, e)
			}
		}
		switch {
		case c.Form != "":
			if !slices.Contains(Forms, c.Form) {
				add("%q form %q is not one of %v (leave it out for the native form)", n, c.Form, Forms)
			}
			if _, ok := libraries[c.Name]; !ok && !c.Own {
				add("%q holds the readings of a delivered form: the part needs the candidate %q itself", n, c.Name)
			}
			if c.Project != "" || c.Version != "" || c.License != "" || c.Lang != "" || c.Fit != nil || len(c.Roles) > 0 || len(c.Uses) > 0 {
				add("%q holds only the readings of a delivered form: project, version, lang, license, fit, roles and uses are on the candidate's own entry", n)
			}
		case c.Lang == "":
			add("%q needs a lang (any language)", n)
		}
		switch {
		case c.Form != "" || c.Own:
		case (c.Cases != "" || c.Measured()) && (c.Name == "" || c.Project == "" || c.Version == "" || c.License == ""):
			add("a library candidate run on the cases needs name, project, version and license")
		case c.Cases == "" && !c.Measured() && (c.Name == "" || c.Project == ""):
			add("a library candidate not measured needs name and project (version and license if known)")
		}
		switch {
		case c.Out != "" && !slices.Contains(Outs, c.Out):
			add("%q out %q is not one of %v", n, c.Out, Outs)
		case c.Out != "" && c.Chosen:
			add("%q is both chosen and out", n)
		}
		if !c.Chosen && c.Why == "" && decided {
			add("%q not chosen without a why (for a candidate not measured, the reason it is clearly behind)", n)
		}
		if m := c.measurementProblem(decided, fitDecided); m != "" {
			add("%q %s", n, m)
		}
		if m := c.sameProblem(); m != "" {
			add("%q %s", n, m)
		}
		if c.Cases != "" && !validCases(c.Cases) {
			add("cases=%q is not passed/total", c.Cases)
		}
	}
	if p.Provided != "" && (len(p.Candidates) > 0 || p.Search != nil || p.Strong != "" || p.Delivery != nil || p.Rewrite != nil || p.Rate) {
		add("provided: a table the project provides compares no implementations, so it lists no candidates, search, strong, rate, delivery or rewrite")
	}
	if decided && chosen != 1 && p.Provided == "" {
		add("%s with %d chosen candidates", p.Status, chosen)
	}
	if s := p.Search; s != nil {
		for _, class := range sortedKeys(s.classes()) {
			for _, cn := range s.classes()[class].Names {
				if _, ok := libraries[cn]; !ok {
					add("search %s names %q, which is not a candidate of the part (every project found is a candidate)", class, cn)
				}
			}
		}
	}
	if p.Strong != "" && !strings.ContainsAny(p.Strong, "0123456789") {
		add("strong needs the numbers that show the implementation is strong enough")
	}
	if d := p.Delivery; d != nil {
		if _, ok := libraries[d.Candidate]; !ok && d.Candidate != OwnName {
			add("delivery names %q, which is not a candidate of the part", d.Candidate)
		}
		if !slices.Contains(Forms, d.Form) || d.Why == "" {
			add("delivery needs a form (one of %v) and a why", Forms)
		}
	}
	if r := p.Rewrite; r != nil && (!slices.Contains(RewriteConditions, r.Condition) || r.Why == "") {
		add("rewrite needs a condition (one of %v) and a why", RewriteConditions)
	}
	return errs
}

func (p Part) measuredForm(name string) bool {
	for _, c := range p.Candidates {
		if c.Form != "" && !c.Own && c.Name == name && c.Measured() {
			return true
		}
	}
	return false
}

// PassesFit tells whether a row of the part passes fit (launchpad docs/platform/gears.md section 2.3): every case
// (in a part compared by recognition rate, cases measured at all) and no hard flaw, from out or from the fit of the
// candidate's own entry (a licence that cannot go into the project, a vulnerability left unfixed).
func (p Part) PassesFit(c Candidate) bool {
	passed, total, ok := cases(c.Cases)
	if !ok || (!p.Rate && passed != total) || slices.Contains(hardFlaws, c.Out) {
		return false
	}
	fit, entryOut := c.Fit, ""
	if c.Form != "" && !c.Own {
		for _, e := range p.Candidates {
			if e.Form == "" && !e.Own && e.Name == c.Name {
				fit, entryOut = e.Fit, e.Out
			}
		}
	}
	if f := fit; f != nil && ((f.LicenseUse != "" && f.LicenseUse != "project") || (f.Vulns != "" && f.Vulns != "none")) {
		return false
	}
	return !slices.Contains(hardFlaws, entryOut)
}

// FitCount is how many candidates of the part pass fit, a candidate counting once whichever of its forms passes and
// the own implementation counting as one (launchpad docs/platform/gears.md section 2.3).
func (p Part) FitCount() int {
	fit := map[string]bool{}
	for _, c := range p.Candidates {
		if p.PassesFit(c) {
			name := c.Name
			if c.Own {
				name = OwnName
			}
			fit[name] = true
		}
	}
	return len(fit)
}

func httpsOrNone(u string) bool { return u == "" || strings.HasPrefix(u, "https://") }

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
