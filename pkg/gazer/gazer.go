/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wtetsu/gaze/pkg/config"
	"github.com/wtetsu/gaze/pkg/gutil"
	"github.com/wtetsu/gaze/pkg/logger"
	"github.com/wtetsu/gaze/pkg/notify"
)

// Gazer gazes filesystem.
type Gazer struct {
	patterns    []string
	notify      *notify.Notify
	invokeCount atomic.Uint64
	closeOnce   sync.Once

	mu     sync.Mutex // guards runs and closed; never held while waiting for anything
	runs   map[string]*run
	closed bool
	wg     sync.WaitGroup // the goroutines of runs
}

// run is the state of one command (a key: the rendered command lines). While it exists, one goroutine
// runs the command, again and again as long as events come in that the last start may have missed.
type run struct {
	pending bool     // the command is due to run (again)
	started int64    // when the current (or last) execution started
	current *stopper // stops the current execution: restart mode, or Close()
}

// stopCurrent stops the current execution, if any. Call it with Gazer.mu held.
func (r *run) stopCurrent(reason string) {
	if r.current != nil {
		r.current.stop(reason)
		r.current = nil
	}
}

// closeWait is how long Close() waits for the running commands to stop.
const closeWait = 3 * time.Second

// New returns a new Gazer.
func New(patterns []string, maxWatchDirs int) (*Gazer, error) {
	cleanPatterns := make([]string, len(patterns))
	for i, p := range patterns {
		cleanPatterns[i] = filepath.Clean(p)
	}

	notify, err := notify.New(cleanPatterns, maxWatchDirs)
	if err != nil {
		return nil, err
	}
	return &Gazer{
		patterns: cleanPatterns,
		notify:   notify,
		runs:     make(map[string]*run),
	}, nil
}

// Close stops watching, which ends Run, and kills the running commands and waits for them, up to
// closeWait. It is safe to call more than once.
func (g *Gazer) Close() {
	g.closeOnce.Do(func() {
		g.mu.Lock()
		g.closed = true
		for _, r := range g.runs {
			r.stopCurrent("Stop")
		}
		g.mu.Unlock()

		g.notify.Close()

		stopped := make(chan struct{})
		go func() {
			g.wg.Wait()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(closeWait):
			logger.Notice("some commands did not stop")
		}
	})
}

// notIgnored returns the signals that gaze was not started with ignored: "nohup gaze" must keep
// running when the terminal is gone.
func notIgnored(signals ...os.Signal) []os.Signal {
	var result []os.Signal
	for _, sig := range signals {
		if !signal.Ignored(sig) {
			result = append(result, sig)
		}
	}
	return result
}

// Run starts to gaze. It returns when Close() is called, on Ctrl-C (SIGINT), SIGTERM or SIGHUP, or
// when the watching stops on its own, with the reason.
func (g *Gazer) Run(configs *config.Config, timeoutMills int64, restart bool) error {
	if timeoutMills <= 0 {
		return errors.New("timeout must be more than 0")
	}

	// On Unix, commands run in their own process groups, which the terminal's Ctrl-C and signals to
	// gaze do not reach: gaze stops them in Close(), after Run returns.
	sigInt := make(chan os.Signal, 1)
	if signals := notIgnored(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP); len(signals) > 0 {
		signal.Notify(sigInt, signals...) // with no signals, Notify would catch every signal
	}
	defer signal.Stop(sigInt)

	for {
		select {
		case event, ok := <-g.notify.Events:
			if !ok {
				return g.notify.Err() // nil after Close()
			}
			logger.Debug("Receive: %s", event.Name)
			g.handleEvent(configs, timeoutMills, restart, event)
		case <-sigInt:
			// From now on, Ctrl-C ends the process at once, even if shutting down gets stuck.
			signal.Stop(sigInt)
			return nil
		}
	}
}

// handleEvent starts the command for the event, or marks it to run again. It never waits for a command.
func (g *Gazer) handleEvent(config *config.Config, timeoutMills int64, restart bool, event notify.Event) {
	commandStringList := g.tryToFindCommand(event.Name, config.Commands)
	if commandStringList == nil {
		return
	}
	key := strings.Join(commandStringList, "\n")

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}

	r := g.runs[key]
	if r == nil {
		r = &run{pending: true}
		g.runs[key] = r
		g.wg.Add(1)
		go g.repeat(key, r, commandStringList, timeoutMills, config.Log)
		return
	}
	if r.pending {
		return // the coming start sees this change
	}
	// An event older than the current execution's start has been seen by that execution already.
	// One with the same time may have been missed: the clock is coarse on some systems.
	if event.Time < r.started {
		logger.Debug("Abolish: %d, %d", r.started, event.Time)
		return
	}
	r.pending = true
	if restart {
		r.stopCurrent("Restart")
	}
}

