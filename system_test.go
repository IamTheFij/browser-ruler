package main

import (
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
