package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// MatchFunc is a signature for a function to match a URL
type MatchFunc func(url.URL) bool

// A BrowserRule is a rule that will launch a browser, if matched
type BrowserRule struct {
	name      string
	matchExpr string
	matcher   MatchFunc
	command   string
	args      []string
}

// IsMatched will check to see the rule matches the provided URL
func (r BrowserRule) IsMatched(dest url.URL) bool {
	return r.matcher(dest)
}

// Launch will launch the browser with the provided URL
func (r BrowserRule) Launch(dest url.URL) error {
	return r.launch(dest, nil)
}

// launch runs the browser command with the URL appended. When debug tracing
// is on, the command line is logged and the process is waited on so an
// instantly-failing command is visible; otherwise the browser is launched
// fire-and-forget, which is what a default-browser handler wants.
func (r BrowserRule) launch(dest url.URL, l *logger) error {
	args := append(slices.Clone(r.args), "--", dest.String())
	cmd := exec.Command(r.command, args...)

	l.debugf("executing: %s %s", r.command, strings.Join(args, " "))

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("rule %q: failed to launch %q: %w", r.name, r.command, err)
	}

	if l.debugEnabled() {
		if err := cmd.Wait(); err != nil {
			l.debugf("exit: %v", err)
		} else {
			l.debugf("exit: ok")
		}
	}

	return nil
}

// Always returns true
func defaultBrowser(dest url.URL) bool {
	return true
}

func handleURL(browserRules []BrowserRule, urlString string, l *logger) error {
	dest, err := url.Parse(urlString)
	if err != nil {
		return fmt.Errorf("failed to parse url: %s, %w", urlString, err)
	}

	// url.Parse is lenient: "example.com" parses fine but has no scheme or
	// hostname, which would match nothing and silently do nothing. Reject it
	// so the user learns their input was not handled.
	if dest.Scheme == "" || dest.Hostname() == "" {
		return fmt.Errorf("url %q has no scheme or hostname", urlString)
	}

	l.debugf("url: %s -> scheme=%q host=%q path=%q", dest.String(), dest.Scheme, dest.Hostname(), dest.Path)

	// Rules are evaluated in order; the first match wins.
	for _, rule := range browserRules {
		matched := rule.IsMatched(*dest)
		verdict := "no match"
		if matched {
			verdict = "match"
		}
		l.debugf("rule %q (%s): %s", rule.name, rule.matchExpr, verdict)
		if matched {
			return rule.launch(*dest, l)
		}
	}

	// Unreachable in practice: the default rule always matches.
	return nil
}

// fatalf logs a user-facing error (to stderr and the log file) and exits
// non-zero without a stack trace. Reserve panic for programming errors;
// everything a user can act on (bad config, bad URL, missing browser) is a
// clean message.
func fatalf(l *logger, format string, args ...any) {
	l.errorf("browser-ruler: "+format, args...)
	os.Exit(1)
}

func main() {
	configPath := flag.String("config", "", "Path to config file, otherwise it will default to $XDG_CONFIG_HOME/browser-ruler/config.hcl or $HOME/.browser-ruler.hcl")
	debug := flag.Bool("debug", false, "print rule matching and launched commands, and wait for each browser command to exit; debug = true in the config enables this too")
	logToFile := flag.Bool("log", false, "in addition to stderr, write messages to the log file in the user state directory ($XDG_STATE_HOME/browser-ruler/browser-ruler.log; the previous run is kept as .log.1); intended for desktop launches where stderr is not visible")
	flag.Parse()

	l := &logger{stderr: os.Stderr, debug: *debug}
	if *logToFile {
		f, err := openLogFile()
		if err != nil {
			// File logging is best-effort: a failure to open the log
			// should not stop URLs from being opened.
			fmt.Fprintf(os.Stderr, "browser-ruler: warning: file logging disabled: %v\n", err)
		} else {
			defer func() { _ = f.Close() }()
			l.file = f
		}
	}

	// What was passed in matters when a desktop file hands us a mangled URL.
	l.debugf("argv: %q", flag.Args())

	// Read config path from option or find default
	if *configPath == "" {
		defaultConfigPath, err := DefaultConfigPath()
		if err != nil {
			fatalf(l, "%v", err)
		}
		configPath = &defaultConfigPath
	}

	// Read rules from config path. LoadConfig enables debug tracing when the
	// config sets debug = true.
	browserRules, err := LoadConfig(*configPath, l)
	if err != nil {
		fatalf(l, "%v", err)
	}

	// For each url, run the matcher. Every URL is processed even if earlier
	// ones failed, so one bad URL does not drop the rest; failures are
	// reported individually and reflected in the exit status.
	var failures int
	for _, urlString := range flag.Args() {
		if err := handleURL(browserRules, urlString, l); err != nil {
			l.errorf("browser-ruler: %v", err)
			failures++
		}
	}
	if failures > 0 {
		os.Exit(1)
	}
}
