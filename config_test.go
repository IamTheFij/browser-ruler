package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// callSafely runs fn, converting a panic into an error so that an
// unexpectedly panicking code path is reported as a test failure with a
// readable message instead of taking down the whole test binary.
func callSafely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panicked: %v", r)
		}
	}()
	return fn()
}

// writeTempFile writes content to a uniquely named file in a temp dir and
// returns its path. The file is removed when the test completes.
func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", path, err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", `
default_browser_cmd = ["firefox"]

rule work {
  browser_cmd = ["flatpak", "run", "org.chromium.Chromium"]
  match = "MatchHostname('github.com')"
}

rule never {
  browser_cmd = ["chromium-browser"]
  match = "MatchNever"
}
`)

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	// Two rules plus the appended default-browser rule.
	if len(rules) != 3 {
		t.Fatalf("expected 3 rules (2 + default), got %d", len(rules))
	}

	work := rules[0]
	if work.command != "flatpak" {
		t.Errorf("work rule command = %q, want %q", work.command, "flatpak")
	}
	if got, want := work.args, []string{"run", "org.chromium.Chromium"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("work rule args = %v, want %v", got, want)
	}
	if !work.IsMatched(parseURL(t, "https://github.com/x")) {
		t.Error("work rule should match github.com")
	}
	if work.IsMatched(parseURL(t, "https://example.com")) {
		t.Error("work rule should not match example.com")
	}

	never := rules[1]
	if never.IsMatched(parseURL(t, "https://example.com")) {
		t.Error("never rule should never match")
	}

	def := rules[2]
	if def.command != "firefox" || len(def.args) != 0 {
		t.Errorf("default rule = command %q args %v, want firefox with no args", def.command, def.args)
	}
	if !def.IsMatched(parseURL(t, "https://example.com")) {
		t.Error("default rule should always match")
	}
}

