package candidates

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MissingReferenceOutputs lists the reference candidates in a language other than Go whose outputs are not kept
// under tests/sources/: a differential check against another runtime is kept as the reference's stored outputs,
// which the tests compare with (launchpad docs/platform/gears.md section 2.4). A Go reference runs in the
// correctness test and needs none. A file names its reference in a top-level "reference" string that starts with
// the candidate's name and a space (office, barcode, tagdata and fuzzymatch write "calamine 0.39.0 (Rust 1.99.1)").
func (f *File) MissingReferenceOutputs(clone string) []string {
	stored, err := storedReferences(filepath.Join(clone, "tests", "sources"))
	if err != nil {
		return []string{err.Error()}
	}
	var out []string
	for _, fn := range sortedKeys(f.Functions) {
		for _, p := range f.Functions[fn] {
			for _, c := range p.Candidates {
				if c.Form != "" || c.Lang == "go" || !slices.Contains(c.Roles, "reference") {
					continue
				}
				if slices.ContainsFunc(stored, func(r string) bool { return r == c.Name || strings.HasPrefix(r, c.Name+" ") }) {
					continue
				}
				out = append(out, fmt.Sprintf(`%s / %s: reference %s (%s) has no stored outputs: add a JSON file under tests/sources/ whose top-level "reference" is "%s <version> (<runtime>…)" next to its outputs`, fn, p.Part, c.Name, c.Lang, c.Name))
			}
		}
	}
	slices.Sort(out)
	return out
}

func storedReferences(dir string) ([]string, error) {
	var refs []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == dir {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || filepath.Ext(p) != ".json" {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // reads the files of the repository it is run in, as designed
		if err != nil {
			return err
		}
		var head struct {
			Reference string `json:"reference"`
		}
		if json.Unmarshal(b, &head) == nil && head.Reference != "" {
			refs = append(refs, head.Reference)
		}
		return nil
	})
	return refs, err
}
