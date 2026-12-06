package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const gearkitModule = "github.com/ZhijieGears/gearkit/go"

// goAPI is the shape of each name of a Gear's Go API in launchpad's templates/gear/go/gear.go (launchpad
// docs/platform/gears.md section 7): one shape for every Gear, data-less ones taking the data directory and ignoring
// it, so launchpad registers each Gear the same way. Types print with their import paths, so the gearkit import may
// go by any name.
var goAPI = []struct{ name, shape string }{
	{"Manifest", "var []byte"},
	{"New", "func(string, " + gearkitModule + ".Config) (*Gear, *" + gearkitModule + ".Units, error)"},
	{"Open", "func(string, " + gearkitModule + ".Config) (net/http.Handler, error)"},
	{"Handler", "func(*Gear) (net/http.Handler, error)"},
}

// goAPIProblems compares the exported Go API of the package in dir (its non-test files) with goAPI.
func goAPIProblems(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	have := map[string]string{}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path) //nolint:gosec // reads the files of the repository it is run in, as designed
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		imports := map[string]string{}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			name := p[strings.LastIndex(p, "/")+1:]
			if p == gearkitModule {
				name = "gearkit"
			}
			if im.Name != nil {
				name = im.Name.Name
			}
			imports[name] = p
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					have[d.Name.Name] = typeString(d.Type, imports)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if v, ok := s.(*ast.ValueSpec); ok && d.Tok == token.VAR {
						for _, n := range v.Names {
							have[n.Name] = "var " + typeString(v.Type, imports)
						}
					}
				}
			}
		}
	}
	var out []string
	for _, w := range goAPI {
		got, ok := have[w.name]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("no exported %s: want %s (launchpad templates/gear/go/gear.go)", w.name, w.shape))
		case got != w.shape:
			out = append(out, fmt.Sprintf("%s is %s, want %s (launchpad templates/gear/go/gear.go)", w.name, got, w.shape))
		}
	}
	return out, nil
}

func typeString(e ast.Expr, imports map[string]string) string {
	switch e := e.(type) {
	case nil:
		return "?"
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return "*" + typeString(e.X, imports)
	case *ast.ArrayType:
		return "[]" + typeString(e.Elt, imports)
	case *ast.SelectorExpr:
		x, _ := e.X.(*ast.Ident)
		if x == nil {
			return "?"
		}
		p, ok := imports[x.Name]
		if !ok {
			p = x.Name
		}
		return p + "." + e.Sel.Name
	case *ast.FuncType:
		s := "func(" + strings.Join(fieldTypes(e.Params, imports), ", ") + ")"
		res := fieldTypes(e.Results, imports)
		switch {
		case len(res) == 1 && (e.Results.List[0].Names == nil):
			s += " " + res[0]
		case len(res) > 0:
			s += " (" + strings.Join(res, ", ") + ")"
		}
		return s
	default:
		return fmt.Sprintf("%T", e)
	}
}

func fieldTypes(fl *ast.FieldList, imports map[string]string) []string {
	if fl == nil {
		return nil
	}
	var out []string
	for _, f := range fl.List {
		n := max(1, len(f.Names))
		out = append(out, slices.Repeat([]string{typeString(f.Type, imports)}, n)...)
	}
	return out
}

func goAPIStep() error {
	problems, err := goAPIProblems(".")
	if err != nil {
		return err
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		return failure(fmt.Sprintf("%d names of the Go API differ from the template", len(problems)))
	}
	return nil
}
