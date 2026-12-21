package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildBinary compiles the browser-ruler binary into a temp dir and returns
// its path. Used by the end-to-end tests below to exercise the real CLI
// entrypoint rather than the internal functions directly.
func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "browser-ruler")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = "." // tests run in the package directory already
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin
}

// TestSystemEndToEnd runs the real binary against a config with fake
// browser scripts and verifies routing through the full CLI path
// (flag parsing, config discovery, rule matching, process launch).
func TestSystemEndToEnd(t *testing.T) {
	bin := buildBinary(t)

	workScript, workLog := fakeBrowser(t, "work")
	defaultScript, defaultLog := fakeBrowser(t, "default")

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.hcl")
	cfg := fmt.Sprintf(`
default_browser_cmd = [%q]

rule work {
  browser_cmd = [%q]
  match = "MatchHostname('github.com')"
}
`, defaultScript, workScript)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "-config", cfgPath,
		"https://github.com/a", "https://example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser-ruler failed: %v\n%s", err, out)
	}

	if got := waitForLoggedURLs(t, workLog, 1); len(got) != 1 || got[0] != "https://github.com/a" {
		t.Errorf("work browser invocations = %v, want [https://github.com/a]", got)
	}
	if got := waitForLoggedURLs(t, defaultLog, 1); len(got) != 1 || got[0] != "https://example.com" {
		t.Errorf("default browser invocations = %v, want [https://example.com]", got)
	}
}

// TestSystemMissingConfigFails verifies the binary exits non-zero (and does
// not succeed silently) when no config can be found.
func TestSystemMissingConfigFails(t *testing.T) {
	bin := buildBinary(t)

	// Point config discovery at empty locations.
	home := t.TempDir()

	cmd := exec.Command(bin, "-config", filepath.Join(home, "nope.hcl"), "https://example.com")
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+filepath.Join(home, "xdg"), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit for missing config, got success\n%s", out)
	}
}

// TestSystemDefaultConfigDiscovery verifies that without -config the binary
// finds $XDG_CONFIG_HOME/browser-ruler/config.hcl on its own.
func TestSystemDefaultConfigDiscovery(t *testing.T) {
	bin := buildBinary(t)

	script, log := fakeBrowser(t, "browser")

	xdg := t.TempDir()
	cfgDir := filepath.Join(xdg, "browser-ruler")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.hcl")
	cfg := fmt.Sprintf("default_browser_cmd = [%q]\n", script)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "https://example.com/auto-discovered")
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+xdg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser-ruler failed: %v\n%s", err, out)
	}

	got := waitForLoggedURLs(t, log, 1)
	if len(got) != 1 || got[0] != "https://example.com/auto-discovered" {
		t.Errorf("browser invocations = %v, want [https://example.com/auto-discovered]", got)
	}
}

// TestSystemBadConfigFails loudly verifies a corrupt config file results in
// a non-zero exit and a message mentioning the problem (not a silent pass).
func TestSystemBadConfigFails(t *testing.T) {
	bin := buildBinary(t)

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.hcl")
	if err := os.WriteFile(cfgPath, []byte("{{{ not hcl"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "-config", cfgPath, "https://example.com")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit for bad config, got success\n%s", out)
	}
	if len(strings.TrimSpace(string(out))) == 0 {
		t.Error("expected some diagnostic output for bad config")
	}
}

// A successful run must be completely silent on both streams.
func TestSystemSilentOnSuccess(t *testing.T) {
	bin := buildBinary(t)

	script, log := fakeBrowser(t, "browser")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.hcl")
	cfg := fmt.Sprintf("default_browser_cmd = [%q]\n", script)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, "-config", cfgPath, "https://example.com/quiet")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("browser-ruler failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("expected silent success, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	if got := waitForLoggedURLs(t, log, 1); len(got) != 1 || got[0] != "https://example.com/quiet" {
		t.Errorf("browser invocations = %v, want [https://example.com/quiet]", got)
	}
}

