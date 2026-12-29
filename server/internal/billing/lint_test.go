package billing_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A module with one file for each import of planted, and the real rules, goes to the real linter. The lint job runs this as a
// hook of its own, see .pre-commit-config.yaml, because it has the linter. Elsewhere the test skips without one.
func TestLintRefusesPaymentInAMatch(t *testing.T) {
	t.Parallel()
	linter, err := exec.LookPath("golangci-lint")
	if err != nil {
		if os.Getenv("LINT_GUARD") == "required" {
			t.Fatal(err)
		}
		t.Skip("golangci-lint is not installed. `make lint` runs this test")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		name = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil { //nolint:gosec // A directory of this test.
			t.Fatal(err)
		}
	}
	rules, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	write(".golangci.yml", string(rules))
	write("go.mod", "module "+strings.TrimSuffix(module, "/")+"\n\ngo 1.26\n")
	var want []string
	for i, p := range planted {
		write(p.imports+"/doc.go", "package planted\n")
		// Each in a directory of its own, so that they do not import each other in a circle.
		folder, name := path.Split(p.file)
		file := fmt.Sprintf("%splanted%d/%s", folder, i, name)
		write(path.Dir(file)+"/doc.go", "package planted\n")
		write(file, fmt.Sprintf("package planted\n\nimport _ %q\n", module+p.imports))
		if p.refused {
			want = append(want, file)
		}
	}

	command := exec.CommandContext(t.Context(), linter, "run", "--enable-only=depguard", "--allow-parallel-runners", //nolint:gosec // The linter of the lint job.
		"--max-same-issues=0", "--max-issues-per-linter=0", "--output.json.path=stdout", "--show-stats=false", "./...")
	command.Dir = dir
	command.Env = append(os.Environ(), "GOLANGCI_LINT_CACHE="+t.TempDir(), "GOFLAGS=-mod=mod", "GOWORK=off")
	output, err := command.Output()
	exit, failed := errors.AsType[*exec.ExitError](err)
	if !failed || exit.ExitCode() != 1 { // 1 means that there are findings.
		t.Fatalf("the linter ends with %v, want exit code 1:\n%s", err, output)
	}
	var report struct {
		Issues []struct {
			FromLinter string
			Text       string
			Pos        struct{ Filename string }
		}
	}
	if err := json.Unmarshal(output, &report); err != nil {
		t.Fatalf("%v in\n%s", err, output)
	}
	var got []string
	for _, issue := range report.Issues {
		if issue.FromLinter != "depguard" {
			t.Errorf("%s: %s", issue.Pos.Filename, issue.Text)
		}
		got = append(got, filepath.ToSlash(issue.Pos.Filename))
	}
	slices.Sort(got)
	got = slices.Compact(got) // One import can break several rules.
	slices.Sort(want)
	for _, file := range want {
		if !slices.Contains(got, file) {
			t.Errorf("the linter accepts %s", file)
		}
	}
	for _, file := range got {
		if !slices.Contains(want, file) {
			t.Errorf("the linter refuses %s", file)
		}
	}
}
