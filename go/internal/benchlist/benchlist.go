// Package benchlist reads what a Gear's bench/list prints and checks it against candidates.yaml.
package benchlist

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ZhijieGears/devkit/go/candidates"
)

type Candidate struct {
	Part, Name, Footprint string
	Index                 int
}

func Parse(r io.Reader) ([]Candidate, error) {
	var out []Candidate
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("list: %q is not part, index, candidate and footprint separated by tabs", line)
		}
		i, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, fmt.Errorf("list: %q: index: %w", line, err)
		}
		out = append(out, Candidate{Part: f[0], Index: i, Name: f[2], Footprint: f[3]})
	}
	return out, sc.Err()
}

// Exists reports whether the clone has a bench/list program.
func Exists(clone string) bool {
	_, err := os.Stat(filepath.Join(clone, "bench", "list"))
	return err == nil
}

// Run runs go run ./list in the clone's bench module.
func Run(clone string, parts []string) ([]Candidate, error) {
	cmd := exec.Command("go", append([]string{"run", "./list"}, parts...)...)
	cmd.Dir = filepath.Join(clone, "bench")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go run ./list in bench/: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return Parse(bytes.NewReader(out))
}

// Missing lists every candidate bench/list prints that candidates.yaml lacks under the same part and name.
func Missing(f *candidates.File, listed []Candidate) []string {
	parts := map[string]map[string]bool{}
	for _, ps := range f.Functions {
		for _, p := range ps {
			names := map[string]bool{}
			for _, c := range p.Candidates {
				names[c.ListedName()] = true
			}
			parts[p.Part] = names
		}
	}
	var out []string
	for _, c := range listed {
		names, ok := parts[c.Part]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("bench/list prints part %q, which candidates.yaml does not have", c.Part))
		case !names[c.Name]:
			out = append(out, fmt.Sprintf("bench/list prints %q in part %q, which candidates.yaml does not list there", c.Name, c.Part))
		}
	}
	return out
}

// Check runs bench/list for the parts and returns what candidates.yaml lacks.
func Check(clone string, parts []string) ([]Candidate, []string, error) {
	listed, err := Run(clone, parts)
	if err != nil {
		return nil, nil, err
	}
	f, errs := candidates.Read(clone, nil)
	if f == nil && len(errs) == 0 {
		return nil, nil, errors.New("bench/list exists but candidates.yaml does not")
	}
	if f == nil {
		return nil, nil, errors.New(strings.Join(errs, "\n"))
	}
	return listed, Missing(f, listed), nil
}
