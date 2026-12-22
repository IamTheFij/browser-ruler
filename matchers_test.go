package main

import (
	"net/url"
	"testing"
)

// parseURL is a test helper that parses a raw URL string and fails the test
// on a parse error.
func parseURL(t *testing.T, raw string) url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("unexpected parse error for %q: %v", raw, err)
	}
	return *u
}

func TestMatchHostname(t *testing.T) {
	tests := []struct {
		name      string
		hostnames []string
		rawURL    string
		want      bool
	}{
		{"exact match single", []string{"github.com"}, "https://github.com/foo", true},
		{"exact match multiple", []string{"github.com", "youtube.com"}, "https://youtube.com/watch", true},
		{"no match", []string{"github.com"}, "https://example.com", false},
		{"port is ignored", []string{"github.com"}, "https://github.com:8443/x", true},
		{"path is ignored", []string{"github.com"}, "https://github.com/a/b?c=d", true},
		{"subdomain does not match", []string{"github.com"}, "https://www.github.com", false},
		{"empty hostname does not match", []string{"github.com"}, "https:///no-host", false},
		// Documents current behavior: matching is case-sensitive. Whether this
		// should be normalized is an open question, not asserted as correct.
		{"case sensitive", []string{"github.com"}, "https://GitHub.com", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := (MatchEnv{}).MatchHostname(tt.hostnames...)
			if got := f(parseURL(t, tt.rawURL)); got != tt.want {
				t.Errorf("matchHostname(%v)(%q) = %v, want %v", tt.hostnames, tt.rawURL, got, tt.want)
			}
		})
	}
}

func TestMatchSubdomains(t *testing.T) {
	tests := []struct {
		name    string
		domains []string
		rawURL  string
		want    bool
	}{
		{"subdomain matches", []string{"example.com"}, "https://www.example.com", true},
		{"deep subdomain matches", []string{"example.com"}, "https://a.b.c.example.com", true},
		{"multiple domains", []string{"example.com", "test.org"}, "https://mail.test.org", true},
		{"bare domain does not match", []string{"example.com"}, "https://example.com", false},
		{"unrelated domain does not match", []string{"example.com"}, "https://example.org", false},
		{"suffix without dot does not match", []string{"example.com"}, "https://notexample.com", false},
		{"hostname equal to parent suffix does not match", []string{"www.example.com"}, "https://example.com", false},
		{"port is ignored", []string{"example.com"}, "https://www.example.com:8443/x", true},
		{"no domains never matches", []string{}, "https://www.example.com", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := (MatchEnv{}).MatchSubdomains(tt.domains...)
			if got := f(parseURL(t, tt.rawURL)); got != tt.want {
				t.Errorf("MatchSubdomains(%v)(%q) = %v, want %v", tt.domains, tt.rawURL, got, tt.want)
			}
		})
	}
}

func TestMatchSubdomainsInclusivePattern(t *testing.T) {
	// The documented pattern for including the bare domain: combine
	// MatchSubdomains with MatchHostname.
	f := (MatchEnv{}).MatchAny(
		(MatchEnv{}).MatchSubdomains("example.com"),
		(MatchEnv{}).MatchHostname("example.com"),
	)
	for _, rawURL := range []string{
		"https://example.com",
		"https://www.example.com",
		"https://a.b.example.com",
	} {
		if !f(parseURL(t, rawURL)) {
			t.Errorf("inclusive pattern should match %q", rawURL)
		}
	}
	if f(parseURL(t, "https://notexample.com")) {
		t.Error("inclusive pattern should not match notexample.com")
	}
}

func TestMatchHostRegexp(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		rawURL   string
		want     bool
	}{
		{"simple match", []string{`^github\.com$`}, "https://github.com/x", true},
		{"no match", []string{`^github\.com$`}, "https://gitlab.com/x", false},
		{"subdomain pattern", []string{`\.github\.com$`}, "https://www.github.com", true},
		{"subdomain pattern misses apex", []string{`\.github\.com$`}, "https://github.com", false},
		{"multiple patterns", []string{`^a\.com$`, `^b\.com$`}, "https://b.com", true},
		{"special chars in url ignored", []string{`^github\.com$`}, "https://github.com/(unmatched", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := (MatchEnv{}).MatchHostRegexp(tt.patterns...)
			if got := f(parseURL(t, tt.rawURL)); got != tt.want {
				t.Errorf("matchHostRegexp(%v)(%q) = %v, want %v", tt.patterns, tt.rawURL, got, tt.want)
			}
		})
	}
}

func TestMatchRegexp(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		rawURL   string
		want     bool
	}{
		{"matches full url", []string{`https://example\.com/path$`}, "https://example.com/path", true},
		{"query string participates", []string{`\?private$`}, "https://example.com/x?private", true},
		{"no match", []string{`https://example\.com/`}, "https://other.com", false},
		{"multiple patterns", []string{`^https://`, `mailto:`}, "mailto:someone@example.com", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := (MatchEnv{}).MatchRegexp(tt.patterns...)
			if got := f(parseURL(t, tt.rawURL)); got != tt.want {
				t.Errorf("matchRegexp(%v)(%q) = %v, want %v", tt.patterns, tt.rawURL, got, tt.want)
			}
		})
	}
}

func TestMatchAny(t *testing.T) {
	tests := []struct {
		name  string
		url   string
		want  bool
		funcs []MatchFunc
	}{
		{
			name:  "first matches",
			url:   "https://a.com",
			want:  true,
			funcs: []MatchFunc{(MatchEnv{}).MatchHostname("a.com"), (MatchEnv{}).MatchHostname("b.com")},
		},
		{
			name:  "second matches",
			url:   "https://b.com",
			want:  true,
			funcs: []MatchFunc{(MatchEnv{}).MatchHostname("a.com"), (MatchEnv{}).MatchHostname("b.com")},
		},
		{
			name:  "none match",
			url:   "https://c.com",
			want:  false,
			funcs: []MatchFunc{(MatchEnv{}).MatchHostname("a.com"), (MatchEnv{}).MatchHostname("b.com")},
		},
		{
			name:  "no functions never matches",
			url:   "https://a.com",
			want:  false,
			funcs: []MatchFunc{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := (MatchEnv{}).MatchAny(tt.funcs...)
			if got := f(parseURL(t, tt.url)); got != tt.want {
				t.Errorf("matchAny(...)(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestMatchNever(t *testing.T) {
	if (MatchEnv{}).MatchNever(parseURL(t, "https://anything.example")) {
		t.Error("matchNever should never match")
	}
}

func TestDefaultBrowser(t *testing.T) {
	if !defaultBrowser(parseURL(t, "https://anything.example")) {
		t.Error("defaultBrowser should always match")
	}
}
