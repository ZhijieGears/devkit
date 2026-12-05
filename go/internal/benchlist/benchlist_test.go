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
	doc := "lang: go\nfunctions:\n  f:\n    - part: a\n      status: 进行中\n      candidates:\n        - {own: true, lang: go}\n        - {name: lib, project: https://x, version: v1, lang: go, license: MIT}\n"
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
	native := []Native{{Part: "a", Candidate: "lib", Run: []string{"x"}}, {Part: "a", Candidate: "ruby", Run: []string{"x"}}}
	got := Missing(f, Listed{Go: listed, Native: native})
	want := []string{
		`"lib" in part "a" is in both bench/list and bench/native.yaml: one entry is measured one way`,
		`bench/list prints "other" in part "a", which candidates.yaml does not list there`,
		`bench/list prints part "b", which candidates.yaml does not have`,
		`bench/native.yaml lists "ruby" in part "a", which candidates.yaml does not list there`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestReadNative(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bench"), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "bench", "native.yaml"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("- {part: a, candidate: qrcode, dir: lang/rust, run: [sh, native.sh]}\n- {part: b, candidate: x, run: [./x]}\n")
	got, err := ReadNative(dir, []string{"a"})
	if err != nil || len(got) != 1 || got[0].Dir != "lang/rust" || !slices.Equal(got[0].Run, []string{"sh", "native.sh"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"- {part: a, candidate: x}\n", "- {part: a, candidate: x, run: [y], dir: ../up}\n", "- {part: a, candidate: x, run: [y], cmd: z}\n"} {
		write(bad)
		if _, err := ReadNative(dir, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
