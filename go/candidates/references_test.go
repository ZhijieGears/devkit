package candidates

import (
	"fmt"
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
        - {name: zint, project: https://example.com/zint, lang: c, roles: [measured, reference]}
        - {name: oletools, project: https://example.com/oletools, lang: python, roles: [reference]}
        - {name: Apache POI, project: https://example.com/poi, lang: java, roles: [reference]}
        - {name: GS1 TDS 2.3 tables, project: https://example.com/tds, lang: data, roles: [reference]}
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
	writeSource(t, dir, "calamine-read-xlsx.json", `{"reference": {"name": "calamine", "version": "0.39.0", "runtime": "Rust 1.99.1"}, "entries": []}`)
	writeSource(t, dir, "oletools/sanitize.json", `{"reference": {"name": "oletools", "version": "0.60.2", "runtime": "CPython 3.15.0", "settings": "oleid"}, "entries": []}`)
	writeSource(t, dir, "poi.json", `{"reference": {"name": "Apache POI-ooxml", "version": "5.4.0", "runtime": "Java 25"}}`)
	writeSource(t, dir, "openpyxl.json", `{"reference": "openpyxl 3.1.5 (CPython 3.15.0)", "entries": []}`)
	writeSource(t, dir, "list.json", `[{"reference": {"name": "openpyxl"}}]`)
	writeSource(t, dir, "zint.json", `{"reference": {"name": "zint", "version": "2.16.0"}}`)
	f, errs := Read(dir, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	got := f.MissingReferenceOutputs(dir)
	hint := `: add a JSON file under tests/sources/ with its outputs and the top-level header "reference": {"name": "%s", "version": "<version>", "runtime": "<runtime and version>", "settings": "<optional>"}`
	want := []string{
		"读取 / xlsx: reference Apache POI (java) has no stored outputs" + fmt.Sprintf(hint, "Apache POI"),
		"读取 / xlsx: reference openpyxl (python) has no stored outputs: tests/sources/openpyxl.json names it in a string; write the header as an object" + fmt.Sprintf(hint[len(": add a JSON file under tests/sources/ with its outputs and the top-level header"):], "openpyxl"),
		"读取 / xlsx: reference zint (c) has no stored outputs: tests/sources/zint.json lacks reference.runtime",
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
