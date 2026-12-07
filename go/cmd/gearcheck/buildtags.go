package main

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Tags the Go toolchain sets itself (go help buildconstraint, Go 1.27.4); with the GOOS and GOARCH values of
// go tool dist list they need no declaration.
var toolchainTags = []string{"cgo", "gc", "gccgo", "unix", "race", "msan", "asan", "ignore"}

func toolchainTag(tag string, platform []string) bool {
	return slices.Contains(toolchainTags, tag) || slices.Contains(platform, tag) ||
		strings.HasPrefix(tag, "go1.") || strings.HasPrefix(tag, "goexperiment.")
}

func usedBuildTags(files map[string]string, platform []string) ([]string, error) {
	var used []string
	add := func(tag string) {
		if !toolchainTag(tag, platform) && !slices.Contains(used, tag) {
			used = append(used, tag)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := parser.ParseFile(token.NewFileSet(), name, files[name], parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, g := range f.Comments {
			if g.Pos() > f.Package {
				break
			}
			for _, c := range g.List {
				if !constraint.IsGoBuild(c.Text) {
					continue
				}
				expr, err := constraint.Parse(c.Text)
				if err != nil {
					return nil, fmt.Errorf("%s: %s: %w", name, c.Text, err)
				}
				expr.Eval(func(tag string) bool { add(tag); return true })
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			ix, ok := n.(*ast.IndexExpr)
			if !ok {
				return true
			}
			sel, ok := ix.X.(*ast.SelectorExpr)
			lit, isLit := ix.Index.(*ast.BasicLit)
			if ok && isLit && lit.Kind == token.STRING && sel.Sel.Name == "Built" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "casejson" {
					if tag, err := strconv.Unquote(lit.Value); err == nil {
						add(tag)
					}
				}
			}
			return true
		})
	}
	slices.Sort(used)
	return used, nil
}

func buildTagProblems(declared, used []string) []string {
	var out []string
	for _, t := range used {
		if !slices.Contains(declared, t) {
			out = append(out, fmt.Sprintf("build tag %s is used in the code but not declared in gear.yaml build_tags", t))
		}
	}
	for _, t := range declared {
		if !slices.Contains(used, t) {
			out = append(out, fmt.Sprintf("build tag %s is declared in gear.yaml build_tags but no code uses it", t))
		}
	}
	slices.Sort(out)
	return out
}

func declaredBuildTags() ([]string, error) {
	b, err := os.ReadFile("gear.yaml")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m struct {
		BuildTags []string `yaml:"build_tags"`
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("gear.yaml: %w", err)
	}
	return m.BuildTags, nil
}

func buildTagStep(declared []string) func() error {
	return func() error {
		s, err := out(".", "git", "ls-files", "-co", "--exclude-standard", "--", "*.go")
		if err != nil {
			return err
		}
		files := map[string]string{}
		for _, p := range lines(s) {
			if strings.HasPrefix(p, "gen/") {
				continue
			}
			b, err := os.ReadFile(filepath.FromSlash(p)) //nolint:gosec // reads the files of the repository it is run in, as designed
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return err
			}
			files[p] = string(b)
		}
		dist, err := out(".", "go", "tool", "dist", "list")
		if err != nil {
			return err
		}
		var platform []string
		for _, l := range lines(dist) {
			platform = append(platform, strings.Split(l, "/")...)
		}
		used, err := usedBuildTags(files, platform)
		if err != nil {
			return failure(err.Error())
		}
		problems := buildTagProblems(declared, used)
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			return failure(fmt.Sprintf("%d build tags do not match gear.yaml build_tags", len(problems)))
		}
		return nil
	}
}
