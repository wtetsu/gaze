/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"bytes"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wtetsu/gaze/pkg/config"
	"github.com/wtetsu/gaze/pkg/logger"
	"github.com/wtetsu/gaze/pkg/notify"
)

func TestBasic(t *testing.T) {
	py1 := createTempFile(t, "*.py", `import datetime; print(datetime.datetime.now())`)
	rb1 := createTempFile(t, "*.rb", `print(Time.new)`)

	if py1 == "" || rb1 == "" {
		t.Fatal("Temp files error")
	}

	gazer, _ := New([]string{py1, rb1}, 100)
	if gazer == nil {
		t.Fatal()
	}
	defer gazer.Close()

	c := testConfig(t,
		config.Command{Ext: ".py", Cmd: quickCommand(t, "py")},
		config.Command{Ext: ".rb", Cmd: quickCommand(t, "rb")},
	)
	go func() { _ = gazer.Run(c, 10*1000, false) }()
	if gazer.InvokeCount() != 0 {
		t.Fatal()
	}

	for range 100 {
		touch(py1)
		touch(rb1)
		if gazer.InvokeCount() >= 4 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if gazer.InvokeCount() < 4 {
		t.Fatal()
	}
}

func TestDoNothing(t *testing.T) {
	py1 := createTempFile(t, "a'aa*.py", `import datetime; print(datetime.datetime.now())`)
	rb1 := createTempFile(t, "b'bb.*.rb", `print(Time.new)`)

	if py1 == "" || rb1 == "" {
		t.Fatal("Temp files error")
	}

	gazer, _ := New([]string{py1, rb1}, 100)
	if gazer == nil {
		t.Fatal()
	}
	defer gazer.Close()

	c, err := config.LoadPreferredConfig()
	if err != nil {
		t.Fatal()
	}
	go func() { _ = gazer.Run(c, 10*1000, false) }()
	if gazer.InvokeCount() != 0 {
		t.Fatal()
	}

	for range 100 {
		touch(py1)
		touch(rb1)
		if gazer.InvokeCount() >= 4 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if gazer.InvokeCount() > 0 {
		t.Fatal()
	}
}

func TestRename(t *testing.T) {
	py1 := createTempFile(t, "*.py", `import datetime; print(datetime.datetime.now())`)
	rb1 := createTempFile(t, "*.rb", `print(Time.new)`)

	py2 := py1 + ".tmp"
	rb2 := rb1 + ".tmp"

	if py1 == "" || rb1 == "" {
		t.Fatal("Temp files error")
	}

	gazer, _ := New([]string{py1, rb1}, 100)
	if gazer == nil {
		t.Fatal()
	}
	defer gazer.Close()

	c, err := config.LoadPreferredConfig()
	if err != nil {
		t.Fatal()
	}
	// Use commands that start and exit quickly instead of python/ruby,
	// so that the result does not depend on the startup time of the interpreters on the CI runner.
	c.Commands = []config.Command{
		{Ext: ".py", Cmd: quickCommand(t, "py")},
		{Ext: ".rb", Cmd: quickCommand(t, "rb")},
	}
	go func() { _ = gazer.Run(c, 10*1000, false) }()
	if gazer.InvokeCount() != 0 {
		t.Fatal()
	}

	deadline := time.Now().Add(10 * time.Second)
	for gazer.InvokeCount() < 10 && time.Now().Before(deadline) {
		rename(t, py1, py2)
		rename(t, rb1, rb2)

		time.Sleep(50 * time.Millisecond)

		touch(py2)
		rename(t, py2, py1)
		touch(rb2)
		rename(t, rb2, rb1)

		time.Sleep(50 * time.Millisecond)
	}

	if gazer.InvokeCount() < 10 {
		t.Fatalf("count:%d", gazer.InvokeCount())
	}
}

// quickCommand returns a command that starts and exits quickly on every OS: the helper process.
// tag makes the command string unique so that each command has its own queue.
func quickCommand(t *testing.T, tag string) string {
	return helperCommand(t, filepath.Join(t.TempDir(), "log"), tag)
}

func TestRestart(t *testing.T) {
	content := `
import time

print("start")
# time.sleep(1)
print("end")
`

	py1 := createTempFile(t, "*.py", content)
	if py1 == "" {
		t.Fatal("Temp files error")
	}

	gazer, _ := New([]string{py1}, 100)
	if gazer == nil {
		t.Fatal()
	}
	defer gazer.Close()

	c := testConfig(t, config.Command{Ext: ".py", Cmd: quickCommand(t, "py")})
	go func() { _ = gazer.Run(c, 10*1000, true) }()

	if gazer.InvokeCount() != 0 {
		t.Fatal()
	}

	for range 100 {
		touch(py1)
		touch(py1)
		touch(py1)
		if gazer.InvokeCount() >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if gazer.InvokeCount() < 2 {
		t.Fatalf("count:%d", gazer.InvokeCount())
	}

	gazer.Close()
	gazer.Close()
}

// Run must return when Close() is called.
func TestRunReturnsAfterClose(t *testing.T) {
	g, _ := newTestGazer(t, "*.py")
	c, err := config.LoadPreferredConfig()
	if err != nil {
		t.Fatal(err)
	}
	returned := make(chan error, 1)
	go func() { returned <- g.Run(c, 10*1000, false) }()

	g.Close()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Close()")
	}
}

// Close() may be called many times, at the same time, while Run is running.
func TestCloseConcurrently(t *testing.T) {
	g, _ := newTestGazer(t, "*.py")
	cfg := testConfig(t)
	returned := make(chan error, 1)
	go func() { returned <- g.Run(cfg, 10*1000, false) }()

	closed := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(g.Close)
		}
		g.Close()
		g.Close()
		wg.Wait()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close() did not return")
	}
	if err := <-returned; err != nil {
		t.Fatal(err)
	}
}

