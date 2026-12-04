package main

import (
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
		{"everything changed", nil, true, scope{contract: true, deps: true}},
		{"everything, no contract", nil, false, scope{deps: true}},
		{"code only", []string{"ops/a.go", "README.md"}, true, scope{}},
		{"nothing", []string{}, true, scope{}},
		{"contract", []string{"contract/openapi.yaml"}, true, scope{contract: true}},
		{"generated code", []string{"gen/oas_x_gen.go"}, true, scope{contract: true}},
		{"a module's dependencies", []string{"bench/go.sum"}, true, scope{contract: true, deps: true}},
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
