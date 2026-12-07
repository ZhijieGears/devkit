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

// MissingReferenceOutputs lists the reference candidates whose outputs are not kept under tests/sources/: a
// differential check against another runtime is kept as the reference's stored outputs, which the tests compare
// with (launchpad docs/platform/gears.md section 2.4). A Go reference runs in the correctness test and needs none; a
// lang data reference is a standard's table, an external source the cases' source fields already name. A file names
// its reference in the top-level header "reference": {"name", "version", "runtime", "settings" (optional)}, as diff
// and template write it; name equals the candidate's name exactly.
func (f *File) MissingReferenceOutputs(clone string) []string {
	headers, err := referenceHeaders(clone)
	if err != nil {
		return []string{err.Error()}
	}
	var out []string
	for _, fn := range sortedKeys(f.Functions) {
		for _, p := range f.Functions[fn] {
			for _, c := range p.Candidates {
				if c.Form != "" || c.Lang == "go" || c.Lang == "data" || !slices.Contains(c.Roles, "reference") {
					continue
				}
				if problem := storedOutputs(headers, c.Name); problem != "" {
					out = append(out, fmt.Sprintf("%s / %s: reference %s (%s) has no stored outputs: %s", fn, p.Part, c.Name, c.Lang, problem))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

const headerShape = `"reference": {"name": "%s", "version": "<version>", "runtime": "<runtime and version>", "settings": "<optional>"}`

type referenceHeader struct {
	file                   string
	text                   string
	name, version, runtime string
}

func storedOutputs(headers []referenceHeader, name string) string {
	var problems []string
	for _, h := range headers {
		switch {
		case h.name == name && h.version != "" && h.runtime != "":
			return ""
		case h.name == name:
			var lacks []string
			if h.version == "" {
				lacks = append(lacks, "reference.version")
			}
			if h.runtime == "" {
				lacks = append(lacks, "reference.runtime")
			}
			problems = append(problems, h.file+" lacks "+strings.Join(lacks, " and "))
		case h.text == name || strings.HasPrefix(h.text, name+" "):
			problems = append(problems, h.file+" names it in a string; write the header as an object "+fmt.Sprintf(headerShape, name))
		}
	}
	if len(problems) > 0 {
		return strings.Join(problems, "; ")
	}
	return "add a JSON file under tests/sources/ with its outputs and the top-level header " + fmt.Sprintf(headerShape, name)
}

func referenceHeaders(clone string) ([]referenceHeader, error) {
	dir := filepath.Join(clone, "tests", "sources")
	var out []referenceHeader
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
		var top struct {
			Reference json.RawMessage `json:"reference"`
		}
		if json.Unmarshal(b, &top) != nil || top.Reference == nil {
			return nil
		}
		rel, err := filepath.Rel(clone, p)
		if err != nil {
			return err
		}
		h := referenceHeader{file: filepath.ToSlash(rel)}
		var obj struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Runtime string `json:"runtime"`
		}
		if json.Unmarshal(top.Reference, &obj) == nil {
			h.name, h.version, h.runtime = obj.Name, obj.Version, obj.Runtime
		} else if json.Unmarshal(top.Reference, &h.text) != nil {
			return nil
		}
		out = append(out, h)
		return nil
	})
	return out, err
}
