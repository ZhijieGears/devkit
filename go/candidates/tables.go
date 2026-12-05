package candidates

import (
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

// Table is one data table of a Gear's gear.yaml (launchpad docs/platform/gears.md section 3.3): the packages
// <table>-country-<CC>, <table>-lang-<lang> and <table>-common, or a single package under the table's own name, or
// a table the project provides (provided). Countries and Langs list the codes of its split packages, sorted; both are
// empty for a table in one package and for a provided table.
type Table struct {
	Provided  bool     `json:"provided,omitempty"`
	Countries []string `json:"countries,omitempty"`
	Langs     []string `json:"langs,omitempty"`
}

var (
	countryPackage = regexp.MustCompile(`^(.+)-country-([A-Z]{2})$`)
	langPackage    = regexp.MustCompile(`^(.+)-lang-([a-z]{2,3}(?:-[A-Za-z0-9]{1,8})*)$`)
)

// Tables reads the data packages and provided tables of the gear.yaml in clone and groups the packages into tables. It returns nil without an
// error when the clone has no gear.yaml.
func Tables(clone string) (map[string]Table, error) {
	path := filepath.Join(clone, "gear.yaml")
	b, err := os.ReadFile(path) //nolint:gosec // reads the files of the repository it is run in, as designed
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m struct {
		Data []struct {
			Name string `yaml:"name"`
		} `yaml:"data"`
		Provided []struct {
			Name string `yaml:"name"`
		} `yaml:"provided"`
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tables := map[string]Table{}
	for _, d := range m.Data {
		if g := countryPackage.FindStringSubmatch(d.Name); g != nil {
			t := tables[g[1]]
			t.Countries = append(t.Countries, g[2])
			tables[g[1]] = t
		} else if g := langPackage.FindStringSubmatch(d.Name); g != nil {
			t := tables[g[1]]
			t.Langs = append(t.Langs, g[2])
			tables[g[1]] = t
		} else {
			name := strings.TrimSuffix(d.Name, "-common")
			tables[name] = tables[name]
		}
	}
	for _, p := range m.Provided {
		tables[p.Name] = Table{Provided: true}
	}
	for name, t := range tables {
		slices.Sort(t.Countries)
		slices.Sort(t.Langs)
		tables[name] = t
	}
	return tables, nil
}

// dataProblems checks the parts' data against the tables of gear.yaml: every table a part names exists, and every
// table is named by a part, so each package's coverage shows under the part that reads it.
func dataProblems(f *File, tables map[string]Table, path string) []string {
	var errs []string
	named := map[string]bool{}
	for _, name := range sortedKeys(f.Functions) {
		for _, p := range f.Functions[name] {
			for _, d := range p.Data {
				named[d] = true
				if _, ok := tables[d]; !ok {
					errs = append(errs, fmt.Sprintf("%s: %s / %s: data %q is not a table of gear.yaml", path, name, p.Part, d))
				}
			}
		}
	}
	for _, t := range sortedKeys(tables) {
		if !named[t] {
			errs = append(errs, fmt.Sprintf("%s: table %q of gear.yaml is named by no part's data", path, t))
		}
	}
	return errs
}
