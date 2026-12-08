package candidates

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const manifest = `name: g
data:
  - name: tzdb
  - name: holidays-country-CN
  - name: holidays-country-DE
  - name: text-common
  - name: text-lang-zh-Hant
  - name: text-lang-de
  - name: dbip-country-lite
provided:
  - name: iso3166-1
    format: 1
`

func writeClone(t *testing.T, candidatesYAML, gearYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(candidatesYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if gearYAML != "" {
		if err := os.WriteFile(filepath.Join(dir, "gear.yaml"), []byte(gearYAML), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTables(t *testing.T) {
	dir := writeClone(t, good, manifest)
	tables, err := Tables(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Table{
		"tzdb":              {},
		"holidays":          {Countries: []string{"CN", "DE"}},
		"text":              {Langs: []string{"de", "zh-Hant"}},
		"dbip-country-lite": {},
		"iso3166-1":         {Provided: true},
	}
	if !reflect.DeepEqual(tables, want) {
		t.Errorf("tables: %+v", tables)
	}
}

func TestPartData(t *testing.T) {
	const parts = `lang: go
functions:
  读取:
  - part: 时区
    status: 进行中
    data: [tzdb]
  - part: 假日
    status: 进行中
    data: [holidays, text]
  - part: 地址
    status: 进行中
    data: [dbip-country-lite]
  - part: 国家代码
    status: 已选定
    provided: 由项目提供
    data: [iso3166-1]
`
	if _, errs := Read(writeClone(t, parts, manifest), nil); len(errs) != 0 {
		t.Errorf("every table named by a part: %v", errs)
	}
	unknown := strings.Replace(parts, "[tzdb]", "[tzdb, units]", 1)
	if _, errs := Read(writeClone(t, unknown, manifest), nil); !strings.Contains(strings.Join(errs, "\n"), `"units"`) {
		t.Errorf("a part naming a table gear.yaml lacks: %q", errs)
	}
	unclaimed := strings.Replace(parts, "    data: [tzdb]\n", "", 1)
	if _, errs := Read(writeClone(t, unclaimed, manifest), nil); !strings.Contains(strings.Join(errs, "\n"), `"tzdb"`) {
		t.Errorf("a table no part names: %q", errs)
	}
	if _, errs := Read(writeClone(t, good, ""), nil); len(errs) != 0 {
		t.Errorf("no gear.yaml, no data: %v", errs)
	}
}
