// Package comments finds comments that name no source (launchpad docs/quality/coding.md section 10).
package comments

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ZhijieGears/devkit/go/internal/gearroot"
)

type comment struct {
	line int
	text string
}

var sources = []*regexp.Regexp{
	regexp.MustCompile(`https?://`),
	regexp.MustCompile(`\b(ISO|IEC|EN|GB|GB/T|GA|JIS|ANSI|ICAO|IATA|UPU|ITU|ITU-T|RFC|ECMA|W3C|WHATWG|IEEE|NIST|FIPS|PCI|EMVCo|SWIFT|BOE|RGV|PRADO|ETSI|IETF|OWASP|CVE|GS1|UNECE|CEN)\b(:|[\s/-]*[0-9A-Z])`),
	regexp.MustCompile(`\b(Orden|Real Decreto|Ley|Reglamento|Decreto|Regulation \(EU\)|Directive \(EU\))\b|\b([Aa]nnex|[Tt]able|[Ss]ection|§)\s*[0-9IVXL(]|\b([Aa]nnex|[Aa]ppendix)\s+[A-Z](\.\d|\b)`),
	regexp.MustCompile(`《[^》]+》|第\s*\d+\s*[号条节款表]|公安部|国务院|国家\p{Han}{2,8}局|\p{Han}\s*[〔\[［]\s*(19|20)\d\d\s*[〕\]］]\s*第?\s*\d+\s*号`),
	regexp.MustCompile(`\b[A-Za-z][\w+]*([-./+][\w+]+)+[ @]v?\d+\.\d+(\.\d+)?\b`),
	regexp.MustCompile(`\b[A-Z][\w+]*[ @]v?\d+\.\d+(\.\d+)?\b`),
	regexp.MustCompile(`\b[a-z][\w+]*(@v?\d+\.\d+|==\d+\.\d+|\sv\d+\.\d+|\s\d+\.\d+\.\d+)\b`),
	regexp.MustCompile(`\b(Java( SE)?|Python|Rust|Kotlin|Swift|Ruby|PHP|Perl|Lua|Scala|Dart|Erlang|Elixir|Haskell|OCaml|Zig|Julia|Fortran|COBOL|TypeScript|JavaScript|ECMAScript|Node\.js|C\+\+|C#) \d+\b`),
	regexp.MustCompile(`\d(\.\d+)?\s?(%|(ns|µs|us|ms|s|B|KiB|MiB|GiB|KB|MB|GB)\b)|×\s?\d|\d\s?×`),
	regexp.MustCompile(`\b[Ww]ikipedia\b`),
	regexp.MustCompile(`\((19|20)\d\d[),-]|\b(19|20)\d\d-\d\d-\d\d\b`),
}

// Equivalent is a comment that says why surviving mutants equal the original code (launchpad docs/quality/coding.md
// section 10): it names gremlins' operators and gives the reason, and gearcheck -mutate stops reporting those mutants
// on its line and the line below.
var Equivalent = regexp.MustCompile(`^equivalent mutant: ([A-Z_]+(?:, [A-Z_]+)*): \S`)

var directives = regexp.MustCompile(`^(go:|nolint|lint:|eslint-|@ts-|prettier-ignore|istanbul |c8 |<reference|noqa|type:|pragma|pylint:|mypy:|fmt: |ruff:|SAFETY:|# Safety|!|-\*-)`)

func named(text string) bool {
	if Equivalent.MatchString(text) {
		return true
	}
	for _, r := range sources {
		if r.MatchString(text) {
			return true
		}
	}
	return false
}

func Check(roots []string, w io.Writer) (int, error) {
	bad, total := 0, 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", "vendor", "target", "dist", "build", ".venv", "__pycache__":
					return filepath.SkipDir
				}
				return nil
			}
			cs, err := comments(p)
			if err != nil {
				return err
			}
			for _, c := range cs {
				total++
				if !named(c.text) && !citesRepoFile(p, c.text) {
					bad++
					if _, err := fmt.Fprintf(w, "%s:%d: comment names no source: %.80s\n", p, c.line, c.text); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return bad, err
		}
	}
	if bad > 0 {
		_, err := fmt.Fprintf(w, "%d of %d comments name no source. A comment states a fact from outside the code: name where it\n"+
			"comes from (a standard, a law, a URL, a library or tool with its version, a measured number with its unit),\n"+
			"or delete the comment when the code says it already (launchpad docs/quality/coding.md section 10).\n", bad, total)
		return bad, err
	}
	return 0, nil
}

