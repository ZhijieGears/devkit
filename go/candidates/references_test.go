package candidates

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const referenced = `lang: go
functions:
  读取:
    - part: xlsx
      status: 进行中
      candidates:
        - {own: true, lang: go}
        - {name: calamine, project: https://example.com/calamine, lang: rust, roles: [measured, reference]}
        - {name: openpyxl, project: https://example.com/openpyxl, lang: python, roles: [reference]}
        - {name: excelize, project: https://example.com/excelize, lang: go, roles: [reference]}
        - {name: zint, project: https://example.com/zint, lang: c, roles: [measured]}
        - {name: oletools, project: https://example.com/oletools, lang: python, roles: [reference]}
        - {name: Apache POI, project: https://example.com/poi, lang: java, roles: [reference]}
`

func writeSource(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, "tests", "sources", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReferencesInOtherLanguagesHaveStoredOutputs(t *testing.T) {
	dir := writeClone(t, referenced, "")
	writeSource(t, dir, "calamine-read-xlsx.json", `{"reference": "calamine 0.39.0 (Rust 1.99.1)", "cases": 3, "entries": []}`)
	writeSource(t, dir, "oletools/sanitize.json", `{"reference": "oletools 0.60.2 (CPython 3.15.0)", "entries": []}`)
	writeSource(t, dir, "poi.json", `{"reference": "Apache POI-ooxml 5.4.0", "entries": []}`)
	writeSource(t, dir, "list.json", `[{"reference": "openpyxl 3.1.5"}]`)
	writeSource(t, dir, "notes.txt", `openpyxl 3.1.5`)
	f, errs := Read(dir, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	got := f.MissingReferenceOutputs(dir)
	want := []string{
		`读取 / xlsx: reference Apache POI (java) has no stored outputs: add a JSON file under tests/sources/ whose top-level "reference" is "Apache POI <version> (<runtime>…)" next to its outputs`,
		`读取 / xlsx: reference openpyxl (python) has no stored outputs: add a JSON file under tests/sources/ whose top-level "reference" is "openpyxl <version> (<runtime>…)" next to its outputs`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

func TestNoReferencesNoSourcesDirectory(t *testing.T) {
	dir := writeClone(t, good, "")
	f, errs := Read(dir, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := f.MissingReferenceOutputs(dir); len(got) != 0 {
		t.Errorf("got %q", got)
	}
}
