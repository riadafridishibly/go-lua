package lua

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// defaultTestSuiteVersion is the Lua test suite fetched by scripts/fetch-lua-tests.sh
// when no version is given. Override it for a test run with LUA_TESTS_VERSION.
const defaultTestSuiteVersion = "5.2.2"

// luacVersion is the bytecode dialect go-lua reads and writes. Tests that shell out
// to luac need a matching compiler; anything else emits chunks go-lua rejects.
const luacVersion = "5.2"

func testSuiteVersion() string {
	if v := os.Getenv("LUA_TESTS_VERSION"); v != "" {
		return v
	}
	return defaultTestSuiteVersion
}

// testSuiteDir returns the directory holding the Lua test suite, skipping the test
// if it hasn't been fetched yet.
func testSuiteDir(t *testing.T) string {
	t.Helper()
	version := testSuiteVersion()
	dir := filepath.Join("testdata", "lua-tests", version)
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("Lua %s test suite not found in %s; run scripts/fetch-lua-tests.sh %s", version, dir, version)
	}
	return dir
}

// testSuiteFile returns the path to a single file in the Lua test suite.
func testSuiteFile(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(testSuiteDir(t), name)
}

var luacVersionPattern = regexp.MustCompile(`Lua (\d+\.\d+)`)

// luac returns the path to a luac binary that emits bytecode go-lua understands,
// skipping the test if there isn't one. Set LUAC to choose a specific binary.
func luac(t *testing.T) string {
	t.Helper()
	name := os.Getenv("LUAC")
	if name == "" {
		name = "luac"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("this test requires luac %s.x: %s", luacVersion, err)
	}
	out, err := exec.Command(path, "-v").CombinedOutput()
	if err != nil {
		t.Skipf("%s -v failed: %s", path, err)
	}
	m := luacVersionPattern.FindSubmatch(out)
	if m == nil {
		t.Skipf("couldn't parse a version out of %q", out)
	}
	if string(m[1]) != luacVersion {
		t.Skipf("this test requires luac %s.x, but %s is %s; set LUAC to a %s compiler", luacVersion, path, m[1], luacVersion)
	}
	return path
}

// compileTestSuiteFile compiles a Lua test suite source file with luac, returning
// the source path and the path to the compiled chunk.
func compileTestSuiteFile(t *testing.T, name string) (source, binary string) {
	t.Helper()
	compiler := luac(t)
	source = testSuiteFile(t, name)
	binary = filepath.Join(t.TempDir(), name+".bin")
	if err := exec.Command(compiler, "-o", binary, source).Run(); err != nil {
		t.Fatalf("luac failed to compile %s: %s", source, err)
	}
	return source, binary
}
