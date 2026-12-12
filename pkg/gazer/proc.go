/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/mattn/go-shellwords"
	"github.com/wtetsu/gaze/pkg/logger"
)

type CmdResult struct {
	StartTime time.Time
	EndTime   time.Time
	Err       error
}

// errStopped is the result of a command that was killed by a timeout, a restart or Close().
// It is not logged: the kill has been logged already.
var errStopped = errors.New("")

// stopper stops one execution of a command, for a reason that is logged with the kill.
type stopper struct {
	done   chan struct{}
	reason string // set before done is closed: read it only after done is closed
}

func newStopper() *stopper {
	return &stopper{done: make(chan struct{})}
}

// stop stops the execution. Call it once.
func (s *stopper) stop(reason string) {
	s.reason = reason
	close(s.done)
}

// Done returns a channel that is closed when the execution is to stop. It is nil for a nil stopper.
func (s *stopper) Done() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.done
}

// stopped reports whether stop has been called.
func (s *stopper) stopped() bool {
	select {
	case <-s.Done():
		return true
	default:
		return false
	}
}

// killWait is how long a killed command is given to exit before gaze moves on.
const killWait = 2 * time.Second

// executeCommandOrTimeout runs cmd and waits until it exits. It kills cmd after timeoutMills, or when
// s stops it, and then waits up to killWait for it to exit. When s has stopped already, cmd is not
// started. s may be nil.
//
// The goroutine that calls it is the only one that touches cmd: exec.Cmd is not safe for concurrent use.
func executeCommandOrTimeout(cmd *exec.Cmd, timeoutMills int64, s *stopper) CmdResult {
	start := time.Now()
	if cmd == nil {
		return CmdResult{StartTime: start, EndTime: start, Err: errors.New("failed: cmd is nil")}
	}
	if s.stopped() {
		return CmdResult{StartTime: start, EndTime: start, Err: errStopped}
	}

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return CmdResult{StartTime: start, EndTime: time.Now(), Err: err}
	}
	process := cmd.Process
	logger.Info("Pid: %d", process.Pid)

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	var timeout <-chan time.Time
	if timeoutMills < math.MaxInt64/int64(time.Millisecond) {
		timer := time.NewTimer(time.Duration(timeoutMills) * time.Millisecond)
		defer timer.Stop()
		timeout = timer.C
	}

	select {
	case err := <-exited:
		return CmdResult{StartTime: start, EndTime: time.Now(), Err: err}
	case <-timeout:
		return CmdResult{StartTime: start, EndTime: stop(process, "Timeout", exited), Err: errStopped}
	case <-s.Done():
		return CmdResult{StartTime: start, EndTime: stop(process, s.reason, exited), Err: errStopped}
	}
}

// stop kills process and waits up to killWait for it to exit. It returns the time it stopped waiting.
func stop(process *os.Process, reason string, exited <-chan error) time.Time {
	kill(process, reason)
	select {
	case <-exited:
	case <-time.After(killWait):
		logger.Notice("%d is still running", process.Pid)
	}
	return time.Now()
}

// kill asks process to stop. It returns false when process is nil or has exited already.
func kill(process *os.Process, reason string) bool {
	if process == nil {
		return false
	}

	var signal os.Signal
	if runtime.GOOS == "windows" {
		signal = os.Kill
	} else {
		signal = syscall.SIGTERM
	}
	err := process.Signal(signal)
	if errors.Is(err, os.ErrProcessDone) {
		return false
	}
	if err != nil {
		logger.Notice("kill failed: %v", err)
		return false
	}
	logger.Notice("%s: %d has been killed", reason, process.Pid)
	return true
}

func createCommand(commandString string) *exec.Cmd {
	parser := shellwords.NewParser()
	// parser.ParseBacktick = true
	// parser.ParseEnv = true
	args, err := parser.Parse(commandString)
	if err != nil || len(args) == 0 {
		return nil
	}
	if len(args) == 1 {
		return exec.Command(args[0])
	}
	return exec.Command(args[0], args[1:]...)
}