// SIGTERM must end Run like Ctrl-C does, so that the commands are stopped: they run in their own
// process groups, which signals to gaze do not reach.
func TestRunReturnsOnSigterm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals cannot be sent to a process on Windows")
	}
	// Keep SIGTERM from ending the test binary, whether or not Run has caught it yet.
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	defer signal.Stop(caught)

	g, _ := newTestGazer(t, "*.py")
	cfg := testConfig(t)
	returned := make(chan error, 1)
	go func() { returned <- g.Run(cfg, 10*1000, false) }()

	deadline := time.After(5 * time.Second)
	for {
		sendSignal(t, syscall.SIGTERM, caught)
		select {
		case err := <-returned:
			if err != nil {
				t.Fatal(err)
			}
			return
		case <-time.After(100 * time.Millisecond): // Run may not have caught it yet
		case <-deadline:
			t.Fatal("Run did not return on SIGTERM")
		}
	}
}

// "nohup gaze" must keep running when the terminal is gone: SIGHUP that gaze was started with
// ignored must stay ignored.
func TestRunKeepsIgnoredSighupIgnored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals cannot be sent to a process on Windows")
	}
	signal.Ignore(syscall.SIGHUP)
	defer signal.Reset(syscall.SIGHUP)

	g, _ := newTestGazer(t, "*.py")
	cfg := testConfig(t)
	returned := make(chan error, 1)
	go func() { returned <- g.Run(cfg, 10*1000, false) }()
	time.Sleep(200 * time.Millisecond) // for Run to set up its signals

	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-returned:
		t.Fatalf("Run returned (%v) on SIGHUP that was ignored", err)
	case <-time.After(300 * time.Millisecond):
	}
	g.Close()
	if err := <-returned; err != nil {
		t.Fatal(err)
	}
	if !signal.Ignored(syscall.SIGHUP) {
		t.Error("SIGHUP is no longer ignored")
	}
}

