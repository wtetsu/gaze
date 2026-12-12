/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The test binary doubles as the command that gaze runs in tests, so that they need no python or ruby
// and behave the same on every OS. See helperCommand.
var (
	helperLog       = flag.String("gaze.log", "", "helper process: file to append its progress to")
	helperTag       = flag.String("gaze.tag", "", "helper process: its name in the log")
	helperSleep     = flag.Duration("gaze.sleep", 0, "helper process: how long to run")
	helperTick      = flag.Bool("gaze.tick", false, "helper process: log a tick every 20ms while it runs")
	helperExit      = flag.Int("gaze.exit", 0, "helper process: exit code")
	helperGate      = flag.String("gaze.gate", "", "helper process: wait until this file exists, then end")
	helperChild     = flag.Bool("gaze.child", false, "helper process: start a child helper (<tag>-child) that ticks for 10s, and leave it")
	helperTerm      = flag.Bool("gaze.ignoreterm", false, "helper process: ignore SIGTERM")
	helperChildTerm = flag.Bool("gaze.childignoreterm", false, "helper process: its child ignores SIGTERM")
)

func TestHelperProcess(t *testing.T) {
	if *helperLog == "" {
		t.Skip("run by other tests as a command")
	}
	if *helperTerm {
		signal.Ignore(syscall.SIGTERM)
	}
	if *helperChild {
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "-gaze.log="+*helperLog,
			"-gaze.tag="+*helperTag+"-child", "-gaze.sleep=10s", "-gaze.tick")
		if *helperChildTerm {
			child.Args = append(child.Args, "-gaze.ignoreterm")
		}
		if err := child.Start(); err != nil {
			appendLine(*helperLog, *helperTag+" child failed")
		}
	}
	appendLine(*helperLog, *helperTag+" start")
	if *helperGate != "" {
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(*helperGate); err == nil {
				break
			}
		}
	}
	deadline := time.Now().Add(*helperSleep)
	for time.Now().Before(deadline) {
		if *helperTick {
			appendLine(*helperLog, *helperTag+" tick")
		}
		time.Sleep(20 * time.Millisecond)
	}
	appendLine(*helperLog, *helperTag+" end")
	os.Exit(*helperExit)
}

var appendMutex sync.Mutex

func appendLine(path string, line string) {
	appendMutex.Lock()
	defer appendMutex.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintln(f, line)
	_ = f.Close() // the test reads the log, and sees what is missing
}

// helperCommand returns a command line that runs the helper process. It logs "<tag> start" and
// "<tag> end" to log; options are more -gaze.* flags.
func helperCommand(t *testing.T, log string, tag string, options ...string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := fmt.Sprintf(`"%s" -test.run=^TestHelperProcess$ -gaze.log="%s" -gaze.tag=%s`,
		filepath.ToSlash(exe), filepath.ToSlash(log), tag)
	for _, o := range options {
		command += " " + o
	}
	return command
}

// readLog returns the lines in log.
func readLog(log string) []string {
	data, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	var lines []string
	for l := range strings.SplitSeq(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// countLines returns how many lines of log are line.
func countLines(log string, line string) int {
	count := 0
	for _, l := range readLog(log) {
		if l == line {
			count++
		}
	}
	return count
}

// waitForLines waits until log has at least n lines that are line.
func waitForLines(t *testing.T, log string, line string, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for countLines(log, line) < n {
		if time.Now().After(deadline) {
			t.Fatalf("%q did not appear %d times in the log: %v", line, n, readLog(log))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
