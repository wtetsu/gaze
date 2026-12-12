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
	"regexp"
	"strings"
	"testing"

	"github.com/fatih/color"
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
		if out.colorError != "" {
			t.Errorf("prevCount=%d: Error() wrote to color.Error in plain mode: %q", c.prevCount, out.colorError)
		}
		if out.stderr != c.wantStderr {
			t.Errorf("prevCount=%d: stderr = %q, want %q", c.prevCount, out.stderr, c.wantStderr)
		}
	}
}

// In colorful mode, Error() must write everything, including the line breaks, to color.Error.
func TestColorfulErrorWritesOnlyToColorError(t *testing.T) {
	saveState(t)
	Colorful()
	Level(NORMAL)

	count = 1 // after other logs: a blank separator line first
	out := captureOutput(t, func() { Error("boom") })
	if out.stdout != "" {
		t.Errorf("Error() wrote to stdout: %q", out.stdout)
	}
	if out.stderr != "" {
		t.Errorf("Error() wrote to os.Stderr instead of color.Error: %q", out.stderr)
	}
	// The message itself may be wrapped in color codes.
	if !strings.HasPrefix(out.colorError, "\n") || !strings.Contains(out.colorError, "boom") || !strings.HasSuffix(out.colorError, "\n") {
		t.Errorf("color.Error = %q, want a blank line, the message and a line break", out.colorError)
	}
}

// saveState restores the logger's global state when the test ends.
func saveState(t *testing.T) {
	t.Helper()
	prevLevel := logLevel.Load()
	mutex.Lock()
	prevCount, prevColorful, prevOut, prevErr := count, colorful, redirectOut, redirectErr
	mutex.Unlock()
	t.Cleanup(func() {
		logLevel.Store(prevLevel)
		mutex.Lock()
		count, colorful, redirectOut, redirectErr = prevCount, prevColorful, prevOut, prevErr
		mutex.Unlock()
	})
}

type capturedOutput struct {
	stdout     string
	stderr     string
	colorError string
}

// captureOutput runs f with os.Stdout, os.Stderr and color.Error redirected, and returns what f wrote to each.
func captureOutput(t *testing.T, f func()) capturedOutput {
	t.Helper()
	targets := []*string{new(string), new(string), new(string)}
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

	origOut, origErr, origColorError := os.Stdout, os.Stderr, color.Error
	os.Stdout, os.Stderr, color.Error = writers[0], writers[1], writers[2]
	func() {
		defer func() {
			os.Stdout, os.Stderr, color.Error = origOut, origErr, origColorError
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
	return capturedOutput{stdout: *targets[0], stderr: *targets[1], colorError: *targets[2]}
}
