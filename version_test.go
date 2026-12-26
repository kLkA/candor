package candor_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/klka/candor"
)

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The version stands in version.go, and these files follow it.
func TestTheVersionIsTheSameEverywhere(t *testing.T) {
	v := candor.Version
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		t.Fatal("not a version without v:", v)
	}
	for path, text := range map[string]string{
		"README.md":                      "github.com/klka/candor@v" + v + "\n",
		"docs/command.md":                "`notes v" + v + ", commit ",
		".github/ISSUE_TEMPLATE/bug.yml": "'notes v" + v + ", commit ",
	} {
		if !strings.Contains(read(t, path), text) {
			t.Errorf("%s does not have %q", path, text)
		}
	}
	first := regexp.MustCompile(`(?m)^## (\S+) - \d{4}-\d{2}-\d{2}$`).FindStringSubmatch(read(t, "CHANGELOG.md"))
	if len(first) < 2 || first[1] != v {
		t.Errorf("the newest entry of CHANGELOG.md is %q, want %s", first, v)
	}
}

// go.mod says which Go is needed, and the documents repeat it.
func TestTheGoVersionIsTheSameEverywhere(t *testing.T) {
	m := regexp.MustCompile(`(?m)^go (\d+\.\d+)\.\d+$`).FindStringSubmatch(read(t, "go.mod"))
	if m == nil {
		t.Fatal("go.mod has no line such as go 1.27.0")
	}
	for _, path := range []string{"README.md", "CONTRIBUTING.md"} {
		if !strings.Contains(read(t, path), "Go "+m[1]) {
			t.Errorf("%s does not name Go %s", path, m[1])
		}
	}
	for _, path := range []string{".github/workflows/test.yml", ".github/workflows/checks.yml"} {
		if text := read(t, path); !strings.Contains(text, "go-version-file: go.mod") || strings.Contains(text, "go-version:") {
			t.Errorf("%s does not take the version of Go from go.mod", path)
		}
	}
}
