package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (git func(args ...string) string, write func(name, content string)) {
	t.Helper()
	t.Chdir(t.TempDir())
	git = func(args ...string) string {
		t.Helper()
		s, err := out(".", "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	write = func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	return git, write
}

const sharedFragment = `openapi: 3.0.3
info: {title: shared, version: 1.0.0}
paths: {}
components:
  schemas:
    Document:
      type: object
      required: [text]
      properties:
        text: {type: string}
        %s
`

const referencingContract = `openapi: 3.0.3
info: {title: g, version: %s}
paths:
  /read:
    post:
      operationId: read
      requestBody:
        required: true
        content:
          application/json:
            schema: {type: string}
      responses:
        "200":
          description: The document
          content:
            application/json:
              schema: {$ref: 'shared.yaml#/components/schemas/Document'}
%s`

// A Gear's contract references a fragment next to it (gearkit go/v0.6.0 README, section 契约片段), so the last
// release is the whole contract directory as it was then, so oasdiff v1.41.0 reads the old fragment next to it.
func TestBreakingChangesReadTheFragmentsOfTheRelease(t *testing.T) {
	git, write := fixture(t)
	write("contract/shared.yaml", strings.Replace(sharedFragment, "%s", "pages: {type: integer}", 1))
	write("contract/openapi.yaml", strings.Replace(strings.Replace(referencingContract, "%s", "1.0.0", 1), "%s", "", 1))
	git("add", ".")
	git("commit", "-qm", "first")
	git("tag", "v1.0.0")

	write("contract/openapi.yaml", strings.Replace(strings.Replace(referencingContract, "%s", "1.1.0", 1), "%s",
		"  /ping:\n    get:\n      operationId: ping\n      responses: {\"204\": {description: Alive}}\n", 1))
	git("commit", "-qam", "add an operation")
	if err := breaking(); err != nil {
		t.Errorf("an added operation: %v", err)
	}

	write("contract/shared.yaml", strings.Replace(sharedFragment, "%s", "pages: {type: string}", 1))
	git("commit", "-qam", "change a property's type in the fragment")
	if err := breaking(); err == nil {
		t.Error("a property of the response changed its type in the fragment, in a minor version: no failure")
	}
}

// A fragment in contract/ is the copy that the gearkit version in go.mod carries (gearkit go/v0.6.0 README, section
// 契约片段); contract/ holds nothing else besides contract/openapi.yaml (launchpad docs/platform/gears.md section 2.1).
func TestFragmentsMatchTheGearkitVersion(t *testing.T) {
	_, write := fixture(t)
	write("go.mod", "module example.com/gear\n\ngo 1.27.4\n")
	if s, err := out(".", "go", "get", "github.com/ZhijieGears/gearkit/go@v0.6.0"); err != nil {
		t.Fatal(s, err)
	}
	s, err := out(".", "go", "mod", "download", "-json", "github.com/ZhijieGears/gearkit/go@v0.6.0")
	if err != nil {
		t.Fatal(err)
	}
	var mod struct{ Dir string }
	if err := json.Unmarshal([]byte(s), &mod); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(filepath.Join(mod.Dir, "docstruct", "docstruct.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write("contract/openapi.yaml", "openapi: 3.0.3\n")

	write("contract/docstruct.yaml", string(current))
	if err := fragments(); err != nil {
		t.Errorf("the fragment as gearkit v0.6.0 carries it: %v", err)
	}

	write("contract/docstruct.yaml", string(current)+"# an older version\n")
	err = fragments()
	if err == nil || !strings.Contains(err.Error(), "contract/docstruct.yaml") || !strings.Contains(err.Error(), "go generate ./gen/...") {
		t.Errorf("a stale fragment: %v", err)
	}

	write("contract/docstruct.yaml", string(current))
	write("contract/errors.yaml", "openapi: 3.0.3\n")
	if err := fragments(); err == nil || !strings.Contains(err.Error(), "contract/errors.yaml") {
		t.Errorf("a file that is no gearkit fragment: %v", err)
	}
}
