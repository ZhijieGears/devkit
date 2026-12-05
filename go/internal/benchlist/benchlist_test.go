package benchlist

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ZhijieGears/devkit/go/candidates"
)

func TestMissing(t *testing.T) {
	dir := t.TempDir()
	doc := "lang: go\nfunctions:\n  f:\n    - part: a\n      status: 进行中\n      candidates:\n        - {own: true, lang: go}\n        - {name: lib, project: https://x, version: v1, lang: go, license: MIT, cases: 1/1}\n"
	if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	f, errs := candidates.Read(dir, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	listed, err := Parse(strings.NewReader("a\t0\t自己写\town\na\t1\tlib\tlib\na\t2\tother\tother\nb\t0\t自己写\town\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := Missing(f, listed)
	want := []string{
		`bench/list prints "other" in part "a", which candidates.yaml does not list there`,
		`bench/list prints part "b", which candidates.yaml does not have`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
