//go:build !windows

/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// processTree is a started command and the processes it has started: its process group.
type processTree struct {
	process *os.Process
}

// startProcessTree starts cmd as the leader of a new process group, so that the processes it
// starts can be stopped with it. The group no longer gets the terminal's Ctrl-C: gaze stops it.
func startProcessTree(cmd *exec.Cmd) (*processTree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &processTree{process: cmd.Process}, nil
}

// terminate asks the whole tree to stop (SIGTERM). It returns false when nothing was running.
func (t *processTree) terminate() (bool, error) {
	err := syscall.Kill(-t.process.Pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return false, nil
	}
	return err == nil, err
}

// kill stops whatever is left of the tree at once (SIGKILL).
func (t *processTree) kill() {
	_ = syscall.Kill(-t.process.Pid, syscall.SIGKILL) // ESRCH: nothing was left
}

// alive reports whether a process of the tree is still running.
func (t *processTree) alive() bool {
	return syscall.Kill(-t.process.Pid, 0) == nil
}

// release frees what the tree holds. The processes are left as they are.
func (t *processTree) release() {}
