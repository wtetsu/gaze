/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package logger

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

// Log level.
const (
	SILENT  = 0
	QUIET   = 1
	NORMAL  = 2
	VERBOSE = 3
	DEBUG   = 4
)

// logLevel is atomic because every log call reads it before taking mutex.
var logLevel atomic.Int32

func init() {
	logLevel.Store(NORMAL)
}

const (
	infoColor   = hiCyan
	noticeColor = cyan
	debugColor  = hiMagenta
	errorColor  = red
)

// The variables below are guarded by mutex.
var (
	mutex       sync.Mutex
	count       int  // logs written so far
	colorful    bool // set by Colorful() and Plain()
	redirectOut io.Writer
	redirectErr io.Writer

	// Whether the standard output and error show colors, decided once at start. Colors are used
	// only where Colorful() asks for them and the stream can show them.
	colorOut = colorSupported(os.Stdout)
	colorErr = colorSupported(os.Stderr)
)

// Level sets a new log level.
func Level(newLogLevel int) {
	logLevel.Store(int32(newLogLevel))
}

// Colorful enables colorful output
func Colorful() {
	mutex.Lock()
	defer mutex.Unlock()
	colorful = true
}

// Plain disables colorful output
func Plain() {
	mutex.Lock()
	defer mutex.Unlock()
	colorful = false
}

// Redirect sends the logs to stdout and stderr instead of the standard output and error (a nil
// writer leaves that side alone), until restore is called. It is meant for tests, and wins over
// Colorful() and Plain(). Colors still follow the standard output and error.
func Redirect(stdout io.Writer, stderr io.Writer) (restore func()) {
	mutex.Lock()
	defer mutex.Unlock()
	prevOut, prevErr := redirectOut, redirectErr
	if stdout != nil {
		redirectOut = stdout
	}
	if stderr != nil {
		redirectErr = stderr
	}
	return func() {
		mutex.Lock()
		defer mutex.Unlock()
		redirectOut, redirectErr = prevOut, prevErr
	}
}

// output returns where a log goes. It is looked up at each call (tests replace os.Stdout and
// os.Stderr), and the blank line, the message and the line break of one log all go there.
// Call it with mutex held.
func output(toStderr bool) io.Writer {
	switch {
	case toStderr && redirectErr != nil:
		return redirectErr
	case toStderr:
		return os.Stderr
	case redirectOut != nil:
		return redirectOut
	default:
		return os.Stdout
	}
}

// write writes one log when the log level is at least minLevel. With blank, a blank line comes
// first, except before the very first log.
func write(minLevel int32, toStderr bool, blank bool, color string, format string, a []any) {
	if logLevel.Load() < minLevel {
		return
	}
	mutex.Lock()
	defer mutex.Unlock()
	w := output(toStderr)
	if blank && count > 0 {
		fmt.Fprintln(w)
	}
	if colorful && (toStderr && colorErr || !toStderr && colorOut) {
		fmt.Fprintf(w, "\x1b[%sm%s\x1b[0m", color, fmt.Sprintf(format, a...))
	} else {
		fmt.Fprintf(w, format, a...)
	}
	fmt.Fprintln(w)
	count++
}

// Error writes an error log
func Error(format string, a ...any) {
	write(QUIET, true, true, errorColor, format, a)
}

// ErrorObject writes an error log
func ErrorObject(a ...any) {
	Error("%v", a...)
}

// Notice writes a notice log
func Notice(format string, a ...any) {
	write(NORMAL, false, false, noticeColor, format, a)
}

// NoticeWithBlank writes a notice log
func NoticeWithBlank(format string, a ...any) {
	write(NORMAL, false, true, noticeColor, format, a)
}

// NoticeObject writes a notice log
func NoticeObject(a ...any) {
	Notice("%v", a...)
}

// Info writes a info log
func Info(format string, a ...any) {
	write(VERBOSE, false, false, infoColor, format, a)
}

// Debug writes a debug log
func Debug(format string, a ...any) {
	write(DEBUG, false, false, debugColor, format, a)
}

// DebugObject writes a debug log
func DebugObject(a ...any) {
	Debug("%v", a...)
}
