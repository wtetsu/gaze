/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package logger

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func Test(t *testing.T) {
	for level := 0; level <= 4; level++ {
		Level(level)
		writeAll()
	}

	Colorful()

	for level := 0; level <= 4; level++ {
		Level(level)
		writeAll()
	}

	Plain()
	for level := 0; level <= 4; level++ {
		Level(level)
		Colorful()
	}
}

func writeAll() {
	Error("log(Error)")
	ErrorObject("log(ErrorObject)")

	Notice("log(Notice)")
	NoticeObject("log(NoticeObject)")
	NoticeWithBlank("log(NoticeWithBlank)")

	Info("log(Info)")
	//InfoObject("log")

	Debug("log(Debug)")
	DebugObject("log(DebugObject)")
}

// Each log must go, whole, to one writer: errors to the stderr side, the rest to the stdout side.
// A blank separator line comes before Error and NoticeWithBlank, except before the very first log.
func TestLogsGoToOneWriterEach(t *testing.T) {
	saveState(t)
	Level(DEBUG)
	for _, colorful := range []bool{false, true} {
		if colorful {
			Colorful()
		} else {
			Plain()
		}
		count = 0
		var stdout, stderr bytes.Buffer
		restore := Redirect(&stdout, &stderr)
		Info("a")
		NoticeWithBlank("b")
		Error("c")
		Debug("d")
		Notice("e")
		restore()

		if got, want := stripColor(stdout.String()), "a\n\nb\nd\ne\n"; got != want {
			t.Errorf("colorful=%v: stdout = %q, want %q", colorful, got, want)
		}
		if got, want := stripColor(stderr.String()), "\nc\n"; got != want {
			t.Errorf("colorful=%v: stderr = %q, want %q", colorful, got, want)
		}
	}
}

// The very first log has no separator line, whatever its kind.
func TestNoSeparatorBeforeFirstLog(t *testing.T) {
	saveState(t)
	Level(NORMAL)
	Plain()
	for _, log := range []func(){func() { Error("x") }, func() { NoticeWithBlank("x") }} {
		count = 0
		var stdout, stderr bytes.Buffer
		restore := Redirect(&stdout, &stderr)
		log()
		restore()
		if got := stdout.String() + stderr.String(); got != "x\n" {
			t.Errorf("got %q", got)
		}
	}
}

// Redirect must win over Plain() and Colorful() called while it is in effect, and restore must undo it.
func TestRedirectOutlivesModeChange(t *testing.T) {
	saveState(t)
	Level(NORMAL)
	Plain()
	var stderr bytes.Buffer
	restore := Redirect(nil, &stderr)
	Colorful()
	Plain()
	Error("x")
	restore()
	if !strings.Contains(stderr.String(), "x") {
		t.Errorf("stderr = %q", stderr.String())
	}

	out := captureOutput(t, func() { Error("y") })
	if !strings.Contains(out.stderr, "y") {
		t.Errorf("after restore, os.Stderr = %q", out.stderr)
	}
}

func stripColor(s string) string {
	return regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(s, "")
}

// Error() must write its whole message, including the line breaks, to stderr only.
func TestErrorWritesOnlyToStderr(t *testing.T) {
	saveState(t)
	Plain()
	Level(NORMAL)

	cases := []struct {
		prevCount  int
		wantStderr string
	}{
		{0, "boom\n"},   // first log: no separator line
		{1, "\nboom\n"}, // after other logs: a blank separator line first
	}
	for _, c := range cases {
		count = c.prevCount
		out := captureOutput(t, func() { Error("boom") })
		if out.stdout != "" {
			t.Errorf("prevCount=%d: Error() wrote to stdout: %q", c.prevCount, out.stdout)
		}
		if out.stderr != c.wantStderr {
			t.Errorf("prevCount=%d: stderr = %q, want %q", c.prevCount, out.stderr, c.wantStderr)
		}
	}
}

// In colorful mode, Error() must write everything, including the line breaks, to stderr.
func TestColorfulErrorWritesOnlyToStderr(t *testing.T) {
	saveState(t)
	Colorful()
	Level(NORMAL)
	colorOut, colorErr = true, true

	count = 1 // after other logs: a blank separator line first
	out := captureOutput(t, func() { Error("boom") })
	if out.stdout != "" {
		t.Errorf("Error() wrote to stdout: %q", out.stdout)
	}
	if want := "\n\x1b[31mboom\x1b[0m\n"; out.stderr != want {
		t.Errorf("stderr = %q, want %q", out.stderr, want)
	}
}

