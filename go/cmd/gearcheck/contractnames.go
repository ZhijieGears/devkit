package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"
)

var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// In OpenAPI 3.1.0 (https://spec.openapis.org/oas/v3.1.0) these keys hold data, not schemas, and x- keys are
// extensions.
var dataKeys = map[string]bool{"example": true, "examples": true, "default": true, "enum": true, "const": true}

type nameWalker struct {
	problems []string
}

func pointer(path []string) string {
	var b strings.Builder
	for _, p := range path {
		b.WriteString("/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(p))
	}
	return b.String()
}

func (w *nameWalker) bad(n *yaml.Node, path []string, what, name string) {
	w.problems = append(w.problems, fmt.Sprintf("contract/openapi.yaml:%d: %s: %s %q is not snake_case", n.Line, pointer(path), what, name))
}

func (w *nameWalker) parameter(n *yaml.Node, path []string) {
	if n.Kind != yaml.MappingNode {
		return
	}
	var name *yaml.Node
	in := ""
	for i := 0; i+1 < len(n.Content); i += 2 {
		switch n.Content[i].Value {
		case "name":
			name = n.Content[i+1]
		case "in":
			in = n.Content[i+1].Value
		}
	}
	if name != nil && in != "header" && !snakeCase.MatchString(name.Value) {
		w.bad(name, append(path, "name"), "parameter", name.Value)
	}
}

func (w *nameWalker) walk(n *yaml.Node, path []string) {
	switch n.Kind {
	case yaml.DocumentNode:
		for _, c := range n.Content {
			w.walk(c, path)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			w.walk(c, append(path, fmt.Sprint(i)))
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			p := append(path[:len(path):len(path)], k.Value)
			switch {
			case dataKeys[k.Value] || strings.HasPrefix(k.Value, "x-"):
				continue
			case k.Value == "properties" && v.Kind == yaml.MappingNode:
				for j := 0; j+1 < len(v.Content); j += 2 {
					name := v.Content[j]
					pp := append(p[:len(p):len(p)], name.Value)
					if !snakeCase.MatchString(name.Value) {
						w.bad(name, pp, "property", name.Value)
					}
					w.walk(v.Content[j+1], pp)
				}
				continue
			case k.Value == "parameters" && v.Kind == yaml.SequenceNode:
				for j, c := range v.Content {
					w.parameter(c, append(p[:len(p):len(p)], fmt.Sprint(j)))
				}
			case k.Value == "parameters" && v.Kind == yaml.MappingNode && len(path) == 1 && path[0] == "components":
				for j := 0; j+1 < len(v.Content); j += 2 {
					w.parameter(v.Content[j+1], append(p[:len(p):len(p)], v.Content[j].Value))
				}
			}
			w.walk(v, p)
		}
	case yaml.ScalarNode, yaml.AliasNode, yaml.StreamNode:
	}
}

// Header parameters are HTTP field names (RFC 9110 section 5.1), conventionally hyphenated (Gear-Timeout).
func contractNames(doc []byte) ([]string, error) {
	var n yaml.Node
	if err := yaml.Load(doc, &n); err != nil {
		return nil, fmt.Errorf("contract/openapi.yaml: %w", err)
	}
	var w nameWalker
	w.walk(&n, nil)
	return w.problems, nil
}

func contractNameStep() error {
	b, err := os.ReadFile(filepath.Join("contract", "openapi.yaml"))
	if err != nil {
		return err
	}
	problems, err := contractNames(b)
	if err != nil {
		return failure(err.Error())
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		return failure(fmt.Sprintf("%d names in the contract are not snake_case", len(problems)))
	}
	return nil
}