// With -debug, the rule trace and executed command go to stderr while
// stdout stays empty. Debug mode waits for the browser command, so the
// output is complete when the process exits.
func TestSystemDebugFlag(t *testing.T) {
	bin := buildBinary(t)

	script, _ := fakeBrowser(t, "browser")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.hcl")
	cfg := fmt.Sprintf(`
default_browser_cmd = [%q]

rule work {
  browser_cmd = [%q]
  match = "MatchHostname('github.com')"
}
`, script, script)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, "-debug", "-config", cfgPath, "https://github.com/a")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("browser-ruler failed: %v\nstderr: %s", err, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("debug output should go to stderr, got stdout=%q", stdout.String())
	}

	got := stderr.String()
	for _, want := range []string{
		"url: https://github.com/a",
		`rule "work" (MatchHostname('github.com')): match`,
		"executing: " + script + " -- https://github.com/a",
		"exit: ok",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("debug stderr missing %q; got:\n%s", want, got)
		}
	}
}

// User-facing errors must be one-line messages with a non-zero exit, never
// a panic and stack trace.
func TestSystemErrorsWithoutStackTrace(t *testing.T) {
	bin := buildBinary(t)

	dir := t.TempDir()
	badCfg := filepath.Join(dir, "bad.hcl")
	if err := os.WriteFile(badCfg, []byte("{{{ not hcl"), 0o644); err != nil {
		t.Fatal(err)
	}
	brokenExprCfg := filepath.Join(dir, "broken-expr.hcl")
	brokenExpr := "default_browser_cmd = [\"true\"]\nrule broken {\n  browser_cmd = [\"true\"]\n  match = \"MatchHostname(\"\n}\n"
	if err := os.WriteFile(brokenExprCfg, []byte(brokenExpr), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"missing config", []string{"-config", filepath.Join(dir, "nope.hcl"), "https://example.com"}, "nope.hcl"},
		{"bad config", []string{"-config", badCfg, "https://example.com"}, "could not read config"},
		{"invalid match expr", []string{"-config", brokenExprCfg, "https://example.com"}, "broken"},
		{"schemeless url", []string{"-config", badCfg, "example.com"}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(bin, tt.args...)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			if err == nil {
				t.Fatalf("expected non-zero exit, got success")
			}
			if _, ok := err.(*exec.ExitError); !ok {
				t.Fatalf("expected a clean non-zero exit, got %v", err)
			}
			out := stderr.String()
			if !strings.Contains(out, "browser-ruler:") {
				t.Errorf("stderr should be a browser-ruler: message, got:\n%s", out)
			}
			if strings.Contains(out, "goroutine") || strings.Contains(out, "panic:") {
				t.Errorf("error output should not contain a stack trace:\n%s", out)
			}
			if tt.want != "" && !strings.Contains(out, tt.want) {
				t.Errorf("stderr should mention %q, got:\n%s", tt.want, out)
			}
		})
	}
}

// One bad URL among several must not prevent the others from being opened;
// the failures are reported and the exit status is non-zero.
func TestSystemContinuesAfterBadURL(t *testing.T) {
	bin := buildBinary(t)

	script, log := fakeBrowser(t, "browser")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.hcl")
	cfg := fmt.Sprintf("default_browser_cmd = [%q]\n", script)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "-config", cfgPath,
		"example.com",                // bad: no scheme
		"https://example.com/first",  // good
		"https://[broken",            // bad: unparseable
		"https://example.com/second", // good
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	if err == nil {
		t.Error("expected non-zero exit when some URLs fail")
	}
	out := stderr.String()
	if !strings.Contains(out, "no scheme or hostname") {
		t.Errorf("stderr should report the schemeless URL, got:\n%s", out)
	}
	if !strings.Contains(out, "failed to parse url") {
		t.Errorf("stderr should report the unparseable URL, got:\n%s", out)
	}

	if got := waitForLoggedURLs(t, log, 2); len(got) != 2 {
		t.Errorf("good URLs should still be opened, invocations = %v", got)
	}
}