// Each kind of log has its color, and the line break comes after the color is reset.
func TestColorCodes(t *testing.T) {
	saveState(t)
	Level(DEBUG)
	Colorful()
	colorOut, colorErr = true, true
	count = 0
	var stdout, stderr bytes.Buffer
	restore := Redirect(&stdout, &stderr)
	Info("i %d", 1)
	Notice("n")
	Debug("d")
	Error("e")
	restore()

	if got, want := stdout.String(), "\x1b[96mi 1\x1b[0m\n\x1b[36mn\x1b[0m\n\x1b[95md\x1b[0m\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := stderr.String(), "\n\x1b[31me\x1b[0m\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

// Colors need both Colorful() and a stream that shows them, and each stream is decided on its own.
func TestColorsOnlyWhereShown(t *testing.T) {
	saveState(t)
	Level(NORMAL)
	cases := []struct {
		colorful           bool
		colorOut, colorErr bool
		wantOut, wantErr   string
	}{
		{true, false, true, "n\n", "\n\x1b[31me\x1b[0m\n"},
		{true, true, false, "\x1b[36mn\x1b[0m\n", "\ne\n"},
		{false, true, true, "n\n", "\ne\n"},
	}
	for _, c := range cases {
		if c.colorful {
			Colorful()
		} else {
			Plain()
		}
		colorOut, colorErr = c.colorOut, c.colorErr
		count = 0
		var stdout, stderr bytes.Buffer
		restore := Redirect(&stdout, &stderr)
		Notice("n")
		Error("e")
		restore()
		if stdout.String() != c.wantOut || stderr.String() != c.wantErr {
			t.Errorf("%+v: stdout = %q, stderr = %q", c, stdout.String(), stderr.String())
		}
	}
}

func TestColorDisabledByEnv(t *testing.T) {
	cases := []struct {
		noColor, term string
		want          bool
	}{
		{"", "xterm-256color", false},
		{"", "", false},
		{"1", "xterm-256color", true},
		{"0", "", true}, // any value counts (https://no-color.org/)
		{"", "dumb", true},
	}
	for _, c := range cases {
		t.Setenv("NO_COLOR", c.noColor)
		t.Setenv("TERM", c.term)
		if got := colorDisabledByEnv(); got != c.want {
			t.Errorf("NO_COLOR=%q TERM=%q: got %v, want %v", c.noColor, c.term, got, c.want)
		}
	}
}

// Pipes and files are not terminals.
func TestNoColorForPipesAndFiles(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	if enableColor(w) {
		t.Error("a pipe was taken for a terminal")
	}

	f, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if enableColor(f) {
		t.Error("a file was taken for a terminal")
	}
}

// saveState restores the logger's global state when the test ends.
func saveState(t *testing.T) {
	t.Helper()
	prevLevel := logLevel.Load()
	mutex.Lock()
	prevCount, prevColorful, prevOut, prevErr := count, colorful, redirectOut, redirectErr
	prevColorOut, prevColorErr := colorOut, colorErr
	mutex.Unlock()
	t.Cleanup(func() {
		logLevel.Store(prevLevel)
		mutex.Lock()
		count, colorful, redirectOut, redirectErr = prevCount, prevColorful, prevOut, prevErr
		colorOut, colorErr = prevColorOut, prevColorErr
		mutex.Unlock()
	})
}

type capturedOutput struct {
	stdout string
	stderr string
}

// captureOutput runs f with os.Stdout and os.Stderr redirected, and returns what f wrote to each.
func captureOutput(t *testing.T, f func()) capturedOutput {
	t.Helper()
	targets := []*string{new(string), new(string)}
	writers := make([]*os.File, len(targets))
	done := make(chan error, len(targets))
	for i, target := range targets {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		writers[i] = w
		go func() {
			b, err := io.ReadAll(r) // read while f writes, so a long output cannot fill the pipe
			*target = string(b)
			done <- err
		}()
	}

	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = writers[0], writers[1]
	func() {
		defer func() {
			os.Stdout, os.Stderr = origOut, origErr
			for _, w := range writers {
				_ = w.Close() // ends ReadAll
			}
		}()
		f()
	}()

	for range targets {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	return capturedOutput{stdout: *targets[0], stderr: *targets[1]}
}
