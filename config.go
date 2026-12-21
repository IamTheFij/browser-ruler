package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"

	"github.com/antonmedv/expr"
	"github.com/hashicorp/hcl/v2/hclsimple"
)

func fileExists(path string) bool {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return false
	}

	return true
}

// Config is the full set of configuration required
type Config struct {
	DefaultBrowserCommand []string            `hcl:"default_browser_cmd"`
	Rules                 []BrowserRuleConfig `hcl:"rule,block"`
}

// BrowserRuleConfig represents a BrowserRule
type BrowserRuleConfig struct {
	Name           string   `hcl:"name,label"`
	BrowserCommand []string `hcl:"browser_cmd"`
	MatchExpr      string   `hcl:"match"`
}

type MatchEnv struct {
	FullUrl  string  `expr:"fullUrl"`
	Hostname string  `expr:"hostname"`
	URL      url.URL `expr:"url"`
}

// Never returns true
func (MatchEnv) matchNever(dest url.URL) bool {
	return false
}

func (MatchEnv) matchHostname(hostnames ...string) MatchFunc {
	return func(dest url.URL) bool {
		for _, host := range hostnames {
			if host == dest.Hostname() {
				return true
			}
		}
		return false
	}
}

func (MatchEnv) matchHostRegexp(hostRegexp ...string) MatchFunc {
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

func (MatchEnv) matchRegexp(urlRegexp ...string) MatchFunc {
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

func (MatchEnv) matchAny(matchFuncs ...MatchFunc) MatchFunc {
	return func(dest url.URL) bool {
		for _, f := range matchFuncs {
			if f(dest) {
				return true
			}
		}
		return false
	}
}

func (MatchEnv) MatchFunc(foundMatch bool) MatchFunc {
	return func(_ url.URL) bool {
		return foundMatch
	}
}

func MakeMatchFunc(matchExpr string) (MatchFunc, error) {
	program, err := expr.Compile(matchExpr, expr.Env(MatchEnv{}))
	if err != nil {
		return nil, fmt.Errorf("failed compiling match func from rule %s: %w", matchExpr, err)
	}

	return func(dest url.URL) bool {
		matchFuncExpr, err := expr.Run(program, expr.Env(MatchEnv{
			FullUrl:  dest.String(),
			Hostname: dest.Hostname(),
			URL:      dest,
		}))
		if err != nil {
			fmt.Printf("Error evaluating rule %s: %v", matchExpr, err)
			return false
		}

		matchFunc, ok := matchFuncExpr.(MatchFunc)
		if !ok {
			fmt.Printf("Error evaluating rule %s. Did not evaluate to a MatchFunc.", matchExpr)
			return false
		}
		return matchFunc(dest)
	}, nil
}

func LoadConfig(path string) ([]BrowserRule, error) {
	rules := []BrowserRule{}
	var config Config
	err := hclsimple.DecodeFile(path, nil, &config)
	if err != nil {
		return nil, err
	}

	compileErrors := []error{fmt.Errorf("failed to load config at %s", path)}

	for _, rule := range config.Rules {
		matchFunc, err := MakeMatchFunc(rule.MatchExpr)
		if err != nil {
			compileErrors = append(
				compileErrors,
				fmt.Errorf("failed to compile match expression for %s: %w", rule.Name, err),
			)
		}
		if len(rule.BrowserCommand) < 1 {
			compileErrors = append(
				compileErrors,
				fmt.Errorf("failed to build rule %s: Missing browser command", rule.Name),
			)
		}
		rules = append(rules, BrowserRule{
			command: rule.BrowserCommand[0],
			args:    rule.BrowserCommand[1:],
			matcher: matchFunc,
		})
	}

	// We store a default config fail error in the compile errors slice, so >1 suggests a new error
	if len(compileErrors) > 1 {
		err = errors.Join(compileErrors...)
		return rules, err
	}

	// Add default browser rule to the end
	rules = append(rules, BrowserRule{
		command: config.DefaultBrowserCommand[0],
		args:    config.DefaultBrowserCommand[1:],
		matcher: defaultBrowser,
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
		return "", fmt.Errorf("Could not find a config dir or home dir to look for config file. Specify one with -config: %w", err)
	}

	configPath := filepath.Join(dir, "."+appName+".hcl")
	if fileExists(configPath) {
		return configPath, nil
	}

	return "", fmt.Errorf("no config file found in config dir or home dir")
}
