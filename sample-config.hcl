default_browser_cmd = ["firefox"]

# Optional: opt into debug tracing without the --debug flag (useful when
# launched from a desktop environment). Same effect as --debug: the rule
# trace is logged and browser-ruler waits for each browser command.
# debug = true

# The rule label doesn't matter
rule "Flatpak Chromium" {
  # Command and args, like with default. Note that the matched URL is
  # appended to this command as the final argument, preceded by "--" as an
  # argument separator (e.g. flatpak run org.chromium.Chromium -- <url>).
  # Most browsers accept "--", but if the program you use does not, point
  # this at a wrapper script that strips it.
  browser_cmd = ["flatpak", "run", "org.chromium.Chromium"]
  # match evaluates an expr that should result in a MatchFunc where the signature
  # is MatchFunc = func(url.URL) bool
  # There are several functions provided that contain common rules and help construct this.
  # provided are:
  #   MatchHostname(...string) MatchFunc
  #   MatchSubdomains(...string) MatchFunc
  #   MatchHostRegexp(...string) MatchFunc
  #   MatchRegexp(...string) MatchFunc
  #   MatchAny(...MatchFunc) MatchFunc
  #
  # Note that when using regex, any escapes need to be doubled. Once to escape the string
  # and a second time to escape the regexp char. So a literal `.` is represented as `\\.`
  #
  # For writing custom rules using expr, you can use the following variables:
  #   Hostname: the URL hostname
  #   FullUrl: the full string of the URL
  #   URL: a pointer to the Go url.URL struct that is being called. Its
  #        fields (Path, RawQuery, Fragment, Scheme, Host, ...) and methods
  #        (Hostname(), ...) are accessible, e.g. URL.Path == "/private"
  #
  # When using those, you can turn them into a MatchFunc using
  #   MatchFunc(bool) MatchFunc
  #
  # For example:
  #   MatchFunc(Hostname endsWith "example.com")
  # is equivalent to:
  #   MatchHostRegexp(".*\\.example\\.com$")
  match = "MatchHostname('google.com', 'youtube.com')"
}

rule "Firefox Private" {
  browser_cmd = ["firefox", "--private-window"]
  # For more complex rules, rules can span multiple lines using EOF syntax
  match = <<EOF
  MatchAny(
    MatchHostname('facebook.com'),
    MatchFunc(Hostname == 'instagram.com')
  )
  EOF
}

# Some additional sample browser commands with a match func that will never match
rule "Firefox New Window" {
  browser_cmd = ["firefox", "--new-window"]
  match = "MatchFunc(false)"
}

rule "Chromium" {
  browser_cmd = ["chromium-browser"]
  match = "MatchFunc(false)"
}

rule "Chromium New Window" {
  browser_cmd = ["chromium-browser", "--new-window"]
  match = "MatchNever"
}

rule "Chromium Incognito Window" {
  browser_cmd = ["chromium-browser", "--incognito"]
  match = "MatchNever"
}
