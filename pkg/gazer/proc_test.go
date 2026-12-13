/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestProcNormal(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a")), math.MaxInt64, nil)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if countLines(log, "a end") != 1 {
		t.Fatalf("log: %v", readLog(log))
	}
}

func TestProcExitCode(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.exit=3")), math.MaxInt64, nil)
	var exitErr *exec.ExitError
	if !errors.As(result.Err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("Err = %v", result.Err)
	}
}

func TestProcTimeout(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := returnsWithin(t, 5*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.sleep=30s")), 300, nil)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	if countLines(log, "a end") != 0 {
		t.Fatalf("the command was not killed: %v", readLog(log))
	}
}

func TestProcCancel(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	s := newStopper()
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if countLines(log, "a start") > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		s.stop("Restart")
	}()
	result := returnsWithin(t, 15*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.sleep=30s")), math.MaxInt64, s)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	if countLines(log, "a end") != 0 {
		t.Fatalf("the command was not killed: %v", readLog(log))
	}
}

// Stopping a command must stop the processes it started too (such as the server that "go run" or
// "npm start" starts).
func TestProcStopStopsGrandchildren(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	s := stopWhenLogged(log, "a-child start")
	result := returnsWithin(t, 15*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.child", "-gaze.sleep=30s")), math.MaxInt64, s)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	expectChildStarted(t, log)
	expectNoMoreTicks(t, log, "a-child tick")
}

// The same when the command is stopped by its timeout.
func TestProcTimeoutStopsGrandchildren(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := returnsWithin(t, 15*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.child", "-gaze.sleep=30s")), 3000, nil)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	expectChildStarted(t, log)
	expectNoMoreTicks(t, log, "a-child tick")
}

// A command that ignores SIGTERM must be killed after killWait.
func TestProcStopKillsCommandThatIgnoresTerm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGTERM: commands are always terminated at once")
	}
	log := filepath.Join(t.TempDir(), "log")
	s := stopWhenLogged(log, "a start")
	start := time.Now()
	result := returnsWithin(t, killWait+10*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.ignoreterm", "-gaze.sleep=30s", "-gaze.tick")), math.MaxInt64, s)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	if elapsed := time.Since(start); elapsed < killWait {
		t.Errorf("returned after %v, before killWait: SIGTERM was not ignored?", elapsed)
	}
	expectNoMoreTicks(t, log, "a tick")
}

// A process started by the command that ignores SIGTERM must be killed after killWait, even when
// the command itself has stopped at once.
func TestProcStopKillsGrandchildThatIgnoresTerm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGTERM: commands are always terminated at once")
	}
	log := filepath.Join(t.TempDir(), "log")
	s := stopWhenLogged(log, "a-child start")
	result := returnsWithin(t, killWait+10*time.Second, func() CmdResult {
		return executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a", "-gaze.child", "-gaze.childignoreterm", "-gaze.sleep=30s")), math.MaxInt64, s)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	expectChildStarted(t, log)
	expectNoMoreTicks(t, log, "a-child tick")
}

// stopWhenLogged returns a stopper that stops once line appears in log (or after 10s).
func stopWhenLogged(log string, line string) *stopper {
	s := newStopper()
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if countLines(log, line) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		s.stop("Restart")
	}()
	return s
}

// expectChildStarted fails the test unless the child of the helper "a" has started: otherwise the
// test would check nothing.
func expectChildStarted(t *testing.T, log string) {
	t.Helper()
	if countLines(log, "a-child start") == 0 {
		t.Fatalf("the child did not start in time: %v", readLog(log))
	}
}

// expectNoMoreTicks fails the test if log keeps getting the line tick, that is, if the process that
// writes it is still running.
func expectNoMoreTicks(t *testing.T, log string, tick string) {
	t.Helper()
	time.Sleep(100 * time.Millisecond) // a tick being written at the kill
	before := countLines(log, tick)
	time.Sleep(300 * time.Millisecond)
	if after := countLines(log, tick); after != before {
		t.Fatalf("%q is still running: %d ticks, then %d", tick, before, after)
	}
}

// A command whose run is canceled before it starts must not start (a restart that comes in just then).
func TestProcCanceledBeforeStart(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	s := newStopper()
	s.stop("Restart")
	result := executeCommandOrTimeout(mustCreateCommand(t, helperCommand(t, log, "a")), math.MaxInt64, s)
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	time.Sleep(200 * time.Millisecond)
	if lines := readLog(log); len(lines) != 0 {
		t.Fatalf("the command ran: %v", lines)
	}
}

// The same, shown by a command that cannot start: trying to start it would fail with another error.
func TestProcCanceledBeforeStartIsNotStarted(t *testing.T) {
	s := newStopper()
	s.stop("Restart")
	result := executeCommandOrTimeout(mustCreateCommand(t, "gaze-no-such-command"), math.MaxInt64, s)
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
}

func TestCreateCommand(t *testing.T) {
	for command, args := range map[string]int{
		"ls":                           1,
		"ls aaa.txt":                   2,
		`ls aaa.txt "Program Files"`:   3,
		`ls "Program Files/a b" c d e`: 5,
	} {
		if cmd := mustCreateCommand(t, command); len(cmd.Args) != args {
			t.Errorf("%s: %d args, want %d", command, len(cmd.Args), args)
		}
	}
	if cmd := mustCreateCommand(t, `x `+gateOption("C:/a b/gate")); len(cmd.Args) != 2 || cmd.Args[1] != "-gaze.gate=C:/a b/gate" {
		t.Errorf("a path with a space was split: %q", cmd.Args)
	}
	for _, command := range []string{"", `"unclosed`, "make && make test"} {
		if cmd, err := createCommand(command); cmd != nil || err == nil {
			t.Errorf("%q: an invalid command was accepted", command)
		}
	}
}

// Windows paths keep their backslashes there; elsewhere backslashes escape as in sh.
func TestCreateCommandBackslashes(t *testing.T) {
	want := `C:\a\b`
	if runtime.GOOS != "windows" {
		want = "C:ab"
	}
	if cmd := mustCreateCommand(t, `x C:\a\b`); cmd.Args[1] != want {
		t.Errorf("Args[1] = %q, want %q", cmd.Args[1], want)
	}
}

// mustCreateCommand makes a command from a command line the test knows to be valid.
func mustCreateCommand(t *testing.T, commandString string) *exec.Cmd {
	t.Helper()
	cmd, err := createCommand(commandString)
	if err != nil {
		t.Fatal(err)
	}
	return cmd
}

// Stopping a command that has exited must do nothing.
func TestTerminateExitedTree(t *testing.T) {
	cmd := mustCreateCommand(t, helperCommand(t, filepath.Join(t.TempDir(), "log"), "a"))
	tree, err := startProcessTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.release()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if killed, err := tree.terminate(); killed || err != nil {
		t.Errorf("terminate() = %v, %v for a command that has exited", killed, err)
	}
	if tree.alive() {
		t.Error("a command that has exited is alive")
	}
}

func returnsWithin(t *testing.T, d time.Duration, f func() CmdResult) CmdResult {
	t.Helper()
	result := make(chan CmdResult, 1)
	go func() { result <- f() }()
	select {
	case r := <-result:
		return r
	case <-time.After(d):
		t.Fatalf("did not return within %v", d)
		return CmdResult{}
	}
}
