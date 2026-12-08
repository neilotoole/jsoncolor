//go:build goexperiment.jsonv2

package json

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// knownDiffs maps a test, or a case of one, to why jsoncolor fails it: a
// known difference from Go 1.27's encoding/json, and the issue that tracks
// it. For #128, the contents of an *UnmarshalTypeError, the reason names
// the fields that differ. #129 is decoding that stops at the first error,
// and #116 a *SyntaxError's message and Offset. skipKnown skips them.
//
// A name is a pattern, as for path.Match, so * matches within one level
// of a test's name. A case's name is its index in its table, which changes
// when the table does: TestMain fails if a name here matches no test.
//
// Set JSONCOLOR_KNOWN_DIFFS=run to run them anyway, as when fixing one of
// the issues, to see which pass. TestKnownDiffsStillFail does that, and
// fails for each that passes, so that an entry goes once its difference
// does.
var knownDiffs = map[string]string{
	"TestUnmarshal/#03":                  "#128: Value, Offset",
	"TestUnmarshal/#14":                  "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#15":                  "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#20":                  "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#37":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#38":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#39":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#40":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#41":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#42":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#43":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#44":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#45":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#46":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#47":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#48":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#49":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#50":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#51":                  "#116: SyntaxError message and Offset",
	"TestUnmarshal/#84":                  "#129: the map is left nil, not allocated, when its key fails",
	"TestUnmarshal/#85":                  "#128: Offset, Field; #129: decoding stops at the error",
	"TestUnmarshal/#86":                  "#128: Offset, Field; #129: decoding stops at the error",
	"TestUnmarshal/#87":                  "#128: Offset, Field; #129: decoding stops at the error",
	"TestUnmarshal/#88":                  "#128: Offset, Field; #129: decoding stops at the error",
	"TestUnmarshal/#89":                  "#128: Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#90":                  "#128: Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#96":                  "#129: decoding stops at the unknown field",
	"TestUnmarshal/#98":                  "#129: decoding stops at the unknown field",
	"TestUnmarshal/#108":                 "#128: Offset, Field; #129: the map is left nil",
	"TestUnmarshal/#109":                 "#128: Offset, Field; #129: the map is left nil",
	"TestUnmarshal/#133":                 "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#134":                 "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#135":                 "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#138":                 "#128: Offset, Struct, Field",
	"TestUnmarshal/#139":                 "#128: Offset, Struct, Field",
	"TestUnmarshal/#140":                 "#128: Offset, Struct, Field",
	"TestUnmarshal/#142":                 "#128: Offset, Struct, Field",
	"TestUnmarshal/#143":                 "#128: Offset, Struct, Field",
	"TestUnmarshal/#145":                 "#129: decoding stops at the unknown field",
	"TestUnmarshal/#146":                 "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#147":                 "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#148":                 "#128: Type, Offset, Err",
	"TestUnmarshal/#149":                 "#128: Type, Offset, Err",
	"TestUnmarshal/#150":                 "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/#151":                 "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#152":                 "#116: SyntaxError message and Offset",
	"TestUnmarshal/#154":                 "#128: Struct, Field",
	"TestUnmarshal/#155":                 "#128: Struct, Field",
	"TestUnmarshal/#156":                 "#128: Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/#161":                 "#128: Struct, Field",
	"TestUnmarshal/#163":                 "#116: SyntaxError message and Offset",
	"TestUnmarshal/#164":                 "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",
	"TestUnmarshal/ErrorForNestedUnamed": "#128: Value, Offset, Struct, Field",
	"TestUnmarshal/ErrorInterface":       "#128: Value",
	"TestUnmarshal/ErrorChan":            "#128: Value, Offset",
	"TestUnmarshal/QuotedInt/Invalid":    "#128: Offset, Struct, Field",
	"TestUnmarshal/QuotedUint/Invalid":   "#128: Offset, Struct, Field",
	"TestUnmarshal/QuotedFloat/Invalid":  "#128: Offset, Struct, Field",
	"TestUnmarshal/UnsupportedTypes":     "#128: Value, Offset, Struct, Field; #129: decoding stops at the error",

	"TestErrorMessageFromMisusedString/#00": "#128: Struct, Field",
	"TestErrorMessageFromMisusedString/#01": "#128: Struct, Field",
	"TestErrorMessageFromMisusedString/#02": "#128: Struct, Field",
	"TestErrorMessageFromMisusedString/#03": "#128: Struct, Field",
	"TestErrorMessageFromMisusedString/#04": "#128: Struct, Field",
	"TestErrorMessageFromMisusedString/#05": "#128: Struct, Field",

	"TestInterfaceSet/#32": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#33": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#35": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#36": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#38": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#39": "#128: Value, Offset, Struct, Field",
	"TestInterfaceSet/#40": "#128: Value, Offset, Struct, Field",

	"TestPrefilled/#06": "#128: Value, Offset",
	"TestPrefilled/#07": "#128: Value, Offset; #129: the any is set to nil, not to the zero value",

	"TestInvalidUnmarshal/#06": "#128: Type, Offset, Err",

	"TestUnmarshalEmbeddedUnexported/#00": "#129: a plain error, not an *UnmarshalTypeError, and decoding stops",
	"TestUnmarshalEmbeddedUnexported/#04": "#129: a plain error, not an *UnmarshalTypeError, and decoding stops",

	"TestUnmarshalErrorAfterMultipleJSON/#00": "#116: SyntaxError message and Offset",
	"TestUnmarshalErrorAfterMultipleJSON/#01": "#116: SyntaxError message and Offset",
	"TestUnmarshalErrorAfterMultipleJSON/#02": "#116: SyntaxError message and Offset",
	"TestUnmarshalErrorAfterMultipleJSON/#03": "#116: SyntaxError message and Offset",
	"TestUnmarshalErrorAfterMultipleJSON/#04": "#116: SyntaxError message and Offset",
}

