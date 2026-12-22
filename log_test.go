package main

import (
	"regexp"
	"strings"
	"testing"
)

// timestampPattern matches the "2006-01-02 15:04:05 " prefix every log line
// carries, so log output remains sortable and dated after the fact.
var timestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} `)

func TestLoggerTeesToStderrAndFile(t *testing.T) {
	var stderr, file strings.Builder
	l := &logger{stderr: &stderr, file: &file, debug: true}

	l.debugf("hello %d", 1)
	l.errorf("bad %s", "thing")

	for name, got := range map[string]string{"stderr": stderr.String(), "file": file.String()} {
		lines := strings.Split(strings.TrimSpace(got), "\n")
		if len(lines) != 2 {
			t.Errorf("%s: got %d lines, want 2:\n%s", name, len(lines), got)
			continue
		}
		for _, line := range lines {
			if !timestampPattern.MatchString(line) {
				t.Errorf("%s: line missing timestamp prefix: %q", name, line)
			}
		}
		if !strings.Contains(got, "[debug] hello 1") {
			t.Errorf("%s: missing debug line:\n%s", name, got)
		}
		if !strings.Contains(got, "bad thing") {
			t.Errorf("%s: missing error line:\n%s", name, got)
		}
	}
}

// Errors are logged even when debug tracing is off; debug lines are not.
func TestLoggerErrorAlwaysLogged(t *testing.T) {
	var stderr strings.Builder
	l := &logger{stderr: &stderr} // debug defaults to false

	l.debugf("should not appear")
	l.errorf("should appear")

	got := stderr.String()
	if strings.Contains(got, "should not appear") {
		t.Errorf("debugf wrote with debug disabled:\n%s", got)
	}
	if !strings.Contains(got, "should appear") {
		t.Errorf("errorf wrote with debug disabled:\n%s", got)
	}
}

// A nil logger is valid and discards everything, so non-debug call sites
// (and tests) never need nil checks.
func TestNilLoggerIsNoop(t *testing.T) {
	var l *logger
	l.debugf("ignored %d", 1)
	l.errorf("also ignored")
	l.enableDebug() // must not panic
	if l.debugEnabled() {
		t.Error("nil logger should never report debug enabled")
	}
}
