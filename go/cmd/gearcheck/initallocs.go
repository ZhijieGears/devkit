package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Limits on what a package may allocate while it initialises (launchpad docs/platform/performance.md section 2).
// Measured with Go 1.27.4 GODEBUG=inittrace=1: errors.New with a constant allocates nothing (static), the
// smallest package-level regexp.MustCompile(`\s`) 808 B in 11 allocs, a one-entry map literal about 340 B.
// ogen v1.27.0's gen/ builds at init one map of allowed headers per operation (about 340 B) and compiles every
// pattern of the contract (`^[A-Z]{2}$` about 2.9 KiB, `^#[0-9A-Fa-f]{6}$` about 4.5 KiB), and has no option to
// defer either (gen/_template/globals.tmpl): fuzzymatch's gen, 6 operations, 2048 B; identifier's, 17 operations
// and one pattern, 8656 B; barcode's, 2 operations and one pattern, 5536 B.
//
// Packages outside the Gear (not its own, not the gen code of a Gear) may allocate up to 16 KiB each without an
// exemption, and 1 MiB together, exempted or not (launchpad docs/platform/performance.md section 2): Go 1.27.4's own
// unicode takes 13 KiB, shopspring/decimal 16640 B (identifier, 2026-12), so 16 KiB passes small tables and flags
// the packages that build big ones.
const (
	initThirdParty    = 16 << 10
	initThirdPartyAll = 1 << 20
	initLimit         = 256
	initPerOperation  = 512
	initPerPattern    = 8 << 10
	initAllocationsTx = "init-allocations.txt"
)

var initLine = regexp.MustCompile(`^init (\S+) @\S+ ms, \S+ ms clock, (\d+) bytes, (\d+) allocs$`)

type initAlloc struct {
	pkg           string
	bytes, allocs int64
}

func parseInitTrace(r io.Reader) ([]initAlloc, error) {
	var out []initAlloc
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		m := initLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		b, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			return nil, err
		}
		a, err := strconv.ParseInt(m[3], 10, 64)
		if err != nil {
			return nil, err
		}
		out = append(out, initAlloc{m[1], b, a})
	}
	return out, sc.Err()
}

type exemption struct {
	pkg    string
	most   int64
	reason string
}

var sizeUnits = []struct {
	unit string
	mul  int64
}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"B", 1}}

func parseSize(s string) (int64, bool) {
	for _, u := range sizeUnits {
		if n, ok := strings.CutSuffix(s, u.unit); ok {
			v, err := strconv.ParseInt(n, 10, 64)
			if err != nil || v < 0 {
				return 0, false
			}
			return v * u.mul, true
		}
	}
	return 0, false
}

func parseExemptions(name string, r io.Reader) ([]exemption, error) {
	var out []exemption
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			return nil, fmt.Errorf("%s line %d: want package, the most it may allocate (e.g. 64KiB) and the reason", name, n)
		}
		most, ok := parseSize(f[1])
		if !ok {
			return nil, fmt.Errorf("%s line %d: %q is not a size such as 512B, 64KiB or 2MiB", name, n, f[1])
		}
		out = append(out, exemption{f[0], most, strings.Join(f[2:], " ")})
	}
	return out, sc.Err()
}

func standard(pkg string) bool {
	first, _, _ := strings.Cut(pkg, "/")
	return !strings.Contains(first, ".")
}

func ownPackage(pkg, module string) bool { return pkg == module || strings.HasPrefix(pkg, module+"/") }

