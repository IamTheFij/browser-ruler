# browser-ruler

A small program that allows writing rules to determine which browser to launch based on the URL

Tested on an Ubuntu and Pop_OS! system but should work on anything that supports xdg

## Configuration

When launched, configuration will be read first from the `-config` option, if provided, then from `$XDG_CONFIG_HOME/browser-ruler/config.hcl`, if found, and then from `$HOME/.browser-ruler.hcl`. If none of these are found, it will print an error to stderr and exit.

A successful run is silent: nothing on stdout, nothing on stderr, exit status 0. Errors (unreadable config, invalid rules, unopenable URLs) are reported one per line to stderr with a non-zero exit status; when several URLs are given, all of them are processed even if some fail. Use `--debug` to see what was evaluated (`debug = true` in the config enables it too, for launches where flags can't be passed):

```
browser-ruler --debug https://github.com/some/repo
# [debug] url: https://github.com/some/repo -> scheme="https" host="github.com" path="/some/repo"
# [debug] rule "work" (MatchHostname('github.com')): match
# [debug] executing: flatpak run org.chromium.Chromium -- https://github.com/some/repo
# [debug] exit: ok
```

In debug mode the rule trace is printed to stderr for each URL (each rule's match/no-match verdict in order, stopping at the first match) along with the command being executed, and browser-ruler waits for each browser command to exit so its status is reported. Normal mode launches browsers fire-and-forget.

### Logs

When browser-ruler is launched from a desktop environment (as the default
browser handler), stderr goes nowhere — a config typo or missing browser
looks like a mysterious no-op. Run with `--log` and every message (errors
always; the debug trace when debugging is enabled) is also written, with
timestamps, to:

    $XDG_STATE_HOME/browser-ruler/browser-ruler.log   (default: ~/.local/state/...)

The log is rotated on each launch: the newest run is always in
`browser-ruler.log` and the previous one is kept as `browser-ruler.log.1`.
Failing to open or rotate the log is a warning, never a failure — URLs keep
being opened. The bundled `browserRuler.desktop` already passes `--log`, so
desktop launches log automatically; when debugging "links don't open"
reports, this file is the first place to look. (For live monitoring across
repeated launches use `tail -F`, which follows rotation; plain `tail -f`
sticks to the renamed file.)

Config files are in the HCL config language with a schema defined below.

```hcl
default_browser_cmd = list(string)
debug = bool   # optional; same as --debug

rule [label] {
    browser_cmd = list(string)
    match = string
}
```

Rules are evaluated in the order they appear in the config file, and the
**first rule that matches wins**: its `browser_cmd` is launched and no later
rules are tried. Put more specific rules above more general ones. If no rule
matches, `default_browser_cmd` is used.

To see some detailed samples, check out `sample-config.hcl`.

### URL arguments

For each matched URL, browser-ruler runs `browser_cmd` with the URL appended
as the final argument, preceded by `--` as an argument separator, e.g.:

```
firefox -- https://example.com
```

Most browsers accept `--` (or ignore it), but this is not universal: if the
program you configure does not handle `--`, it will likely receive it as a
literal argument and misbehave. In that case, point `browser_cmd` at a small
wrapper script that strips it, or pick a different invocation for that
browser.

### Writing a MatchFunc

> **v2 note:** match helpers are now exported methods on the match
> environment. Config expressions use the exported names —
> `MatchHostname(...)` instead of `matchHostname(...)` — and reference URL
> variables as `Hostname`, `FullUrl`, and `URL`. v1 (lowercase) names are
> rejected at config load with a compile error.

The `match` expression in the config should be a `MatchFunc`. This can done by using any of the helper methods available:

```go
// accepts any number of hostnames and returns a match function that matches the hostname against any of them
MatchHostname(...string) MatchFunc
// accepts any number of domains and returns a match function that matches any subdomain of them
// (the bare domains themselves do not match; combine with MatchHostname to include them)
MatchSubdomains(...string) MatchFunc
// accepts any number of regexps and returns a match function that matches the hostname against any of them
MatchHostRegexp(...string) MatchFunc
// accepts any number of regexps and returns a match function that matches the full url string against any of them
MatchRegexp(...string) MatchFunc
// accepts any number of MatchFuncs and returns a new match function that matches against any of them
MatchAny(...MatchFunc) MatchFunc
// accepts a boolean and returns a match function that always returns it
MatchFunc(bool) MatchFunc
// returns a match function that never matches
MatchNever MatchFunc
```

If you want more flexibility, you can write your own using the [`expr`](https://github.com/expr-lang/expr) language. Generally, this language gives you the power to write an expression that evaluates to a boolean using exposed variables. Additionally, a helper exists to convert a `bool` value into a `MatchFunc`. For example:

```
MatchFunc(Hostname endsWith "google.com")
```

The following variables are available for building custom match expressions.

```
Hostname: the requested URL hostname
FullUrl: the full string of the requested URL
URL: a pointer to the Go url.URL struct of the requested URL. Fields
(Path, RawQuery, Fragment, Scheme, Host, ...) and methods (Hostname(), ...)
are accessible through it.
MatchFunc(bool) MatchFunc: constructs a match function from a bool value
```

## Installation

### Linux

    make install set-default

### macOS

    make install-macos

`install-macos` builds a `BrowserRuler.app` bundle and installs it to
`~/Applications` (override with `APP_INSTALL_PATH=/Applications`). macOS
delivers links to apps as Apple Events rather than command-line arguments,
so the bundle's executable is a tiny AppleScript applet (compiled at install
time with `osacompile`, part of macOS itself) whose `open location` handler
forwards the URL to the Go binary sitting next to it in `Contents/MacOS`.
The bundle declares the `http` and `https` URL schemes.

macOS does not allow setting the default browser programmatically, so finish
with one click:

    make set-default-macos  # prints the instructions

Open *System Settings → Desktop & Dock → Default web browser* and choose
"Browser Ruler".

On macOS the default config file location is
`~/Library/Application Support/browser-ruler/config.hcl`. Browsers are
launched via the `open` command, e.g.:

```hcl
default_browser_cmd = ["open", "-n", "-a", "Safari"]

rule work {
    browser_cmd = ["open", "-n", "-a", "Firefox"]
    match = "MatchHostname('github.com')"
}

rule chrome {
    browser_cmd = [
        "open",
        "-n",
        "-a",
        "Google Chrome",
        "--args",
        "--profile-directory=Default"
    ]
    match = "MatchHostname('google.com')"
}
```

## Tests

Run `make test` (or plain `go test ./...`). Linting runs through [pre-commit](https://pre-commit.com): install the hooks once with `make install-hooks`, then check everything with `make lint` (or just let the hooks run on commit). The suite has no external dependencies or fixtures:

- `matchers_test.go`, `config_test.go` — unit tests for the match functions
  and config loading, including error and edge cases (invalid expressions,
  empty commands, schemeless handling).
- `handleurl_test.go` — integration tests for `handleURL` and `BrowserRule`
  using fake browser shell scripts that log their arguments, so no real
  browser is launched.
- `log_test.go` — unit tests for the log tee, timestamps, and the
  debug-gated trace.
- `system_test.go` — end-to-end tests that build the binary and exercise the
  real CLI (flags, config discovery, routing, `--log` file logging).
