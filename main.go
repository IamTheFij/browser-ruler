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

// Logger prints debug information. A nil Logger means "no logging";
// functions that accept one must treat nil as a no-op.
type Logger func(format string, args ...any)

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

// launch runs the browser command with the URL appended. With a Logger set
// (debug mode), the command line is logged and the process is waited on so
// an instantly-failing command is visible; otherwise the browser is launched
// fire-and-forget, which is what a default-browser handler wants.
func (r BrowserRule) launch(dest url.URL, logf Logger) error {
	args := append(slices.Clone(r.args), "--", dest.String())
	cmd := exec.Command(r.command, args...)

	if logf != nil {
		logf("executing: %s %s", r.command, strings.Join(args, " "))
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("rule %q: failed to launch %q: %w", r.name, r.command, err)
	}

	if logf != nil {
		if err := cmd.Wait(); err != nil {
			logf("exit: %v", err)
		} else {
			logf("exit: ok")
		}
	}

	return nil
}

// Always returns true
func defaultBrowser(dest url.URL) bool {
	return true
}

func handleURL(browserRules []BrowserRule, urlString string, logf Logger) error {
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

	if logf != nil {
		logf("url: %s -> scheme=%q host=%q path=%q", dest.String(), dest.Scheme, dest.Hostname(), dest.Path)
	}

	// Rules are evaluated in order; the first match wins.
	for _, rule := range browserRules {
		matched := rule.IsMatched(*dest)
		if logf != nil {
			verdict := "no match"
			if matched {
				verdict = "match"
			}
			logf("rule %q (%s): %s", rule.name, rule.matchExpr, verdict)
		}
		if matched {
			return rule.launch(*dest, logf)
		}
	}

	// Unreachable in practice: the default rule always matches.
	return nil
}

// fatalf prints a user-facing error to stderr and exits non-zero without a
// stack trace. Reserve panic for programming errors; everything a user can
// act on (bad config, bad URL, missing browser) is a clean message.
func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "browser-ruler: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	configPath := flag.String("config", "", "Path to config file, otherwise it will default to $XDG_CONFIG_HOME/browser-ruler/config.hcl or $HOME/.browser-ruler.hcl")
	debug := flag.Bool("debug", false, "print rule matching and launched commands to stderr, and wait for each browser command to exit")
	flag.Parse()

	var logf Logger
	if *debug {
		logf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "[debug] "+format+"\n", args...)
		}
	}

	// Read config path from option or find default
	if *configPath == "" {
		defaultConfigPath, err := DefaultConfigPath()
		if err != nil {
			fatalf("%v", err)
		}
		configPath = &defaultConfigPath
	}

	// Read rules from config path
	browserRules, err := LoadConfig(*configPath, logf)
	if err != nil {
		fatalf("%v", err)
	}

	// For each url, run the matcher. Every URL is processed even if earlier
	// ones failed, so one bad URL does not drop the rest; failures are
	// reported individually and reflected in the exit status.
	var failures int
	for _, urlString := range flag.Args() {
		if err := handleURL(browserRules, urlString, logf); err != nil {
			fmt.Fprintf(os.Stderr, "browser-ruler: %v\n", err)
			failures++
		}
	}
	if failures > 0 {
		os.Exit(1)
	}
}
