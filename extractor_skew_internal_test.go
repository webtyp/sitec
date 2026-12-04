// Root-level test (justified): exercises skewed and extractorFailure — the running sitec version comes from the binary's build info, which a test binary of this module reports as (devel), so the skew branch is unreachable from tests/.
//go:build !wasm

package sitec

import (
	"errors"
	"strings"
	"testing"
)

func TestSkewed(t *testing.T) {
	cases := []struct {
		project, tool string
		want          bool
	}{
		{"v0.2.117", "v0.2.118", true},
		{"", "v0.2.118", true},
		{"v0.2.118", "v0.2.118", false},
		{"v0.2.119", "v0.2.118", false},
		{"v0.2.117", "(devel)", false},
		{"v0.2.117", "", false},
	}
	for _, c := range cases {
		if got := skewed(c.project, c.tool); got != c.want {
			t.Errorf("skewed(%q, %q) = %v, want %v", c.project, c.tool, got, c.want)
		}
	}
}

func TestExtractorSkewError_TargetAndMessage(t *testing.T) {
	e := &ExtractorSkewError{Project: "", Tool: "v0.2.118", Err: errors.New("build output")}
	if e.Target() != "webtyp.com/sitec@v0.2.118" {
		t.Fatalf("Target() = %q", e.Target())
	}
	if !strings.Contains(e.Error(), "go get webtyp.com/sitec@v0.2.118") || !strings.Contains(e.Error(), "none") {
		t.Fatalf("Error() lacks the repair command or the missing version: %q", e.Error())
	}
}

func TestExtractorFailure_ProjectPackageIsAModuleBuildError(t *testing.T) {
	err := extractorFailure("/p", nil, errors.New("# example.com/app/config\nconfig/x.go:1: undefined: y"))
	var mod *ModuleBuildError
	if !errors.As(err, &mod) || strings.Contains(err.Error(), "sitec bug") {
		t.Fatalf("a failure in the project's own package must stay a plain ModuleBuildError, got %v", err)
	}
}

func TestExtractorFailure_GeneratedMainWithoutSkewIsASitecBug(t *testing.T) {
	err := extractorFailure("/p", fakeListToolchain{version: "v9.9.9"}, errors.New(generatedMainMarker+"\n./main.go:1: undefined: x"))
	var skew *ExtractorSkewError
	if errors.As(err, &skew) {
		t.Fatalf("a (devel) test binary must never claim a skew, got %v", err)
	}
	if !strings.Contains(err.Error(), "sitec bug") {
		t.Fatalf("expected the sitec bug diagnostic, got %v", err)
	}
}

type fakeListToolchain struct{ version string }

func (f fakeListToolchain) List(string, ...string) ([]byte, error) {
	return []byte(f.version + "\n"), nil
}
func (f fakeListToolchain) ListEnv(string, []string, ...string) ([]byte, error) {
	return []byte(f.version), nil
}
func (f fakeListToolchain) Run(string, ...string) ([]byte, error) { return nil, nil }
