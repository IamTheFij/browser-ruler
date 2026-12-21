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
  match = "MatchHostname('github.com')"
}
`, defaultScript, workScript))

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "https://github.com/some/repo", nil); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}
	if got := waitForLoggedURLs(t, workLog, 1); len(got) != 1 || got[0] != "https://github.com/some/repo" {
		t.Errorf("work browser invocations = %v, want [https://github.com/some/repo]", got)
	}
	if got := readLoggedURLs(t, defaultLog); got != nil {
		t.Errorf("default browser should not have been invoked, got %v", got)
	}

	if err := handleURL(rules, "https://example.com/page", nil); err != nil {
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
  match = "MatchHostname('example.com')"
}

rule second {
  browser_cmd = [%q]
  match = "MatchHostRegexp('example\\\\.com$')"
}
`, defaultScript, firstScript, secondScript))

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "https://example.com", nil); err != nil {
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

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if err := handleURL(rules, "http://[::1", nil); err == nil {
		t.Error("expected error for unparseable URL, got nil")
	}
	if got := readLoggedURLs(t, log); got != nil {
		t.Errorf("browser should not have been invoked, got %v", got)
	}
}

// url.Parse is lenient: "example.com" parses fine but has no scheme or
// hostname, which would match nothing and silently do nothing. handleURL
// must reject such input with an error.
func TestHandleURLRejectsSchemelessURLs(t *testing.T) {
	script, log := fakeBrowser(t, "browser")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]
`, script))

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	for _, urlString := range []string{
		"example.com",
		"example.com/path?q=1",
		"/just-a-path",
		"",
	} {
		if err := handleURL(rules, urlString, nil); err == nil {
			t.Errorf("expected an error for schemeless url %q, got nil", urlString)
		}
	}

	if got := readLoggedURLs(t, log); got != nil {
		t.Errorf("browser should not have been invoked for schemeless urls, got %v", got)
	}
}

// Launch appends the URL to the rule's args; a plain append could write into
// spare capacity shared with the original command slice, so Launch clones
// first. Construct args aliasing a larger backing array (the exact situation
// that makes append destructive) and verify nothing outside the visible
// slice changes.
func TestLaunchDoesNotMutateRuleArgs(t *testing.T) {
	backing := make([]string, 0, 4)
	backing = append(backing, "true", "--new-window")
	full := backing[:cap(backing)] // observe the whole backing array
	before := fmt.Sprint(full)     // [true --new-window  ]

	rule := BrowserRule{
		command: "true",
		args:    backing[1:], // len 1, cap 3: append writes into backing
		matcher: defaultBrowser,
	}

	// Launch twice (as multiple URLs would) to expose aliasing.
	for i := 0; i < 2; i++ {
		if err := rule.Launch(parseURL(t, "https://example.com/x")); err != nil {
			t.Fatalf("Launch failed: %v", err)
		}
	}

	if after := fmt.Sprint(full); after != before {
		t.Errorf("Launch mutated the shared backing array: %q -> %q", before, after)
	}
	if after := fmt.Sprint(rule.args); after != "[--new-window]" {
		t.Errorf("rule.args itself changed: %s", after)
	}
}

// With a logger set, handleURL reports the parsed URL, each rule's match
// verdict in order, and the command it executes.
func TestHandleURLDebugTrace(t *testing.T) {
	workScript, workLog := fakeBrowser(t, "work")
	defaultScript, _ := fakeBrowser(t, "default")

	dir := t.TempDir()
	cfgPath := writeTempFile(t, dir, "config.hcl", fmt.Sprintf(`
default_browser_cmd = [%q]

rule other {
  browser_cmd = [%q]
  match = "MatchHostname('gitlab.com')"
}

rule work {
  browser_cmd = [%q]
  match = "MatchHostname('github.com')"
}
`, defaultScript, workScript, workScript))

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	var trace []string
	logf := func(format string, args ...any) {
		trace = append(trace, fmt.Sprintf(format, args...))
	}

	if err := handleURL(rules, "https://github.com/a", logf); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}

	joined := strings.Join(trace, "\n")
	for _, want := range []string{
		`url: https://github.com/a -> scheme="https" host="github.com" path="/a"`,
		`rule "other" (MatchHostname('gitlab.com')): no match`,
		`rule "work" (MatchHostname('github.com')): match`,
		"executing: " + workScript + " -- https://github.com/a",
		"exit: ok",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("debug trace missing %q; got:\n%s", want, joined)
		}
	}

	// The non-matching rule must not have been launched.
	if got := readLoggedURLs(t, workLog); len(got) != 1 {
		t.Errorf("work browser invocations = %v, want exactly 1", got)
	}

	// Without a logger, nothing is reported (silent success).
	if err := handleURL(rules, "https://github.com/b", nil); err != nil {
		t.Fatalf("handleURL failed: %v", err)
	}
	if len(trace) != 5 {
		t.Errorf("nil logger should produce no trace output, got %d lines", len(trace))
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
  match = "MatchHostname('github.com')"
}
`, defaultScript, workScript))

	rules, err := LoadConfig(cfgPath, nil)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	for _, u := range []string{
		"https://github.com/a",
		"https://example.com",
		"https://github.com/b",
		"https://example.org",
	} {
		if err := handleURL(rules, u, nil); err != nil {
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