func judgeInit(allocs []initAlloc, module string, gens map[string]contractShape, shared, gear []exemption) []string {
	exempt := map[string]exemption{}
	for _, e := range slices.Concat(shared, gear) {
		exempt[e.pkg] = e
	}
	used := map[string]bool{}
	var out []string
	var third []initAlloc
	var thirdTotal int64
	for _, a := range allocs {
		c, gen := gens[a.pkg]
		switch {
		case ownPackage(a.pkg, module):
			limit := int64(initLimit)
			if gen {
				limit = c.limit()
			}
			if a.bytes > limit {
				out = append(out, fmt.Sprintf("%s allocates %d B in %d allocs at init, above its limit of %d B: build it in a load unit instead (launchpad docs/platform/performance.md section 2)", a.pkg, a.bytes, a.allocs, limit))
			}
		case gen:
			if a.bytes > c.limit() {
				out = append(out, fmt.Sprintf("%s allocates %d B in %d allocs at init, above the %d B its Gear's contract allows (%d operations, %d patterns): build it in a load unit instead (launchpad docs/platform/performance.md section 2)", a.pkg, a.bytes, a.allocs, c.limit(), c.operations, c.patterns))
			}
		case standard(a.pkg):
		case a.bytes <= initThirdParty:
			third, thirdTotal = append(third, a), thirdTotal+a.bytes
		default:
			third, thirdTotal = append(third, a), thirdTotal+a.bytes
			e, ok := exempt[a.pkg]
			used[a.pkg] = ok
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("%s allocates %d B in %d allocs at init, above %d B: replace it, or give the reason in %s (the maintainer decides)", a.pkg, a.bytes, a.allocs, initThirdParty, initAllocationsTx))
			case a.bytes > e.most:
				out = append(out, fmt.Sprintf("%s allocates %d B at init, more than the %d B its exemption allows: review the reason again", a.pkg, a.bytes, e.most))
			}
		}
	}
	if thirdTotal > initThirdPartyAll {
		slices.SortStableFunc(third, func(a, b initAlloc) int { return int(b.bytes - a.bytes) })
		var biggest []string
		for _, a := range third[:min(3, len(third))] {
			biggest = append(biggest, fmt.Sprintf("%s %d B", a.pkg, a.bytes))
		}
		out = append(out, fmt.Sprintf("packages outside the Gear allocate %d B at init together, above %d B: replace the biggest (%s)", thirdTotal, initThirdPartyAll, strings.Join(biggest, ", ")))
	}
	for _, e := range gear {
		switch {
		case ownPackage(e.pkg, module):
			out = append(out, fmt.Sprintf("%s: %s is the Gear's own package; its own packages cannot be exempted", initAllocationsTx, e.pkg))
		case !used[e.pkg]:
			out = append(out, fmt.Sprintf("%s: %s no longer allocates more than %d B at init (or is gone): remove its line", initAllocationsTx, e.pkg, initThirdParty))
		}
	}
	return out
}

type contractShape struct {
	operations, patterns int
}

func (c contractShape) limit() int64 {
	return initLimit + int64(c.operations)*initPerOperation + int64(c.patterns)*initPerPattern
}

func neededGens(manifest []byte, moduleDir func(module string) (string, bool)) (map[string]contractShape, error) {
	var m struct {
		Needs []struct {
			Gear  string `yaml:"gear"`
			Major int    `yaml:"major"`
		} `yaml:"needs"`
	}
	if err := yaml.Load(manifest, &m); err != nil {
		return nil, fmt.Errorf("gear.yaml: %w", err)
	}
	out := map[string]contractShape{}
	for _, n := range m.Needs {
		module := "github.com/ZhijieGears/" + n.Gear
		if n.Major >= 2 {
			module += fmt.Sprintf("/v%d", n.Major)
		}
		dir, ok := moduleDir(module)
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "contract", "openapi.yaml")) //nolint:gosec // reads a needed Gear's contract in the module cache, as designed
		if err != nil {
			return nil, fmt.Errorf("the contract of %s, which gear.yaml needs: %w", module, err)
		}
		c, err := shape(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", module, err)
		}
		out[module+"/gen"] = c
	}
	return out, nil
}

func (c *contractShape) walk(n *yaml.Node, patterns map[string]bool) {
	if n.Kind != yaml.MappingNode {
		for _, k := range n.Content {
			c.walk(k, patterns)
		}
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i].Value, n.Content[i+1]
		switch {
		case dataKeys[k] || strings.HasPrefix(k, "x-"):
			continue
		case k == "pattern" && v.Kind == yaml.ScalarNode:
			patterns[v.Value] = true
		case k == "patternProperties" && v.Kind == yaml.MappingNode:
			for j := 0; j < len(v.Content); j += 2 {
				patterns[v.Content[j].Value] = true
			}
		}
		c.walk(v, patterns)
	}
}

