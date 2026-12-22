package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// logger writes timestamped messages to stderr and, when --log is set, to a
// log file in the user's state directory. Errors are always logged;
// debug-trace messages are only logged when debug is enabled (via the
// --debug flag or debug = true in the config). A nil *logger is valid and
// discards everything, which keeps call sites in tests quiet.
type logger struct {
	debug  bool
	stderr io.Writer
	file   io.Writer
}

// debugEnabled reports whether debug tracing is on.
func (l *logger) debugEnabled() bool {
	return l != nil && l.debug
}

// enableDebug turns on debug tracing. It is safe on a nil logger.
func (l *logger) enableDebug() {
	if l != nil {
		l.debug = true
	}
}

// debugf logs a debug trace message; it does nothing unless debug is enabled.
func (l *logger) debugf(format string, args ...any) {
	if !l.debugEnabled() {
		return
	}
	l.out("[debug] "+format, args...)
}

// errorf logs an error message. Errors are always logged, debug or not.
func (l *logger) errorf(format string, args ...any) {
	if l == nil {
		return
	}
	l.out(format, args...)
}

// out writes one timestamped line to stderr and the log file, if any. Write
// failures are ignored: logging is best-effort and must never interfere with
// opening URLs.
func (l *logger) out(format string, args ...any) {
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	// Errors are deliberately ignored: logging is best-effort.
	_, _ = io.WriteString(l.stderr, line)
	if l.file != nil {
		_, _ = io.WriteString(l.file, line)
	}
}

// userStateDir returns the XDG state directory: $XDG_STATE_HOME when set to
// an absolute path, otherwise the specification's default of
// $HOME/.local/state. (The standard library has no UserStateDir helper.)
func userStateDir() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("XDG_STATE_HOME is not an absolute path: %s", dir)
		}
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state"), nil
}

// logFilePath returns the path of the log file used with --log.
func logFilePath() (string, error) {
	stateDir, err := userStateDir()
	if err != nil {
		return "", fmt.Errorf("cannot find user state directory: %w", err)
	}
	return filepath.Join(stateDir, "browser-ruler", "browser-ruler.log"), nil
}

// openLogFile creates the log directory if needed and opens the log file,
// rotating any existing log to .log.1 first: the newest run is always at
// path, and the previous run survives for one more launch. Each launch is
// short and self-contained, so a full history would not earn its keep.
func openLogFile() (io.WriteCloser, error) {
	path, err := logFilePath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("cannot create log directory: %w", err)
	}
	if fileExists(path) {
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, fmt.Errorf("cannot rotate log file %s: %w", path, err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("cannot open log file %s: %w", path, err)
	}
	return f, nil
}
