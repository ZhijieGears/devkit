package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name        string
		files       []string
		hasContract bool
		want        scope
	}{
		{"everything changed", nil, true, scope{contract: true, deps: true, bench: true}},
		{"everything, no contract", nil, false, scope{deps: true, bench: true}},
		{"code only", []string{"ops/a.go", "README.md"}, true, scope{}},
		{"nothing", []string{}, true, scope{}},
		{"contract", []string{"contract/openapi.yaml"}, true, scope{contract: true}},
		{"generated code", []string{"gen/oas_x_gen.go"}, true, scope{contract: true}},
		{"the bench module's dependencies", []string{"bench/go.sum"}, true, scope{contract: true, deps: true, bench: true}},
		{"a candidate's program", []string{"bench/compare/parts.go"}, false, scope{bench: true}},
		{"the candidates' record", []string{"candidates.yaml"}, true, scope{bench: true}},
		{"a file merely named like the record", []string{"docs/candidates.yaml"}, true, scope{}},
		{"a module's dependencies", []string{"cmd/x/go.mod"}, true, scope{contract: true, deps: true}},
		{"dependencies, no contract", []string{"go/go.mod"}, false, scope{deps: true}},
		{"a file merely named like one", []string{"ops/go.mod.go"}, true, scope{}},
	} {
		if got := plan(c.files, c.hasContract); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestLicenses(t *testing.T) {
	entries, err := parseLicenses(strings.NewReader("# comment\n\nexample.com/a v1.2.1 MIT-0\nexample.com/b v0.1.0 GPL-3.0\n"))
	if err != nil {
		t.Fatal(err)
	}
	versions := func(m map[string]string) func(string) string { return func(mod string) string { return m[mod] } }
	allowed := []string{"MIT-0"}
	got, err := ignored(entries, allowed, versions(map[string]string{"example.com/a": "v1.2.1"}))
	if err != nil || !slices.Equal(got, []string{"example.com/a"}) {
		t.Errorf("checked version: %v %v", got, err)
	}
	if _, err := ignored(entries, allowed, versions(map[string]string{"example.com/a": "v1.3.0"})); err == nil || !strings.Contains(err.Error(), "check its license again") {
		t.Errorf("another version: %v", err)
	}
	if _, err := ignored(entries, allowed, versions(map[string]string{"example.com/b": "v0.1.0"})); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("a license not allowed: %v", err)
	}
	if _, err := parseLicenses(strings.NewReader("example.com/a v1\n")); err == nil {
		t.Error("a line without its license was accepted")
	}
}

func TestEmbeddedLicensesParse(t *testing.T) {
	if _, err := parseLicenses(strings.NewReader(string(licensesTxt))); err != nil {
		t.Fatal(err)
	}
}

func TestStepsOfAPushToMain(t *testing.T) {
	t.Chdir(t.TempDir())
	git := func(args ...string) string {
		t.Helper()
		s, err := out(".", "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	write := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	for _, f := range []string{"go.mod", "ops/a.go", "bench/go.mod", "bench/compare/c.go", "candidates.yaml"} {
		write(f)
	}
	git("add", ".")
	git("commit", "-qm", "first")
	before := git("rev-parse", "HEAD")
	steps := func(change ...string) scope {
		t.Helper()
		for _, f := range change {
			write(f + ".new")
		}
		git("add", ".")
		git("commit", "-qm", "change")
		files, err := changedFiles(false, before)
		if err != nil {
			t.Fatal(err)
		}
		before = git("rev-parse", "HEAD")
		return plan(files, false)
	}
	if files, err := changedFiles(false, before); err != nil || files == nil || len(files) != 0 {
		t.Errorf("nothing changed: %v %v", files, err)
	}
	if s := steps("ops/b.go"); s != (scope{}) {
		t.Errorf("the Gear's code: %+v", s)
	}
	if s := steps("bench/compare/d.go"); s != (scope{bench: true}) {
		t.Errorf("a candidate's code: %+v", s)
	}
	if err := os.WriteFile("candidates.yaml", []byte("lang: go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := steps(); s != (scope{bench: true}) {
		t.Errorf("candidates.yaml: %+v", s)
	}
	if err := os.WriteFile("go.sum", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s := steps(); s != (scope{deps: true}) {
		t.Errorf("go.sum: %+v", s)
	}
	for _, rev := range []string{"0000000000000000000000000000000000000000", "1234567890abcdef1234567890abcdef12345678"} {
		if files, err := changedFiles(false, rev); err != nil || files != nil {
			t.Errorf("a first push or a force-push (%s): %v %v", rev, files, err)
		}
	}
}