// repeat runs the command of r while it is pending, then removes r.
func (g *Gazer) repeat(key string, r *run, commandStringList []string, timeoutMills int64, logConfig *config.Log) {
	defer g.wg.Done()
	for {
		g.mu.Lock()
		if g.closed || !r.pending {
			delete(g.runs, key)
			g.mu.Unlock()
			logger.Debug("Done: %s", key)
			return
		}
		r.pending = false
		r.started = time.Now().UnixNano()
		current := newStopper()
		r.current = current
		g.mu.Unlock()

		g.invokeCount.Add(1)
		g.invoke(commandStringList, timeoutMills, logConfig, current)
	}
}

// invoke executes the command lines in order. It stops at the first one that fails, or when s stops it.
func (g *Gazer) invoke(commandStringList []string, timeoutMills int64, logConfig *config.Log, s *stopper) {
	commandSize := len(commandStringList)

	for i, commandString := range commandStringList {
		if s.stopped() {
			return // restart or Close(): skip the remaining lines
		}
		logCommandStart(logConfig, commandString, commandSize, i)

		cmd, err := createCommand(commandString)
		if err != nil {
			logger.NoticeObject(err)
			break
		}
		cmdResult := executeCommandOrTimeout(cmd, timeoutMills, s)
		elapsed := cmdResult.EndTime.UnixNano() - cmdResult.StartTime.UnixNano()
		logCommandEnd(logConfig, commandString, elapsed/1_000_000)
		if cmdResult.Err != nil {
			if len(cmdResult.Err.Error()) > 0 {
				logger.NoticeObject(cmdResult.Err)
			}
			break
		}
	}
}

func (g *Gazer) tryToFindCommand(filePath string, commandConfigs []config.Command) []string {
	if !matchAny(g.patterns, filePath) {
		return nil
	}

	rawCommandString, err := getMatchedCommand(filePath, commandConfigs)
	if err != nil {
		logger.NoticeObject(err)
		return nil
	}

	commandStringList := splitCommand(rawCommandString)
	if len(commandStringList) == 0 {
		logger.Debug("Command not found: %s", filePath)
		return nil
	}

	return commandStringList
}

func logCommandStart(logConfig *config.Log, commandString string, commandSize int, i int) {
	params := makeCommonLogParams(commandString)

	if commandSize >= 2 {
		params["step"] = "(" + strconv.Itoa(i+1) + "/" + strconv.Itoa(commandSize) + ")"
	}

	log := logConfig.RenderStart(params)
	if log != "" {
		logger.NoticeWithBlank(log)
	}
}

func logCommandEnd(logConfig *config.Log, commandString string, elapsedMs int64) {
	params := makeCommonLogParams(commandString)
	params["elapsed_ms"] = strconv.FormatInt(elapsedMs, 10)
	log := logConfig.RenderEnd(params)
	if log != "" {
		logger.Notice(log)
	}
}

func makeCommonLogParams(makeCommonLogParams string) map[string]string {
	now := time.Now()
	return map[string]string{
		"command": makeCommonLogParams,
		"YYYY":    now.Format("2006"),
		"MM":      now.Format("01"),
		"DD":      now.Format("02"),
		"HH":      now.Format("15"),
		"mm":      now.Format("04"),
		"ss":      now.Format("05"),
		"SSS":     now.Format(".000")[1:], // Remove the leading dot
	}
}

func matchAny(watchFiles []string, s string) bool {
	for _, f := range watchFiles {
		if gutil.GlobMatch(f, s) {
			return true
		}
	}
	return false
}

func getMatchedCommand(filePath string, commandConfigs []config.Command) (string, error) {
	var result string
	var resultError error
	for _, c := range commandConfigs {
		if c.Match(filePath) {
			command, err := render(c.Cmd, filePath)
			result = command
			resultError = err
			break
		}
	}
	return result, resultError
}

var newLines = regexp.MustCompile("\r\n|\n\r|\n|\r")

func splitCommand(commandString string) []string {
	var commandList []string
	for _, rawCmd := range newLines.Split(commandString, -1) {
		cmd := strings.TrimSpace(rawCmd)
		if len(cmd) > 0 {
			commandList = append(commandList, cmd)
		}
	}
	return commandList
}

// InvokeCount returns how many times a command has been started.
func (g *Gazer) InvokeCount() uint64 {
	return g.invokeCount.Load()
}