// sendSignal sends sig to the test binary and waits until caught gets it, so that no signal is still
// on its way when the test stops catching it.
func sendSignal(t *testing.T, sig os.Signal, caught <-chan os.Signal) {
	t.Helper()
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(sig); err != nil {
		t.Fatal(err)
	}
	select {
	case <-caught:
	case <-time.After(5 * time.Second):
		t.Fatalf("%v did not arrive", sig)
	}
}

// Close() must kill the running commands and wait for them.
func TestCloseStopsRunningCommands(t *testing.T) {
	g, dir := newTestGazer(t, "*")
	log := filepath.Join(dir, "log")
	c := testConfig(t,
		config.Command{Ext: ".py", Cmd: helperCommand(t, log, "py", "-gaze.sleep=30s", "-gaze.tick")},
		config.Command{Ext: ".rb", Cmd: helperCommand(t, log, "rb", "-gaze.sleep=30s", "-gaze.tick")},
	)
	g.handleEvent(c, 60*1000, false, event(filepath.Join(dir, "a.py")))
	g.handleEvent(c, 60*1000, false, event(filepath.Join(dir, "a.rb")))
	waitForLines(t, log, "py start", 1)
	waitForLines(t, log, "rb start", 1)

	var stdout bytes.Buffer
	restore := logger.Redirect(&stdout, nil)
	closed := make(chan struct{})
	go func() {
		g.Close()
		close(closed)
	}()
	select {
	case <-closed:
		restore()
	case <-time.After(10 * time.Second):
		restore()
		t.Fatal("Close() did not return")
	}
	if out := stdout.String(); strings.Count(out, "Stop: ") != 2 || strings.Contains(out, "Restart") {
		t.Errorf("the kills were not logged as stops: %q", out)
	}

	lines := len(readLog(log))
	time.Sleep(200 * time.Millisecond)
	if after := len(readLog(log)); after != lines {
		t.Fatalf("commands are still running after Close(): %d lines, then %d", lines, after)
	}
}

// Events that come in while a command runs must run it once more after it ends, not once each.
func TestEventsDuringRunRunOnceMore(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	gate := filepath.Join(dir, "gate")
	c := testConfig(t, config.Command{Ext: ".py", Cmd: helperCommand(t, log, "a", gateOption(gate))})
	py := filepath.Join(dir, "a.py")

	g.handleEvent(c, 60*1000, false, event(py))
	waitForLines(t, log, "a start", 1)
	for range 5 {
		g.handleEvent(c, 60*1000, false, event(py))
	}
	openGate(t, gate) // the first run ends only now
	waitUntilIdle(t, g)

	if n := g.InvokeCount(); n != 2 {
		t.Fatalf("ran %d times, want 2: %v", n, readLog(log))
	}
}

// An event that is older than the start of the current run has been seen by that run: it must not
// run the command again.
func TestOldEventDoesNotRunAgain(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	gate := filepath.Join(dir, "gate")
	c := testConfig(t, config.Command{Ext: ".py", Cmd: helperCommand(t, log, "a", gateOption(gate))})
	py := filepath.Join(dir, "a.py")

	first := event(py)
	first.Time -= int64(time.Second) // clearly before the run starts, however coarse the clock
	g.handleEvent(c, 60*1000, false, first)
	waitForLines(t, log, "a start", 1)
	g.handleEvent(c, 60*1000, false, first) // delivered late
	openGate(t, gate)                       // the first run ends only now
	waitUntilIdle(t, g)

	if n := g.InvokeCount(); n != 1 {
		t.Fatalf("ran %d times, want 1: %v", n, readLog(log))
	}
}

