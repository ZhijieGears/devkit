package main

import (
	"slices"
	"strings"
	"testing"
)

var platform = []string{"linux", "windows", "amd64", "arm64", "wasm"}

func TestBuildTagsUsedByTheGear(t *testing.T) {
	files := map[string]string{
		"ops/heic_on.go":    "//go:build heic\n\npackage ops\n",
		"ops/heic_off.go":   "//go:build !heic\n\npackage ops\n",
		"ops/simd.go":       "//go:build (amd64 || arm64) && !purego && cgo && go1.27 && gc && unix && !race\n\npackage ops\n",
		"heic_test.go":      "//go:build heic\n\npackage image\n\nfunc init() { casejson.Built[\"heic\"] = true }\n",
		"bench/cases/a.go":  "package cases\n\nfunc init() { casejson.Built[\"avif\"] = true }\n",
		"tools/gen.go":      "//go:build ignore\n\npackage main\n",
		"ops/comment.go":    "package ops\n\n// a later //go:build jxl line is not a constraint\nvar s = `casejson.Built[x]`\n",
		"ops/experiment.go": "//go:build goexperiment.greenteagc\n\npackage ops\n",
	}
	got, err := usedBuildTags(files, platform)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"avif", "heic", "purego"}; !slices.Equal(got, want) {
		t.Errorf("used tags %v, want %v", got, want)
	}
	if _, err := usedBuildTags(map[string]string{"a.go": "//go:build heic &&\n\npackage a\n"}, platform); err == nil {
		t.Error("a broken constraint was accepted")
	}
}

func TestBuildTagsMatchTheDeclaration(t *testing.T) {
	problems := buildTagProblems([]string{"heic", "jxl"}, []string{"avif", "heic"})
	want := []string{
		"build tag avif is used in the code but not declared in gear.yaml build_tags",
		"build tag jxl is declared in gear.yaml build_tags but no code uses it",
	}
	if !slices.Equal(problems, want) {
		t.Errorf("problems %q, want %q", problems, want)
	}
	if p := buildTagProblems(nil, nil); len(p) != 0 {
		t.Errorf("no tags: %q", p)
	}
}

func TestRunsPerBuildTag(t *testing.T) {
	if got := strings.Join(testArgs(true, "heic"), " "); got != "test -count=1 -race -tags heic ./..." {
		t.Errorf("tests with a tag: %s", got)
	}
	if got := strings.Join(testArgs(false, ""), " "); got != "test -count=1 ./..." {
		t.Errorf("the normal tests: %s", got)
	}
	if got := strings.Join(lintArgs("/c.yml", "heic"), " "); got != "run -c /c.yml --build-tags heic ./..." {
		t.Errorf("lint with a tag: %s", got)
	}
	if got := strings.Join(lintArgs("/c.yml", ""), " "); got != "run -c /c.yml ./..." {
		t.Errorf("the normal lint: %s", got)
	}
}
