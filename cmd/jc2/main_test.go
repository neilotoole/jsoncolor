package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain runs main in place of the tests when the test binary is run as
// jc2, so that a test can run jc2 as a process.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_JC2") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func run(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...) //nolint:gosec // The test binary itself.
	cmd.Env = append(os.Environ(), "RUN_AS_JC2=1", "NO_COLOR=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("jc2 %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// TestSameFile checks that jc2 can write its output over its input file,
// which on Windows can't be replaced while it is still open.
func TestSameFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	if err := os.WriteFile(path, []byte(`{"b":[1,2]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, "-p=false", "-i", path, "-o", path)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"b\":[1,2]}\n"; strings.ReplaceAll(string(got), "\r\n", "\n") != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}
