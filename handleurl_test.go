package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// fakeBrowser creates an executable shell script that appends its arguments
// (one invocation per line) to a log file inside the test's temp dir, and
// returns the script path. It stands in for a real browser so integration
// tests can observe which "browser" a rule chose without launching anything.
func fakeBrowser(t *testing.T, name string) (scriptPath, logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, name+".log")
	scriptPath = filepath.Join(dir, name)
	script := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %s\n", logPath)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake browser %s: %v", scriptPath, err)
	}
	return scriptPath, logPath
}

// readLoggedURLs returns the last argument of each recorded invocation.
// The URL is asserted positionally (last arg) rather than by exact argv so
// these tests survive changes to how the URL is passed to the browser.
func readLoggedURLs(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // browser never invoked
		}
		t.Fatalf("failed to read log %s: %v", logPath, err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		lines = append(lines, fields[len(fields)-1])
	}
	return lines
}

// waitForLoggedURLs polls readLoggedURLs until at least want invocations
// have been logged or the timeout expires. BrowserRule.Launch uses
// cmd.Start(), which is asynchronous, so the fake browser may not have
// written its log line by the time handleURL returns.
func waitForLoggedURLs(t *testing.T, logPath string, want int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := readLoggedURLs(t, logPath); len(got) >= want {
			return got
		}
		if time.Now().After(deadline) {
			return readLoggedURLs(t, logPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHandleURLRoutesByRule(t *testing.T) {
	workScript, workLog := fakeBrowser(t, "work-browser")
	defaultScript, defaultLog := fakeBrowser(t, "default-browser")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]

rule work {
  browser_cmd = [%q]
  match = "matchHostname('github.com')"
}
`, defaultScript, workScript))

	rules, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "https://github.com/some/repo"); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}
	if got := waitForLoggedURLs(t, workLog, 1); len(got) != 1 || got[0] != "https://github.com/some/repo" {
		t.Errorf("work browser invocations = %v, want [https://github.com/some/repo]", got)
	}
	if got := readLoggedURLs(t, defaultLog); got != nil {
		t.Errorf("default browser should not have been invoked, got %v", got)
	}

	if err := handleURL(rules, "https://example.com/page"); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}
	if got := waitForLoggedURLs(t, defaultLog, 1); len(got) != 1 || got[0] != "https://example.com/page" {
		t.Errorf("default browser invocations = %v, want [https://example.com/page]", got)
	}
	if got := readLoggedURLs(t, workLog); len(got) != 1 {
		t.Errorf("work browser should still have only 1 invocation, got %v", got)
	}
}

func TestHandleURLFirstMatchWins(t *testing.T) {
	firstScript, firstLog := fakeBrowser(t, "first")
	secondScript, secondLog := fakeBrowser(t, "second")
	defaultScript, defaultLog := fakeBrowser(t, "default")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]

rule first {
  browser_cmd = [%q]
  match = "matchHostname('example.com')"
}

rule second {
  browser_cmd = [%q]
  match = "matchHostRegexp('example\\\\.com$')"
}
`, defaultScript, firstScript, secondScript))

	rules, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "https://example.com"); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}
	if got := waitForLoggedURLs(t, firstLog, 1); len(got) != 1 {
		t.Errorf("first rule should have matched, invocations = %v", got)
	}
	if got := readLoggedURLs(t, secondLog); got != nil {
		t.Errorf("second rule should not have been tried, invocations = %v", got)
	}
	if got := readLoggedURLs(t, defaultLog); got != nil {
		t.Errorf("default browser should not have been invoked, invocations = %v", got)
	}
}

func TestHandleURLOuterInvalidURL(t *testing.T) {
	script, log := fakeBrowser(t, "browser")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]
`, script))

	rules, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "http://[::1"); err == nil {
		t.Error("expected error for unparseable URL, got nil")
	}
	if got := readLoggedURLs(t, log); got != nil {
		t.Errorf("browser should not have been invoked, got %v", got)
	}
}

func TestHandleURLMultipleURLs(t *testing.T) {
	workScript, workLog := fakeBrowser(t, "work")
	defaultScript, defaultLog := fakeBrowser(t, "default")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]

rule work {
  browser_cmd = [%q]
  match = "matchHostname('github.com')"
}
`, defaultScript, workScript))

	rules, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	for _, u := range []string{
		"https://github.com/a",
		"https://example.com",
		"https://github.com/b",
		"https://example.org",
	} {
		if err := handleURL(rules, u); err != nil {
			t.Fatalf("handleURL(%q) failed: %v", u, err)
		}
	}

	// The fake browsers are launched asynchronously (Launch uses Start()),
	// so log line order is not deterministic; compare sorted.
	work := waitForLoggedURLs(t, workLog, 2)
	sort.Strings(work)
	if len(work) != 2 || work[0] != "https://github.com/a" || work[1] != "https://github.com/b" {
		t.Errorf("work browser invocations = %v, want [github.com/a github.com/b]", work)
	}
	defaults := waitForLoggedURLs(t, defaultLog, 2)
	sort.Strings(defaults)
	if len(defaults) != 2 || defaults[0] != "https://example.com" || defaults[1] != "https://example.org" {
		t.Errorf("default browser invocations = %v, want [example.com example.org]", defaults)
	}
}
