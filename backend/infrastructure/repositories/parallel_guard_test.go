package repositories_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every integration test runs in parallel (each has a database of its
// own), and none moves goose's global state: a migration test migrates
// through newMigrator, a Provider of its own (GitHub issue 168). A test
// added without t.Parallel() would run serially and slow the package down
// for everyone.
func TestIntegrationTests_runInParallel(t *testing.T) {
	files, err := filepath.Glob("*_integration_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no integration test files found")
	}
	testFunc := regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\) \{\n(\t*t\.Parallel\(\))?`)
	gooseGlobal := regexp.MustCompile(`\bgoose\.(Up|UpTo|Down|DownTo|Reset|Redo|SetBaseFS|SetDialect|OpenDBWithDriver)\(`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, m := range testFunc.FindAllStringSubmatch(src, -1) {
			if m[2] == "" {
				t.Errorf("%s: %s does not start with t.Parallel()", f, m[1])
			}
		}
		if f != "integration_helper_test.go" && f != "migrator_integration_test.go" && gooseGlobal.MatchString(src) {
			t.Errorf("%s: calls goose's package functions, which share global state; migrate through newMigrator", f)
		}
		if strings.Contains(src, "t.Setenv(") {
			t.Errorf("%s: t.Setenv cannot run in a parallel test", f)
		}
	}
}
