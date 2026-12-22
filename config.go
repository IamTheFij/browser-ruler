package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/hashicorp/hcl/v2/hclsimple"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	// Only a successful stat counts as "exists"; other errors (e.g.
	// permissions) mean we cannot confirm the file and should not claim it.
	return err == nil
}

// Config is the full set of configuration required
type Config struct {
	DefaultBrowserCommand []string            `hcl:"default_browser_cmd"`
	Debug                 bool                `hcl:"debug,optional"`
	Rules                 []BrowserRuleConfig `hcl:"rule,block"`
}

// BrowserRuleConfig represents a BrowserRule
type BrowserRuleConfig struct {
	Name           string   `hcl:"name,label"`
	BrowserCommand []string `hcl:"browser_cmd"`
	MatchExpr      string   `hcl:"match"`
}

// MatchEnv is the environment available to match expressions. The expr
// language resolves variables and helpers by their Go field and method
// names, so config expressions reference them as FullUrl, Hostname, URL,
// MatchHostname(...), and so on.
type MatchEnv struct {
	FullUrl  string
	Hostname string
	URL      *url.URL
}

// MatchNever returns a MatchFunc that never matches.
func (MatchEnv) MatchNever(dest url.URL) bool {
	return false
}

// MatchHostname returns a MatchFunc that matches when the URL hostname is
// exactly equal to any of the given hostnames.
func (MatchEnv) MatchHostname(hostnames ...string) MatchFunc {
	return func(dest url.URL) bool {
		for _, host := range hostnames {
			if host == dest.Hostname() {
				return true
			}
		}
		return false
	}
}

// MatchSubdomains returns a MatchFunc that matches any subdomain of any of
// the given domains, e.g. MatchSubdomains("example.com") matches
// "www.example.com" and "a.b.example.com". The bare domains themselves do
// not match; to include them, combine with MatchHostname, e.g.
// MatchAny(MatchSubdomains("example.com"), MatchHostname("example.com")).
func (MatchEnv) MatchSubdomains(domains ...string) MatchFunc {
	return func(dest url.URL) bool {
		host := dest.Hostname()
		for _, domain := range domains {
			// The leading dot ensures "notexample.com" does not match
			// "example.com", and that the bare domain itself does not.
			if strings.HasSuffix(host, "."+domain) {
				return true
			}
		}
		return false
	}
}

// MatchHostRegexp returns a MatchFunc that matches when the URL hostname
// matches any of the given regular expressions.
func (MatchEnv) MatchHostRegexp(hostRegexp ...string) MatchFunc {
	matchers := []*regexp.Regexp{}
	for _, s := range hostRegexp {
		matchers = append(matchers, regexp.MustCompile(s))
	}
	return func(dest url.URL) bool {
		for _, matcher := range matchers {
			if matcher.MatchString(dest.Hostname()) {
				return true
			}
		}
		return false
	}
}

// MatchRegexp returns a MatchFunc that matches when the full URL string
// matches any of the given regular expressions.
func (MatchEnv) MatchRegexp(urlRegexp ...string) MatchFunc {
	matchers := []*regexp.Regexp{}
	for _, s := range urlRegexp {
		matchers = append(matchers, regexp.MustCompile(s))
	}
	return func(dest url.URL) bool {
		for _, matcher := range matchers {
			if matcher.MatchString(dest.String()) {
				return true
			}
		}
		return false
	}
}

// MatchAny returns a MatchFunc that matches when any of the given
// MatchFuncs match.
func (MatchEnv) MatchAny(matchFuncs ...MatchFunc) MatchFunc {
	return func(dest url.URL) bool {
		for _, f := range matchFuncs {
			if f(dest) {
				return true
			}
		}
		return false
	}
}

// MatchFunc converts a boolean into a MatchFunc that always returns it,
// letting custom expr conditions be used as match rules.
func (MatchEnv) MatchFunc(foundMatch bool) MatchFunc {
	return func(_ url.URL) bool {
		return foundMatch
	}
}

// MakeMatchFunc compiles a match expression into a MatchFunc. Compilation
// happens once, up front, so syntax and type errors in the expression are
// reported when the config is loaded rather than silently at match time.
// l, when set, receives diagnostics for errors during evaluation.
func MakeMatchFunc(matchExpr string, l *logger) (MatchFunc, error) {
	program, err := expr.Compile(matchExpr, expr.Env(MatchEnv{}))
	if err != nil {
		return nil, fmt.Errorf("failed compiling match func from expression %s: %w", matchExpr, err)
	}

	return func(dest url.URL) bool {
		matchFuncExpr, err := expr.Run(program, MatchEnv{
			FullUrl:  dest.String(),
			Hostname: dest.Hostname(),
			URL:      &dest,
		})
		if err != nil {
			// Evaluation failures are logged, not fatal: one broken rule
			// should not stop other rules (or the default) from applying.
			l.errorf("browser-ruler: error evaluating %s: %v", matchExpr, err)
			return false
		}

		matchFunc, ok := matchFuncExpr.(MatchFunc)
		if !ok {
			l.errorf("browser-ruler: expression %s did not evaluate to a MatchFunc", matchExpr)
			return false
		}
		return matchFunc(dest)
	}, nil
}

// LoadConfig reads rules from the config file at path. l, when set, receives
// diagnostics; if the config sets debug = true, debug tracing is enabled on
// it (the --debug flag does the same, so either opts in).
func LoadConfig(path string, l *logger) ([]BrowserRule, error) {
	rules := []BrowserRule{}
	var config Config
	err := hclsimple.DecodeFile(path, nil, &config)
	if err != nil {
		return nil, fmt.Errorf("could not read config at %s: %w", path, err)
	}

	if config.Debug {
		l.enableDebug()
	}

	var configErrors []error

	for _, rule := range config.Rules {
		if len(rule.BrowserCommand) < 1 {
			configErrors = append(
				configErrors,
				fmt.Errorf("failed to build rule %s: missing browser command", rule.Name),
			)
			continue
		}

		matchFunc, err := MakeMatchFunc(rule.MatchExpr, l)
		if err != nil {
			configErrors = append(
				configErrors,
				fmt.Errorf("failed to compile match expression for %s: %w", rule.Name, err),
			)
			continue
		}

		rules = append(rules, BrowserRule{
			name:      rule.Name,
			matchExpr: rule.MatchExpr,
			command:   rule.BrowserCommand[0],
			args:      rule.BrowserCommand[1:],
			matcher:   matchFunc,
		})
	}

	if len(configErrors) > 0 {
		return nil, errors.Join(configErrors...)
	}

	if len(config.DefaultBrowserCommand) < 1 {
		return nil, fmt.Errorf("default_browser_cmd must specify a command")
	}

	// Add default browser rule to the end
	rules = append(rules, BrowserRule{
		name:      "default",
		matchExpr: "default_browser_cmd",
		command:   config.DefaultBrowserCommand[0],
		args:      config.DefaultBrowserCommand[1:],
		matcher:   defaultBrowser,
	})

	return rules, nil
}

func DefaultConfigPath() (string, error) {
	appName := "browser-ruler"

	// Check XDG_CONFIG_HOME
	dir, err := os.UserConfigDir()
	if err == nil {
		configPath := filepath.Join(dir, appName, "config.hcl")
		if fileExists(configPath) {
			return configPath, nil
		}
	}

	dir, err = os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not find a config dir or home dir to look for config file. Specify one with -config: %w", err)
	}

	configPath := filepath.Join(dir, "."+appName+".hcl")
	if fileExists(configPath) {
		return configPath, nil
	}

	return "", fmt.Errorf("no config file found in config dir or home dir")
}