// An event with the same time as the start of the current run may be a change the run missed (the
// clock is coarse on Windows): it must run the command once more, as before the rework.
func TestEventAtStartTimeRunsAgain(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	gate := filepath.Join(dir, "gate")
	c := testConfig(t, config.Command{Ext: ".py", Cmd: helperCommand(t, log, "a", gateOption(gate))})
	py := filepath.Join(dir, "a.py")

	g.handleEvent(c, 60*1000, false, event(py))
	waitForLines(t, log, "a start", 1)
	g.mu.Lock()
	started := g.runs[strings.TrimSpace(c.Commands[0].Cmd)].started
	g.mu.Unlock()
	g.handleEvent(c, 60*1000, false, notify.Event{Name: filepath.Clean(py), Time: started})
	openGate(t, gate)
	waitUntilIdle(t, g)

	if n := g.InvokeCount(); n != 2 {
		t.Fatalf("ran %d times, want 2", n)
	}
}

// In restart mode, a new event must kill the running command and start it again.
func TestRestartStopsCurrentRun(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	c := testConfig(t, config.Command{Ext: ".py", Cmd: helperCommand(t, log, "a", "-gaze.sleep=30s")})
	py := filepath.Join(dir, "a.py")

	first := event(py)
	first.Time -= int64(time.Second) // clearly before the run starts, however coarse the clock
	g.handleEvent(c, 60*1000, true, first)
	waitForLines(t, log, "a start", 1)

	g.handleEvent(c, 60*1000, true, first) // delivered late: seen by the current run already
	time.Sleep(300 * time.Millisecond)
	g.mu.Lock()
	running := len(g.runs)
	g.mu.Unlock()
	if running != 1 || countLines(log, "a start") != 1 {
		t.Fatalf("an old event stopped or restarted the command: %v", readLog(log))
	}

	var stdout bytes.Buffer
	func() {
		defer logger.Redirect(&stdout, nil)()
		g.handleEvent(c, 60*1000, true, event(py))
		waitForLines(t, log, "a start", 2)
	}()
	if !strings.Contains(stdout.String(), "Restart: ") {
		t.Errorf("the kill was not logged as a restart: %q", stdout.String())
	}
	if n := g.InvokeCount(); n != 2 {
		t.Fatalf("ran %d times, want 2", n)
	}
}

// When a run is stopped for a restart, the remaining lines of a multi-line command must not run.
func TestStoppedRunSkipsRemainingLines(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	c := testConfig(t)
	s := newStopper()
	s.stop("Restart")

	var stdout bytes.Buffer
	func() {
		defer logger.Redirect(&stdout, nil)()
		g.invoke([]string{helperCommand(t, log, "a"), helperCommand(t, log, "b")}, 60*1000, c.Log, s)
	}()
	if out := stdout.String(); out != "" {
		t.Errorf("lines were started after the run was stopped: %q", out)
	}
	time.Sleep(200 * time.Millisecond)
	if lines := readLog(log); len(lines) != 0 {
		t.Fatalf("lines ran after the run was stopped: %v", lines)
	}
}

// A line that cannot be run (here shell syntax) must say why, and stop the lines after it.
func TestInvalidLineStopsRemainingLines(t *testing.T) {
	g, dir := newTestGazer(t, "*.py")
	log := filepath.Join(dir, "log")
	c := testConfig(t)

	var stdout bytes.Buffer
	func() {
		defer logger.Redirect(&stdout, nil)()
		g.invoke([]string{helperCommand(t, log, "a"), "make && make test", helperCommand(t, log, "b")}, 60*1000, c.Log, newStopper())
	}()
	if !strings.Contains(stdout.String(), "shell syntax") {
		t.Errorf("the reason was not logged: %q", stdout.String())
	}
	if countLines(log, "a end") != 1 || countLines(log, "b start") != 0 {
		t.Fatalf("want the first line run and the last not: %v", readLog(log))
	}
}

// newTestGazer returns a Gazer that watches files matching pattern in a new temporary directory, and
// the directory. The directory holds a.py and a.rb. The Gazer is closed when the test ends, before
// the directory is removed: put the files of commands there.
func newTestGazer(t *testing.T, pattern string) (*Gazer, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"a.py", "a.rb"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, err := New([]string{filepath.Join(dir, pattern)}, 100)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return g, dir
}

