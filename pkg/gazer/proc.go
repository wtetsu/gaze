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
	tree, err := startProcessTree(cmd)
	if err != nil {
		return CmdResult{StartTime: start, EndTime: time.Now(), Err: err}
	}
	defer tree.release()
	logger.Info("Pid: %d", cmd.Process.Pid)

	var exitErr error
	exited := make(chan struct{}) // closed when cmd has exited
	go func() {
		exitErr = cmd.Wait()
		close(exited)
	}()

	var timeout <-chan time.Time
	if timeoutMills < math.MaxInt64/int64(time.Millisecond) {
		timer := time.NewTimer(time.Duration(timeoutMills) * time.Millisecond)
		defer timer.Stop()
		timeout = timer.C
	}

	select {
	case <-exited:
		return CmdResult{StartTime: start, EndTime: time.Now(), Err: exitErr}
	case <-timeout:
		return CmdResult{StartTime: start, EndTime: stop(tree, "Timeout", exited), Err: errStopped}
	case <-s.Done():
		return CmdResult{StartTime: start, EndTime: stop(tree, s.reason, exited), Err: errStopped}
	}
}

// stop stops the command and the processes it has started, and waits for them. They are asked to
// stop first (SIGTERM), and killed (SIGKILL) if some are left after killWait. It returns the time
// it stopped waiting.
func stop(tree *processTree, reason string, exited <-chan struct{}) time.Time {
	killed, err := tree.terminate()
	if err != nil {
		logger.Notice("kill failed: %v", err)
	} else if killed {
		logger.Notice("%s: %d has been killed", reason, tree.process.Pid)
	}
	if waitUntilGone(tree, exited, killWait) {
		return time.Now()
	}
	tree.kill()
	logger.Notice("%d or processes it started did not stop in %v: killed at once", tree.process.Pid, killWait)
	// A process can be stuck where even SIGKILL does not reach it at once: do not wait for long.
	waitUntilGone(tree, exited, time.Second)
	return time.Now()
}

// waitUntilGone waits up to limit until the command has exited and no process it started is left.
func waitUntilGone(tree *processTree, exited <-chan struct{}, limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-exited:
	case <-timer.C:
		return false
	}
	for tree.alive() {
		select {
		case <-timer.C:
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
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
	return exec.Command(args[0], args[1:]...)
}