var (
	// knownSeen holds the patterns in knownDiffs that matched a test that
	// ran.
	knownMu   sync.Mutex
	knownSeen = map[string]bool{}
)

// skipKnown skips t if knownDiffs lists it.
func skipKnown(t *testing.T) {
	t.Helper()
	if reason := knownReason(t.Name()); reason != "" && os.Getenv(knownDiffsEnv) != "run" {
		t.Skip("known difference: " + reason)
	}
}

// knownDiffsEnv runs the tests knownDiffs lists when set to "run".
const knownDiffsEnv = "JSONCOLOR_KNOWN_DIFFS"

// knownReason returns the reason in knownDiffs for the test named name, if
// a pattern there matches it, and notes the pattern as seen.
func knownReason(name string) string {
	knownMu.Lock()
	defer knownMu.Unlock()
	var reason string
	for pattern, r := range knownDiffs {
		if ok, _ := path.Match(pattern, name); ok {
			knownSeen[pattern] = true
			reason = r
		}
	}
	return reason
}

// TestKnownDiffsStillFail runs the tests knownDiffs lists, in a child
// process of this test binary with JSONCOLOR_KNOWN_DIFFS=run, and fails
// for each one that doesn't fail there: the difference is gone, and its
// entry is to be removed.
func TestKnownDiffsStillFail(t *testing.T) {
	if os.Getenv(knownDiffsEnv) == "run" {
		t.Skip("running the known differences")
	}
	if testing.Short() {
		t.Skip("runs the tests again")
	}
	if len(knownDiffs) == 0 {
		t.Skip("no known differences")
	}
	tops := map[string]bool{}
	for pattern := range knownDiffs {
		tops[strings.SplitN(pattern, "/", 2)[0]] = true
	}
	names := slices.Sorted(maps.Keys(tops))
	cmd := exec.Command(os.Args[0], "-test.v", "-test.count=1", "-test.timeout=10m",
		"-test.run=^("+strings.Join(names, "|")+")$")
	cmd.Env = append(os.Environ(), knownDiffsEnv+"=run")
	out, err := cmd.CombinedOutput()
	// The known differences fail, so the child exits 1, as a test binary
	// does when tests fail, or 0 if none of them does any more, which the
	// checks below report entry by entry. Anything else, such as a panic
	// or a timeout, means the run didn't go as expected.
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) || exitErr.ExitCode() != 1) {
		t.Fatalf("running the known differences: %v\n%s", err, out)
	}

	results := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL|SKIP): (\S+) \(`).FindAllSubmatch(out, -1) {
		results[string(m[2])] = string(m[1])
	}
	for pattern := range knownDiffs {
		var matched bool
		for name, result := range results {
			if ok, _ := path.Match(pattern, name); !ok {
				continue
			}
			matched = true
			if result != "FAIL" {
				t.Errorf("%s: %s, so knownDiffs[%q] is out of date", name, result, pattern)
			}
		}
		if !matched {
			t.Errorf("knownDiffs[%q] matched no test in the run:\n%s", pattern, out)
		}
	}
}

func TestMain(m *testing.M) {
	code := m.Run()
	// With every test run, each name in knownDiffs must have been seen.
	if code == 0 && !testing.Short() && !flagSet("test.run") && !flagSet("test.skip") && !flagSet("test.list") {
		var stale []string
		for name := range knownDiffs {
			if !knownSeen[name] {
				stale = append(stale, name)
			}
		}
		if len(stale) != 0 {
			sort.Strings(stale)
			fmt.Fprintf(os.Stderr, "knownDiffs names no test: %q\n", stale)
			code = 1
		}
	}
	os.Exit(code)
}

// flagSet reports whether the test flag named name is set to other than
// the empty string.
func flagSet(name string) bool {
	f := flag.Lookup(name)
	return f != nil && f.Value.String() != ""
}