// shape counts the contract's operations and its distinct patterns, which ogen v1.27.0 compiles once each.
func shape(doc []byte) (contractShape, error) {
	var c contractShape
	var paths struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Load(doc, &paths); err != nil {
		return c, fmt.Errorf("contract/openapi.yaml: %w", err)
	}
	for _, item := range paths.Paths {
		for method := range item {
			switch method {
			case "get", "put", "post", "delete", "options", "head", "patch", "trace":
				c.operations++
			}
		}
	}
	var n yaml.Node
	if err := yaml.Load(doc, &n); err != nil {
		return c, fmt.Errorf("contract/openapi.yaml: %w", err)
	}
	patterns := map[string]bool{}
	c.walk(&n, patterns)
	c.patterns = len(patterns)
	return c, nil
}

func initAllocations() error {
	cmds, err := filepath.Glob(filepath.Join("cmd", "gear-*"))
	if err != nil {
		return err
	}
	if len(cmds) != 1 {
		return fmt.Errorf("want one cmd/gear-<name>, found %v", cmds)
	}
	module, err := out(".", "go", "list", "-m")
	if err != nil {
		return err
	}
	var c contractShape
	if b, err := os.ReadFile(filepath.Join("contract", "openapi.yaml")); err == nil {
		if c, err = shape(b); err != nil {
			return failure(err.Error())
		}
	}
	if c.operations == 0 {
		fmt.Println("the contract has no operations yet: the skeleton refuses to start, nothing to trace")
		return nil
	}
	shared, err := parseExemptions("devkit "+initAllocationsTx, bytes.NewReader(initAllocationsShared))
	if err != nil {
		return err
	}
	var gear []exemption
	if b, err := os.ReadFile(initAllocationsTx); err == nil {
		if gear, err = parseExemptions(initAllocationsTx, bytes.NewReader(b)); err != nil {
			return failure(err.Error())
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir, err := os.MkdirTemp("", "gearcheck-init")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	bin := filepath.Join(dir, "gear")
	if err := sh(".", "go", "build", "-o", bin, "./"+filepath.ToSlash(cmds[0])); err != nil {
		return err
	}
	trace, err := runInitTrace(bin)
	if err != nil {
		var rest []string
		for _, l := range strings.Split(trace.String(), "\n") {
			if l != "" && !initLine.MatchString(l) {
				rest = append(rest, l)
			}
		}
		return failure(fmt.Sprintf("%s version (the Gear starts and exits at once): %v: %s", cmds[0], err, strings.Join(rest, "; ")))
	}
	allocs, err := parseInitTrace(trace)
	if err != nil {
		return err
	}
	if len(allocs) == 0 {
		return failure(cmds[0] + " version printed no GODEBUG=inittrace=1 lines")
	}
	gens := map[string]contractShape{}
	if b, err := os.ReadFile("gear.yaml"); err == nil {
		if gens, err = neededGens(b, func(m string) (string, bool) {
			d, err := out(".", "go", "list", "-m", "-f", "{{.Dir}}", m)
			return d, err == nil && d != ""
		}); err != nil {
			return failure(err.Error())
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	gens[module+"/gen"] = c
	problems := judgeInit(allocs, module, gens, shared, gear)
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		return failure(fmt.Sprintf("%d problems with what packages allocate at init", len(problems)))
	}
	return nil
}

// runInitTrace runs bin version with GODEBUG=inittrace=1 and returns what it printed on stderr. The
// environment holds nothing else: Go 1.27.4's syscall.copyenv copies the whole environment into a map on the
// first os.Getenv, counted against whichever package's init reads it first (measured: 218 KB for 2000
// variables; 13 KiB more on a GitHub runner than on a laptop).
func runInitTrace(bin string) (*bytes.Buffer, error) {
	cmd := exec.Command(bin, "version")
	cmd.Env = []string{"GODEBUG=inittrace=1"}
	var trace bytes.Buffer
	cmd.Stderr = &trace
	return &trace, cmd.Run()
}