func TestLoadConfigCommandSplitting(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", `
default_browser_cmd = ["open", "-n", "-a", "Safari"]

rule chrome {
  browser_cmd = ["open", "-n", "-a", "Google Chrome", "--args", "--profile-directory=Default"]
  match = "MatchHostname('google.com')"
}
`)

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}

	got := append([]string{rules[0].command}, rules[0].args...)
	want := []string{"open", "-n", "-a", "Google Chrome", "--args", "--profile-directory=Default"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("chrome command split = %v, want %v", got, want)
	}

	got = append([]string{rules[1].command}, rules[1].args...)
	want = []string{"open", "-n", "-a", "Safari"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("default command split = %v, want %v", got, want)
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	_, err := LoadConfig(filepath.Join(t.TempDir(), "does-not-exist.hcl"), nil)
	if err == nil {
		t.Error("expected error loading a nonexistent config file, got nil")
	}
}

func TestLoadConfigInvalidHCL(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", "this is not valid hcl {{{")

	_, err := LoadConfig(cfgPath, nil)
	if err == nil {
		t.Error("expected error loading invalid HCL, got nil")
	}
}

// debug = true in the config opts into debug tracing (the --debug flag does
// the same); when absent or false, the logger stays quiet.
func TestLoadConfigDebugOption(t *testing.T) {
	tests := []struct {
		name  string
		extra string
		want  bool
	}{
		{"enabled", "debug = true\n", true},
		{"explicitly disabled", "debug = false\n", false},
		{"absent", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := writeTempFile(t, dir, "config.hcl", "default_browser_cmd = [\"true\"]\n"+tt.extra)

			l := &logger{}
			if _, err := LoadConfig(cfgPath, l); err != nil {
				t.Fatalf("LoadConfig failed: %v", err)
			}
			if l.debugEnabled() != tt.want {
				t.Errorf("debugEnabled() = %v, want %v", l.debugEnabled(), tt.want)
			}
		})
	}

	// A nil logger must survive a config that asks for debug.
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", "debug = true\ndefault_browser_cmd = [\"true\"]\n")
	if err := callSafely(func() error {
		_, err := LoadConfig(cfgPath, nil)
		return err
	}); err != nil {
		t.Errorf("LoadConfig with nil logger and debug = true should work: %v", err)
	}
}

// An empty browser_cmd (or default_browser_cmd) must produce a descriptive
// error, not an index-out-of-range panic.
func TestLoadConfigEmptyBrowserCommand(t *testing.T) {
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
				_, err := LoadConfig(cfgPath, nil)
				return err
			})
			switch {
			case err == nil:
				t.Error("expected a descriptive error for empty browser command, got nil")
			case strings.Contains(err.Error(), "panic"):
				t.Errorf("expected a descriptive error, got panic: %v", err)
			}
		})
	}
}

// A rule with an invalid match expression must be rejected at load time with
// an error naming the offending rule, rather than being silently accepted
// and never matching at runtime.
func TestLoadConfigInvalidMatchExpr(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", `
default_browser_cmd = ["firefox"]

rule broken {
  browser_cmd = ["firefox"]
  match = "MatchHostname("
}
`)

	err := callSafely(func() error {
		_, err := LoadConfig(cfgPath, nil)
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

func TestMakeMatchFunc(t *testing.T) {
	tests := []struct {
		name   string
		expr   string
		rawURL string
		want   bool
	}{
		{"helper function", "MatchHostname('github.com')", "https://github.com/x", true},
		{"helper function no match", "MatchHostname('github.com')", "https://example.com", false},
		{"MatchSubdomains helper", "MatchSubdomains('example.com')", "https://www.example.com", true},
		{"MatchSubdomains excludes bare domain", "MatchSubdomains('example.com')", "https://example.com", false},
		{"MatchNever identifier", "MatchNever", "https://example.com", false},
		{"MatchFunc wrapper with expr boolean", `MatchFunc(Hostname == "instagram.com")`, "https://instagram.com", true},
		{"MatchAny combination", "MatchAny(MatchHostname('a.com'), MatchFunc(Hostname == 'b.com'))", "https://b.com", true},
		{"url struct is exposed", `MatchFunc(URL.Path == "/private")`, "https://example.com/private", true},
		{"url query is exposed", `MatchFunc(URL.RawQuery == "q=1")`, "https://example.com/x?q=1", true},
		{"url fragment is exposed", `MatchFunc(URL.Fragment == "top")`, "https://example.com/x#top", true},
		{"url methods are callable", `MatchFunc(URL.Hostname() == "example.com")`, "https://www.example.com", false},
		{"url methods are callable, positive", `MatchFunc(URL.Hostname() == "example.com")`, "https://example.com", true},
		{"FullUrl is exposed", `MatchFunc(FullUrl startsWith "https://")`, "https://example.com", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := MakeMatchFunc(tt.expr, nil)
			if err != nil {
				t.Errorf("MakeMatchFunc(%q, %q) = expect no err, got %v", tt.expr, tt.rawURL, err)
			}
			if got := f(parseURL(t, tt.rawURL)); got != tt.want {
				t.Errorf("MakeMatchFunc(%q)(%q) = %v, want %v", tt.expr, tt.rawURL, got, tt.want)
			}
		})
	}
}

func TestMakeMatchFuncInvalidExpr(t *testing.T) {
	// v2 contract: a broken expression is rejected at compile time with a
	// descriptive error, so LoadConfig can fail fast instead of silently
	// never matching at runtime.
	f, err := MakeMatchFunc("this is ((( not valid", nil)
	if err == nil {
		t.Error("expected a compile error for an invalid expression, got nil")
	}
	if f != nil {
		t.Error("expected a nil match func for an invalid expression")
	}
}

func TestMakeMatchFuncUnknownIdentifier(t *testing.T) {
	// The old lowercase v1 names must not resolve; expr should reject them
	// at compile time rather than silently evaluating to false.
	if _, err := MakeMatchFunc("matchHostname('github.com')", nil); err == nil {
		t.Error("expected a compile error for the removed v1 matchHostname name, got nil")
	}
	if _, err := MakeMatchFunc("MatchFunc(hostname == 'a.com')", nil); err == nil {
		t.Error("expected a compile error for the removed v1 hostname variable, got nil")
	}
}

// An invalid regexp inside a match expression must not crash the program.
// expr recovers panics from host functions (MatchHostRegexp compiles its
// patterns with MustCompile) and turns them into eval errors, so the rule
// evaluates to false instead.
func TestMakeMatchFuncInvalidRegexpDoesNotPanic(t *testing.T) {
	err := callSafely(func() error {
		f, merr := MakeMatchFunc("MatchHostRegexp('(')", nil)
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

func TestFileExists(t *testing.T) {
	dir := t.TempDir()
	path := writeTempFile(t, dir, "exists", "x")

	if !fileExists(path) {
		t.Errorf("fileExists(%q) = false, want true", path)
	}
	if fileExists(filepath.Join(dir, "missing")) {
		t.Errorf("fileExists on missing file = true, want false")
	}
}

// The DefaultConfigPath tests below manipulate $XDG_CONFIG_HOME and $HOME.
// They restore the previous values after the test rather than using
// t.Setenv, which requires a newer go directive than this module declares.
func withEnv(t *testing.T, key, value string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	if err := os.Setenv(key, value); err != nil {
		t.Fatalf("failed to set %s: %v", key, err)
	}
	t.Cleanup(func() {
		if had {
			if err := os.Setenv(key, prev); err != nil {
				t.Errorf("failed to restore %s: %v", key, err)
			}
		} else {
			if err := os.Unsetenv(key); err != nil {
				t.Errorf("failed to unset %s: %v", key, err)
			}
		}
	})
}

func TestDefaultConfigPathXDG(t *testing.T) {
	// os.UserConfigDir honors $XDG_CONFIG_HOME on Linux.
	xdg := t.TempDir()
	withEnv(t, "XDG_CONFIG_HOME", xdg)
	withEnv(t, "HOME", t.TempDir())

	dir := filepath.Join(xdg, "browser-ruler")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := writeTempFile(t, dir, "config.hcl", `default_browser_cmd = ["firefox"]`)

	got, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath failed: %v", err)
	}
	if got != cfgPath {
		t.Errorf("DefaultConfigPath = %q, want %q", got, cfgPath)
	}
}

func TestDefaultConfigPathHomeFallback(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir() // empty: no XDG config present
	withEnv(t, "XDG_CONFIG_HOME", xdg)
	withEnv(t, "HOME", home)

	cfgPath := writeTempFile(t, home, ".browser-ruler.hcl", `default_browser_cmd = ["firefox"]`)

	got, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath failed: %v", err)
	}
	if got != cfgPath {
		t.Errorf("DefaultConfigPath = %q, want %q", got, cfgPath)
	}
}

func TestDefaultConfigPathNoneFound(t *testing.T) {
	xdg := t.TempDir()
	home := t.TempDir()
	withEnv(t, "XDG_CONFIG_HOME", xdg)
	withEnv(t, "HOME", home)

	_, err := DefaultConfigPath()
	if err == nil {
		t.Error("expected error when no config file exists, got nil")
	}
}

// compile-time check that the MatchFunc alias still has the expected shape.
var _ MatchFunc = func(u url.URL) bool { return true }
