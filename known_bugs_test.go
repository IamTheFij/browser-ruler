package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests in this file encode the desired behavior for bugs identified during
// code review. Tests for bugs that have since been fixed now pass and serve
// as regression guards; the ones still failing are the specification for the
// remaining fixes (see issue #2).

// callSafely runs fn, converting a panic into an error so that a panicking
// bug does not take down the whole test binary.
func callSafely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panicked: %v", r)
		}
	}()
	return fn()
}

// Known bug 1 (already mitigated, kept as a regression guard): an invalid
// regexp inside a match expression used to be assumed to panic via
// MustCompile. In fact expr recovers panics from host functions and turns
// them into eval errors, so this evaluates to false without crashing.
// The remaining wart — the failure is silent at runtime instead of being
// rejected at config load — is covered by
// TestKnownBug_InvalidMatchExprRejectedAtLoad below.
func TestKnownBug_InvalidRegexpDoesNotPanic(t *testing.T) {
	err := callSafely(func() error {
		f, merr := MakeMatchFunc("MatchHostRegexp('(')")
		if merr != nil {
			// Also acceptable: rejected at compile time.
			return nil
		}
		if f(parseURL(t, "https://example.com")) {
			return fmt.Errorf("invalid regexp unexpectedly matched")
		}
		return nil
	})
	if err != nil {
		t.Errorf("invalid regexp in match expression should not panic; got %v", err)
	}
}

// Known bug 2: BrowserRule.Launch appends to r.args with a plain append,
// which scribbles over a shared backing array when the slice has spare
// capacity. Expected: Launch must not mutate the rule's args or any slice
// sharing their backing array.
func TestKnownBug_LaunchDoesNotMutateRuleArgs(t *testing.T) {
	// Construct a rule whose args slice aliases a larger backing array,
	// the exact situation that makes append() destructive. Inspect the
	// backing array through its full capacity, since append() writes past
	// the visible length.
	backing := make([]string, 0, 4)
	backing = append(backing, "true", "--new-window")
	full := backing[:cap(backing)] // observe the whole backing array
	before := fmt.Sprint(full)     // [true --new-window  ]

	rule := BrowserRule{
		command: "true",
		args:    backing[1:], // len 1, cap 3: append writes into backing
		matcher: defaultBrowser,
	}

	if err := callSafely(func() error {
		// Launch twice (as multiple URLs would) to expose aliasing.
		for i := 0; i < 2; i++ {
			if err := rule.Launch(parseURL(t, "https://example.com/x")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("Launch failed: %v", err)
	}

	if after := fmt.Sprint(full); after != before {
		t.Errorf("known bug: Launch mutated the shared backing array: %q -> %q", before, after)
	}
	if after := fmt.Sprint(rule.args); after != "[--new-window]" {
		t.Errorf("known bug: rule.args itself changed: %s", after)
	}
}

// Known bug 3 (fixed): an empty browser_cmd (or default_browser_cmd) list
// used to cause an index-out-of-range panic in LoadConfig. Expected: a
// descriptive error.
func TestKnownBug_EmptyBrowserCommandErrors(t *testing.T) {
	tests := []struct {
		name   string
		config string
	}{
		{
			name: "empty rule browser_cmd",
			config: `
default_browser_cmd = ["firefox"]

rule empty {
  browser_cmd = []
  match = "MatchHostname('example.com')"
}
`,
		},
		{
			name:   "empty default_browser_cmd",
			config: "default_browser_cmd = []\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := writeTempFile(t, dir, "config.hcl", tt.config)

			err := callSafely(func() error {
				_, err := LoadConfig(cfgPath)
				return err
			})
			switch {
			case err == nil:
				t.Error("known bug: expected a descriptive error for empty browser command, got nil")
			case strings.Contains(err.Error(), "panic"):
				t.Errorf("known bug: expected a descriptive error, got panic: %v", err)
			}
		})
	}
}

// Known bug 4 (fixed): a rule with an invalid match expression used to be
// accepted by LoadConfig and then silently never match at runtime.
// LoadConfig now compiles every expression and returns an error naming the
// offending rule.
func TestKnownBug_InvalidMatchExprRejectedAtLoad(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", `
default_browser_cmd = ["firefox"]

rule broken {
  browser_cmd = ["firefox"]
  match = "MatchHostname("
}
`)

	err := callSafely(func() error {
		_, err := LoadConfig(cfgPath)
		return err
	})
	switch {
	case err == nil:
		t.Error("LoadConfig should reject rules with invalid match expressions")
		return
	case strings.Contains(err.Error(), "panic"):
		t.Fatalf("LoadConfig should return a descriptive error, not panic: %v", err)
	}
	if !strings.Contains(err.Error(), "broken") {
		t.Errorf("error should name the offending rule, got: %v", err)
	}
}

// Known bug 5: a URL without a scheme (e.g. "example.com") parses into an
// empty hostname, matches nothing, and silently exits 0. Expected: an error
// so the user learns their input was not handled.
func TestKnownBug_SchemelessURLRejected(t *testing.T) {
	script, log := fakeBrowser(t, "browser")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]
`, script))

	rules, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	err = callSafely(func() error {
		return handleURL(rules, "example.com")
	})
	if err != nil {
		// Good: schemeless input is rejected.
		return
	}
	// It did not error; either reject it or at least open it deterministically.
	// Currently it silently does nothing (empty hostname, default rule may or
	// may not fire depending on config), which is the bug.
	if got := readLoggedURLs(t, log); got != nil {
		t.Logf("schemeless URL opened %v; acceptable only if consistent", got)
	}
	t.Error("known bug: handleURL should error (or handle explicitly) schemeless URLs like \"example.com\"")
}

// Known bug 6 (minor, not covered by an automated test here): main prints
// errors to stdout and panics instead of writing a message to stderr and
// exiting non-zero cleanly. Fix: use fmt.Fprintln(os.Stderr, ...) +
// os.Exit(1).

// Guard: make sure the file helpers used above behave for paths with no
// surprises (kept tiny on purpose; full coverage lives in config_test.go).
func TestKnownBugHelpers(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.hcl")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileExists(p) {
		t.Fatal("fileExists regression")
	}
}
