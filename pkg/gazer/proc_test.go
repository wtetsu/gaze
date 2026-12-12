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
	"testing"
	"time"
)

func TestProcNormal(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := executeCommandOrTimeout(createCommand(helperCommand(t, log, "a")), math.MaxInt64, nil)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if countLines(log, "a end") != 1 {
		t.Fatalf("log: %v", readLog(log))
	}
}

func TestProcExitCode(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := executeCommandOrTimeout(createCommand(helperCommand(t, log, "a", "-gaze.exit=3")), math.MaxInt64, nil)
	var exitErr *exec.ExitError
	if !errors.As(result.Err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("Err = %v", result.Err)
	}
}

func TestProcTimeout(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	result := returnsWithin(t, 5*time.Second, func() CmdResult {
		return executeCommandOrTimeout(createCommand(helperCommand(t, log, "a", "-gaze.sleep=30s")), 300, nil)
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
		return executeCommandOrTimeout(createCommand(helperCommand(t, log, "a", "-gaze.sleep=30s")), math.MaxInt64, s)
	})
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
	if countLines(log, "a end") != 0 {
		t.Fatalf("the command was not killed: %v", readLog(log))
	}
}

// A command whose run is canceled before it starts must not start (a restart that comes in just then).
func TestProcCanceledBeforeStart(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	s := newStopper()
	s.stop("Restart")
	result := executeCommandOrTimeout(createCommand(helperCommand(t, log, "a")), math.MaxInt64, s)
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
	result := executeCommandOrTimeout(createCommand("gaze-no-such-command"), math.MaxInt64, s)
	if result.Err != errStopped {
		t.Fatalf("Err = %v", result.Err)
	}
}

func TestProcNil(t *testing.T) {
	result := executeCommandOrTimeout(nil, 100, nil)
	if result.Err == nil {
		t.Fatal()
	}
}

func TestCreateCommand(t *testing.T) {
	for command, args := range map[string]int{
		"ls":                           1,
		"ls aaa.txt":                   2,
		`ls aaa.txt "Program Files"`:   3,
		`ls "Program Files/a b" c d e`: 5,
	} {
		if cmd := createCommand(command); len(cmd.Args) != args {
			t.Errorf("%s: %d args, want %d", command, len(cmd.Args), args)
		}
	}
	if cmd := createCommand(`x ` + gateOption("C:/a b/gate")); len(cmd.Args) != 2 || cmd.Args[1] != "-gaze.gate=C:/a b/gate" {
		t.Errorf("a path with a space was split: %q", cmd.Args)
	}
	if createCommand("") != nil || createCommand(`"unclosed`) != nil {
		t.Error("an invalid command was accepted")
	}
}

func TestKill(t *testing.T) {
	if kill(nil, "test") {
		t.Error("killed nil")
	}

	cmd := createCommand(helperCommand(t, filepath.Join(t.TempDir(), "log"), "a"))
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if kill(cmd.Process, "test") {
		t.Error("killed a process that has exited")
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