// testConfig returns the preferred configuration with commands replaced.
func testConfig(t *testing.T, commands ...config.Command) *config.Config {
	t.Helper()
	c, err := config.LoadPreferredConfig()
	if err != nil {
		t.Fatal(err)
	}
	c.Commands = commands
	return c
}

func event(name string) notify.Event {
	return notify.Event{Name: filepath.Clean(name), Time: time.Now().UnixNano()}
}

// gateOption returns the helper process's option to wait for gate.
func gateOption(gate string) string {
	return fmt.Sprintf(`-gaze.gate="%s"`, filepath.ToSlash(gate))
}

// openGate creates gate, which lets helper processes started with -gaze.gate end.
func openGate(t *testing.T, gate string) {
	t.Helper()
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// waitUntilIdle waits until no command is running or due to run.
func waitUntilIdle(t *testing.T, g *Gazer) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		g.mu.Lock()
		n := len(g.runs)
		g.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("commands kept running")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestInvalidCommand(t *testing.T) {
	py1 := createTempFile(t, "*.py", `import datetime; print(datetime.datetime.now())`)
	rb1 := createTempFile(t, "*.rb", `print(Time.new)`)

	if py1 == "" || rb1 == "" {
		t.Fatal("Temp files error")
	}

	gazer, _ := New([]string{py1, rb1}, 100)
	if gazer == nil {
		t.Fatal()
	}
	defer gazer.Close()

	var commandConfigs config.Config

	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".rb", Cmd: "ruby {{file]]"})
	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".py", Cmd: ""})

	go func() { _ = gazer.Run(&commandConfigs, 10*1000, false) }()
	if gazer.InvokeCount() != 0 {
		t.Fatal()
	}

	for range 100 {
		touch(py1)
		touch(rb1)
		if gazer.InvokeCount() >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if gazer.InvokeCount() > 0 {
		t.Fatal()
	}
}

func TestGetAppropriateCommandOk(t *testing.T) {
	var commandConfigs config.Config

	var command string
	var err error

	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: "", Cmd: "echo"})
	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".txt", Cmd: ""})

	command, err = getMatchedCommand("a.txt", commandConfigs.Commands)
	if command != "" || err != nil {
		t.Fatal()
	}

	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".txt", Cmd: "echo"})

	command, err = getMatchedCommand("", commandConfigs.Commands)
	if command == "a.txt" || err != nil {
		t.Fatal()
	}
}

func TestGetAppropriateCommandError(t *testing.T) {
	var commandConfigs config.Config

	var command string
	var err error

	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".rb", Cmd: "ruby {{file]]"})
	commandConfigs.Commands = append(commandConfigs.Commands, config.Command{Ext: ".py", Cmd: "python {{file]]"})

	command, err = getMatchedCommand("a.txt", commandConfigs.Commands)
	if command != "" || err != nil {
		t.Fatal()
	}

	command, err = getMatchedCommand("a.rb", commandConfigs.Commands)
	if command != "" || err == nil {
		t.Fatal()
	}
	command, err = getMatchedCommand("a.py", commandConfigs.Commands)
	if command != "" || err == nil {
		t.Fatal()
	}
}

func TestInvalidTimeout(t *testing.T) {
	gazer, _ := New([]string{}, 100)
	defer gazer.Close()

	var err error

	err = gazer.Run(nil, 0, false)
	if err == nil {
		t.Fatal()
	}

	err = gazer.Run(nil, -1, false)
	if err == nil {
		t.Fatal()
	}
}

// createTempFile creates a file in a new directory, which is removed when the test ends.
func createTempFile(t *testing.T, pattern string, content string) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), pattern)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(file.Name())
}

func touch(fileName string) {
	file, err := os.OpenFile(fileName, os.O_RDWR|os.O_APPEND, 0666)
	if err != nil {
		return
	}
	// touch may race with the test's cleanup: a failure only means no event
	_, _ = file.WriteString("#\n")
	_ = file.Close()
}

func rename(t *testing.T, from string, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}
