package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const templateAPI = `package g

import (
	_ "embed"
	"net/http"

	gk "github.com/ZhijieGears/gearkit/go"
)

//go:embed gear.yaml
var Manifest []byte

type Gear struct{}

func New(dataDir string, c gk.Config) (*Gear, *gk.Units, error) { return nil, nil, nil }

func Open(dataDir string, c gk.Config) (http.Handler, error) { return nil, nil }

func Handler(g *Gear) (http.Handler, error) { return nil, nil }
`

func apiOf(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gear.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gear_test.go"), []byte("package g\n\nfunc New() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := goAPIProblems(dir)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Every Gear's New, Open, Handler and Manifest have the template's shapes (launchpad docs/platform/gears.md
// section 7), data-less Gears too, so launchpad registers each Gear the same way.
func TestGoAPIMatchesTheTemplate(t *testing.T) {
	if got := apiOf(t, templateAPI); len(got) != 0 {
		t.Errorf("the template's shapes, gearkit under another name: %q", got)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"New without data": {
			"func New(dataDir string, c gk.Config) (*Gear, *gk.Units, error) { return nil, nil, nil }", "func New() *Gear { return nil }",
			"New is func() *Gear, want func(string, github.com/ZhijieGears/gearkit/go.Config) (*Gear, *github.com/ZhijieGears/gearkit/go.Units, error)",
		},
		"no Open": {
			"func Open(dataDir string, c gk.Config) (http.Handler, error) { return nil, nil }", "",
			"no exported Open: want func(string, github.com/ZhijieGears/gearkit/go.Config) (net/http.Handler, error)",
		},
		"no Handler": {
			"func Handler(g *Gear) (http.Handler, error) { return nil, nil }", "",
			"no exported Handler: want func(*Gear) (net/http.Handler, error)",
		},
		"Manifest a string": {"var Manifest []byte", "var Manifest string", "Manifest is var string, want var []byte"},
		"Handler a method": {
			"func Handler(g *Gear) (http.Handler, error) { return nil, nil }", "func (g *Gear) Handler() (http.Handler, error) { return nil, nil }",
			"no exported Handler",
		},
	} {
		src := strings.Replace(templateAPI, tc.from, tc.to, 1)
		if got := apiOf(t, src); !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, tc.want) }) {
			t.Errorf("%s: %q does not mention %q", name, got, tc.want)
		}
	}
}
