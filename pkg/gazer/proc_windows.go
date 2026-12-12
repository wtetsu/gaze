//go:build windows

/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processTree is a started command and the processes it has started: a job object, which the
// processes started by the command join on their own.
type processTree struct {
	process *os.Process
	job     windows.Handle // 0 when the command could not be put in a job
}

// startProcessTree starts cmd in a job object. cmd is started suspended and resumed once it is in
// the job, so that no process it starts can be left out.
func startProcessTree(cmd *exec.Cmd) (*processTree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &processTree{process: cmd.Process, job: newJob(cmd.Process.Pid)}
	if err := resumeProcess(uint32(cmd.Process.Pid)); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait() // it has been killed: its error says nothing
		t.release()
		return nil, fmt.Errorf("failed to resume the command: %w", err)
	}
	return t, nil
}

// newJob puts the process pid in a new job object. It returns 0 when it cannot.
func newJob(pid int) windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		windows.CloseHandle(job)
		return 0
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		windows.CloseHandle(job)
		return 0
	}
	return job
}

// resumeProcess resumes the threads of a process started suspended (its main thread).
func resumeProcess(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)

	resumed := false
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(thread)
		windows.CloseHandle(thread)
		if err != nil {
			return err
		}
		resumed = true
	}
	if !resumed {
		return errors.New("no thread found")
	}
	return nil
}

// terminate stops the whole tree at once: Windows has no signal to ask a process to stop.
// It returns false when nothing was running.
func (t *processTree) terminate() (bool, error) {
	if t.job == 0 {
		err := t.process.Kill()
		// EINVAL: Wait has released the process, which has exited
		if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.EINVAL) {
			return false, nil
		}
		return err == nil, err
	}
	if !t.alive() {
		return false, nil
	}
	err := windows.TerminateJobObject(t.job, 1)
	return err == nil, err
}

// kill does the same as terminate.
func (t *processTree) kill() {
	_, _ = t.terminate()
}

// jobAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// alive reports whether a process of the tree is still running.
func (t *processTree) alive() bool {
	if t.job == 0 {
		return false // only the command itself is known: its exit is seen by Wait
	}
	var info jobAccounting
	err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	return err == nil && info.ActiveProcesses > 0
}

// release frees the job object. The processes are left as they are.
func (t *processTree) release() {
	if t.job != 0 {
		windows.CloseHandle(t.job)
		t.job = 0
	}
}