// A file of the repository that is not code (the contract, stored reference outputs under tests/sources/, a data
// file, a document) holds facts from outside the code (launchpad docs/quality/coding.md section 10), so a comment
// may name it by its path from the root of the repository (the directory holding gear.yaml or .git) if it exists.
var repoPath = regexp.MustCompile(`(?:^|[\s(\[{"'` + "`" + `])((?:[\w.-]+/)+[\w.-]*\.\w+)`)

func citesRepoFile(file, text string) bool {
	root, err := gearroot.Find(filepath.Dir(file), "gear.yaml", ".git")
	if err != nil {
		return false
	}
	for _, m := range repoPath.FindAllStringSubmatch(text, -1) {
		p := m[1]
		if slices.Contains(strings.Split(p, "/"), "..") || code(p) {
			continue
		}
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

var slashComments = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs"}

func code(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".go" || ext == ".py" || slices.Contains(slashComments, ext)
}

func comments(p string) ([]comment, error) {
	ext := strings.ToLower(filepath.Ext(p))
	switch {
	case ext == ".go":
		return goComments(p)
	case ext == ".py":
		return scan(p, true)
	case slices.Contains(slashComments, ext):
		return scan(p, false)
	}
	return nil, nil
}

func goComments(p string) ([]comment, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if ast.IsGenerated(f) {
		return nil, nil
	}
	preamble := cgoPreamble(f)
	var out []comment
	for _, g := range f.Comments {
		if g == preamble {
			continue
		}
		var parts []string
		for _, c := range g.List {
			t := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"), "*/"))
			if !directives.MatchString(t) {
				parts = append(parts, t)
			}
		}
		if text := strings.TrimSpace(strings.Join(parts, " ")); text != "" {
			out = append(out, comment{fset.Position(g.Pos()).Line, text})
		}
	}
	return out, nil
}

// The comment right before import "C" is the cgo preamble: C code, not a comment (https://pkg.go.dev/cmd/cgo).
func cgoPreamble(f *ast.File) *ast.CommentGroup {
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			continue
		}
		for _, s := range g.Specs {
			is, ok := s.(*ast.ImportSpec)
			if !ok || is.Path.Value != `"C"` {
				continue
			}
			if is.Doc != nil {
				return is.Doc
			}
			if !g.Lparen.IsValid() {
				return g.Doc
			}
		}
	}
	return nil
}

func scan(p string, hash bool) ([]comment, error) {
	b, err := os.ReadFile(p) //nolint:gosec // reads the files of the repository it is run in, as designed
	if err != nil {
		return nil, err
	}
	src := string(b)
	if generated(src) {
		return nil, nil
	}
	var out []comment
	line, lastLine, lastAlone := 1, -1, false
	add := func(at int, text string, alone bool) {
		text = strings.TrimSpace(text)
		if directives.MatchString(text) || text == "" {
			return
		}
		if alone && lastAlone && at == lastLine+1 && len(out) > 0 {
			out[len(out)-1].text += " " + text
		} else {
			out = append(out, comment{at, text})
		}
		lastLine, lastAlone = at, alone
	}
	lineStart := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\n':
			line++
			lineStart = i + 1
		case c == '"' || c == '\'' || c == '`' && !hash:
			q := src[i : i+1]
			if hash && strings.HasPrefix(src[i:], strings.Repeat(q, 3)) {
				q = strings.Repeat(q, 3)
			}
			j := i + len(q)
			for j < len(src) && !strings.HasPrefix(src[j:], q) {
				switch src[j] {
				case '\\':
					j++
				case '\n':
					line++
					lineStart = j + 1
				}
				j++
			}
			i = j + len(q) - 1
		case hash && c == '#', !hash && strings.HasPrefix(src[i:], "//"):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			alone := strings.TrimSpace(src[lineStart:i]) == ""
			if !hash || line != 1 || !strings.HasPrefix(src[i:], "#!") {
				add(line, strings.TrimLeft(src[i:i+end], "/#!"), alone)
			}
			i += end - 1
		case !hash && strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				end = len(src) - i - 2
			}
			body := src[i+2 : i+2+end]
			var parts []string
			for _, l := range strings.Split(body, "\n") {
				parts = append(parts, strings.TrimLeft(strings.TrimSpace(l), "*! "))
			}
			add(line, strings.Join(parts, " "), false)
			line += strings.Count(body, "\n")
			i += end + 3
		}
	}
	return out, nil
}

func generated(src string) bool {
	sc := bufio.NewScanner(strings.NewReader(src))
	for n := 0; n < 5 && sc.Scan(); n++ {
		if t := sc.Text(); strings.Contains(t, "@generated") || strings.Contains(t, "DO NOT EDIT") {
			return true
		}
	}
	return false
}
