/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package notify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/fsnotify/fsnotify"
	"github.com/wtetsu/gaze/pkg/gutil"
	"github.com/wtetsu/gaze/pkg/logger"
	"github.com/wtetsu/gaze/pkg/uniq"
)

// Notify delivers events to a channel when files are virtually updated.
// "create+rename" is regarded as "update".
type Notify struct {
	// Events delivers the events. It is closed when the watching stops: after Close(), or when the
	// watcher stops on its own (see Err).
	Events chan Event
	// Errors receives watcher errors on a best-effort basis. Every error is logged anyway,
	// and errors that do not fit in the buffer are dropped here rather than block the watching.
	// Nothing in gaze reads it at present.
	Errors                  chan error
	watcher                 watcher
	closeOnce               sync.Once
	stop                    chan struct{} // closed by Close() to stop wait()
	done                    chan struct{} // closed when wait() returns
	closeTimeout            time.Duration // how long Close() waits for the watcher to close
	times                   map[string]int64
	pendingPeriod           atomic.Int64 // ms; read by wait(), may be set by PendingPeriod() at any time
	regardRenameAsModPeriod int64
	detectCreate            bool
	candidates              []string
	backlog                 []fsnotify.Event // events taken while a watcher call was in progress
	errorLogInterval        time.Duration    // errors of one kind are logged at most once in this time
	errorLogs               map[string]*errorLog
	err                     error // why the watching stopped; written by wait() before it closes Events
}

// defaultCloseTimeout is how long Close() waits for the watcher to close. fsnotify can lose the
// signal to close on Windows when it reports an error at the same moment (v1.10.1), and then its
// Close never returns: Notify gives up on it rather than hang.
const defaultCloseTimeout = 500 * time.Millisecond

// errGaveUp is returned by call when the watcher did not answer in time.
var errGaveUp = errors.New("the watcher did not answer in time")

// errorBufferSize is how many watcher errors Errors holds for a reader that is not waiting on it.
const errorBufferSize = 16

// watcher is the part of fsnotify.Watcher that Notify uses. Tests replace it with a fake.
type watcher interface {
	Add(name string) error
	Close() error
	Events() <-chan fsnotify.Event
	Errors() <-chan error
}

// fsWatcher is a watcher backed by fsnotify.
type fsWatcher struct{ w *fsnotify.Watcher }

func (f fsWatcher) Add(name string) error         { return f.w.Add(name) }
func (f fsWatcher) Close() error                  { return f.w.Close() }
func (f fsWatcher) Events() <-chan fsnotify.Event { return f.w.Events }
func (f fsWatcher) Errors() <-chan error          { return f.w.Errors }

// Event represents a single file system notification.
type Event struct {
	Name string
	Time int64
}

// Op describes a set of file operations.
type Op = fsnotify.Op

// Close disposes internal resources and waits until the watching goroutine has stopped.
// It is safe to call more than once, and from more than one goroutine.
func (n *Notify) Close() {
	n.closeOnce.Do(func() {
		close(n.stop)
		<-n.done // wait() closes the watcher itself before it returns (see closeWatcher)
	})
}

// New creates a Notify
func New(patterns []string, maxWatchDirs int) (*Notify, error) {
	candidates := findCandidatesDirectories(patterns)
	watchDirs := findActualDirs(candidates, maxWatchDirs)

	if len(watchDirs) > maxWatchDirs {
		logger.Error("%s\n...", strings.Join(watchDirs[:maxWatchDirs], "\n"))
		return nil, errors.New("too many watchDirs")
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		logger.ErrorObject(err)
		return nil, err
	}
	return start(fsWatcher{w}, watchDirs, candidates), nil
}

// start makes a Notify that watches watchDirs with w, and starts watching.
func start(w watcher, watchDirs []string, candidates []string) *Notify {
	n := &Notify{
		Events:                  make(chan Event),
		Errors:                  make(chan error, errorBufferSize),
		watcher:                 w,
		stop:                    make(chan struct{}),
		done:                    make(chan struct{}),
		closeTimeout:            defaultCloseTimeout,
		errorLogInterval:        time.Second,
		errorLogs:               make(map[string]*errorLog),
		times:                   make(map[string]int64),
		regardRenameAsModPeriod: 1000,
		detectCreate:            true,
		candidates:              candidates,
	}
	n.pendingPeriod.Store(100)

	for _, dir := range watchDirs {
		err := n.call(func() error { return w.Add(dir) }, 0)
		if err != nil {
			if errors.Is(err, syscall.EBADF) {
				logger.Info("%s: %v", dir, err)
			} else if errors.Is(err, syscall.ENOSPC) {
				n.logError(dir, err) // the limit of watches: throttled, with a hint
			} else {
				logger.Error("%s: %v", dir, err) // every one: the user needs to know what is not watched
			}
		} else {
			logger.Info("gazing at: %s", dir)
		}
	}

	go n.wait()
	return n
}

func findActualDirs(patterns []string, maxWatchDirs int) []string {
	targets := uniq.New()

	for _, pattern := range patterns {
		dirs := findDirsByPattern(pattern)
		targets.AddAll(dirs)

		if targets.Len() > maxWatchDirs {
			break
		}
	}
	return targets.List()
}

// ["aaa/bbb/ccc"] -> [".", "aaa", "aaa/bbb", "aaa/bbb/ccc"]
// ["../aaa/bbb/ccc"] -> ["..", "../aaa", "../aaa/bbb", "../aaa/bbb/ccc"]
// ["/aaa/bbb/ccc"] -> ["/", "/aaa", "/aaa/bbb", "/aaa/bbb/ccc"]
func findCandidatesDirectories(patterns []string) []string {
	targets := uniq.New()

	for _, pattern := range patterns {
		paths := parsePathPattern(pattern)
		for _, path := range slices.Backward(paths) {
			targets.Add(path)
		}
	}
	return targets.List()
}

// "aaa/bbb/ccc/*/ddd/eee/*" -> ["aaa/bbb/ccc/*/ddd/eee/*", "aaa/bbb/ccc/*/ddd/eee", "aaa/bbb/ccc/*/ddd", "aaa/bbb/ccc/*", "aaa/bbb/ccc", "aaa/bbb", "aaa", "."]
func parsePathPattern(pathPattern string) []string {
	result := []string{}

	if len(pathPattern) == 0 {
		return result
	}
	if pathPattern == "/" || pathPattern == "\\" || pathPattern == "." || pathPattern == ".." {
		return []string{pathPattern}
	}

	result = append(result, pathPattern)

	isAbs := filepath.IsAbs(pathPattern) || pathPattern[0] == '/'
	isParent := strings.HasPrefix(pathPattern, "..")
	isWinAbs := pathPattern[0] != '/' && isAbs
	isExplicitCurrent := false
	isCurrent := !isAbs && !isParent
	if isCurrent {
		isExplicitCurrent = strings.HasPrefix(pathPattern, ".")
	}

	winFirstDelimiter := -1
	if isWinAbs {
		winFirstDelimiter = strings.Index(pathPattern, "\\")
	}

	for i := len(pathPattern) - 1; i >= 0; i-- {
		ch := pathPattern[i]

		if ch == '/' || ch == '\\' {

			if i > 0 {
				p := pathPattern[0:i]
				if winFirstDelimiter == i {
					p += "\\"
				}
				result = append(result, p)
			} else {
				result = append(result, "/")
			}
		}
	}

	if len(result) <= 1 {
		if !isAbs && !isExplicitCurrent {
			result = append(result, ".")
		}
	} else {
		if isCurrent && !isExplicitCurrent {
			result = append(result, ".")
		}
	}

	return result
}

func findDirsByPattern(pattern string) []string {
	patternDir := filepath.Dir(pattern)
	logger.Debug("pattern: %s", pattern)
	logger.Debug("patternDir: %s", patternDir)

	var targets []string

	realDir := findRealDirectory(patternDir)
	if len(realDir) > 0 {
		targets = append(targets, realDir)
	}

	_, dirs1 := gutil.Find(pattern)
	targets = append(targets, dirs1...)

	_, dirs2 := gutil.Find(patternDir)
	targets = append(targets, dirs2...)

	return targets
}

func findRealDirectory(path string) string {
	entries := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")

	currentPath := ""
	for i := range entries {
		if containsWildcard(entries[i]) {
			break
		}

		currentPath += entries[i] + string(filepath.Separator)
	}
	currentPath = strings.TrimSuffix(currentPath, string(filepath.Separator))

	if gutil.IsDir(currentPath) {
		return currentPath
	} else {
		return ""
	}
}

func containsWildcard(path string) bool {
	return strings.ContainsAny(path, "*?[{")
}

func shouldWatch(dirPath string, candidates []string) bool {
	dirPathSlash := filepath.ToSlash(dirPath)
	if !gutil.IsDir(dirPathSlash) {
		return false
	}

	for _, pattern := range candidates {
		patternSlash := filepath.ToSlash(pattern)
		ok, _ := doublestar.Match(patternSlash, dirPathSlash)
		if ok {
			return true
		}
	}

	return false
}

func (n *Notify) watchNewDirRecursive(dirPath string) {
	if n.stopped() {
		return // Close() has been called: do not keep adding watches for a large tree
	}
	n.watchNewDir(dirPath)
	if n.stopped() {
		return
	}
	subDirs, err := os.ReadDir(dirPath)
	if err != nil {
		logger.Error("ReadDir: %s", err)
		return
	}
	for _, subDir := range subDirs {
		if subDir.IsDir() {
			subDirPath := filepath.Join(dirPath, subDir.Name())
			n.watchNewDirRecursive(subDirPath)
		}
	}
}

func (n *Notify) wait() {
	defer close(n.done)
	defer n.closeWatcher()
	defer close(n.Events) // wait() is the only sender
	for {
		if n.stopped() {
			return
		}
		if len(n.backlog) > 0 {
			event := n.backlog[0]
			n.backlog = n.backlog[1:]
			if !n.handle(event) {
				return
			}
			continue
		}
		select {
		case <-n.stop:
			return
		case event, ok := <-n.watcher.Events():
			if !ok {
				n.reportUnexpectedStop()
				return
			}
			if !n.handle(event) {
				return
			}
		case err, ok := <-n.watcher.Errors():
			if !ok {
				n.reportUnexpectedStop()
				return
			}
			n.handleError(err)
		}
	}
}

// handle processes one event from the watcher. It returns false once Close() has been called.
func (n *Notify) handle(event fsnotify.Event) bool {
	normalizedName := filepath.Clean(event.Name)

	logger.Debug("IsDir: %s", gutil.IsDir(normalizedName))
	if event.Has(fsnotify.Create) && shouldWatch(normalizedName, n.candidates) {
		logger.Info("gazing at: %s", normalizedName)
		n.watchNewDirRecursive(normalizedName)
	}

	if !n.shouldExecute(normalizedName, event) {
		return true
	}
	logger.Debug("notified: %s: %s", normalizedName, event.Op)
	now := time.Now().UnixNano()
	n.times[normalizedName] = now
	return n.send(Event{Name: normalizedName, Time: now})
}

// handleError logs an error from the watcher and forwards it to Errors.
func (n *Notify) handleError(err error) {
	n.logError("watcher", err)
	// Never block on Errors: when the buffer is full, the error is only logged.
	select {
	case n.Errors <- err:
	default:
	}
}

// call runs f, a call to the watcher, and keeps taking the watcher's events and errors until f returns.
// fsnotify on Windows answers Add and Close only after it has sent what came before (its Events holds
// 50), so a call made while nobody reads could wait forever. The events taken meanwhile go to backlog,
// in order, for wait() to handle next.
//
// Only one goroutine calls the watcher at a time: start(), then wait(). fsnotify on Windows may never
// answer an Add that overlaps Close. (The exception: an Add that call() has given up on.)
//
// call gives up and returns errGaveUp after limit, when limit > 0, or closeTimeout after Close()
// has been called; f keeps running on its own then.
func (n *Notify) call(f func() error, limit time.Duration) error {
	result := make(chan error, 1)
	go func() { result <- f() }()

	var timeout <-chan time.Time
	if limit > 0 {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		timeout = timer.C
	}
	stop := n.stop
	events, errs := n.watcher.Events(), n.watcher.Errors()
	for {
		select {
		case err := <-result:
			return err
		case <-stop:
			stop = nil
			if timeout == nil {
				timer := time.NewTimer(n.closeTimeout)
				defer timer.Stop()
				timeout = timer.C
			}
		case event, open := <-events:
			if !open {
				events = nil // closed: wait() notices it later
				continue
			}
			n.backlog = append(n.backlog, event)
		case err, open := <-errs:
			if !open {
				errs = nil
				continue
			}
			n.handleError(err)
		case <-timeout:
			return errGaveUp
		}
	}
}

// closeWatcher closes the watcher, giving up after closeTimeout.
func (n *Notify) closeWatcher() {
	if err := n.call(n.watcher.Close, n.closeTimeout); errors.Is(err, errGaveUp) {
		logger.Info("watcher did not close within %v: left behind", n.closeTimeout)
	}
	n.backlog = nil
}

// stopped reports whether Close() has been called.
func (n *Notify) stopped() bool {
	select {
	case <-n.stop:
		return true
	default:
		return false
	}
}

// send delivers an event to Events. It returns false, without delivering, once Close() has been called.
func (n *Notify) send(e Event) bool {
	if n.stopped() {
		return false // checked first: the select below picks at random when both cases are ready
	}
	select {
	case n.Events <- e:
		return true
	case <-n.stop:
		return false
	}
}

// reportUnexpectedStop records that the watcher's channels were closed by something other than Close().
// (Close() lets wait() close the watcher; see closeWatcher.)
func (n *Notify) reportUnexpectedStop() {
	if !n.stopped() {
		n.err = errors.New("watcher stopped unexpectedly: files are no longer watched")
	}
}

// Err returns why the watching stopped on its own, or nil. Call it after Events has been closed.
func (n *Notify) Err() error {
	return n.err
}

func (n *Notify) watchNewDir(dir string) {
	err := n.call(func() error { return n.watcher.Add(dir) }, 0)
	if errors.Is(err, errGaveUp) {
		logger.Info("watcher.Add(%s) did not return before Close(): left behind", dir)
	} else if err != nil {
		n.logError("watcher.Add", err)
	}
}

func (n *Notify) shouldExecute(filePath string, ev fsnotify.Event) bool {
	const W = fsnotify.Write
	const R = fsnotify.Rename
	const C = fsnotify.Create

	applicable := ev.Has(W) || ev.Has(R) || (n.detectCreate && ev.Has(C))
	if !applicable {
		logger.Debug("skipped: %s: %s (Op is not applicable)", filePath, ev.Op)
		return false
	}

	lastExecutionTime := n.times[filePath]

	if !gutil.IsFile(filePath) {
		logger.Debug("skipped: %s: %s (not a file)", filePath, ev.Op)
		return false
	}

	if strings.Contains(filePath, "'") || strings.Contains(filePath, "\"") {
		logger.Debug("skipped: %s: %s (unsupported character)", filePath, ev.Op)
		return false
	}

	modifiedTime := gutil.GetFileModifiedTime(filePath)

	if ev.Has(W) || ev.Has(C) {
		elapsed := modifiedTime - lastExecutionTime
		logger.Debug("lastExecutionTime(%s): %d, %d", ev.Op, lastExecutionTime, elapsed)
		if elapsed < n.pendingPeriod.Load()*1000000 {
			logger.Debug("skipped: %s: %s (too frequent)", filePath, ev.Op)
			return false
		}
	}
	if ev.Has(R) {
		elapsed := time.Now().UnixNano() - modifiedTime
		logger.Debug("lastExecutionTime(%s): %d, %d", ev.Op, lastExecutionTime, elapsed)
		if elapsed > n.regardRenameAsModPeriod*1000000 {
			logger.Debug("skipped: %s: %s (unnatural rename)", filePath, ev.Op)
			return false
		}
	}

	return true
}

// PendingPeriod sets new pendingPeriod(ms).
func (n *Notify) PendingPeriod(p int64) {
	n.pendingPeriod.Store(p)
}

// errorLog records when an error of one kind was last logged, and how many have not been logged since.
type errorLog struct {
	last       time.Time
	suppressed int
}

// errorKind sorts errors so that a burst of one kind is logged once. Errors that carry a path, such
// as a failed Add for each new directory, would never repeat word for word.
func errorKind(err error) string {
	switch {
	case errors.Is(err, fsnotify.ErrEventOverflow):
		return "overflow"
	case errors.Is(err, syscall.ENOSPC):
		return "nospace"
	default:
		return "other"
	}
}

// logError logs an error from the watcher, unless one of its kind was logged within errorLogInterval.
// The number of errors left out is added to the next one of that kind. Only wait() calls it (also
// through call() in start(), before wait() runs).
func (n *Notify) logError(context string, err error) {
	kind := errorKind(err)
	l := n.errorLogs[kind]
	if l == nil {
		l = &errorLog{}
		n.errorLogs[kind] = l
	}
	now := time.Now()
	if !l.last.IsZero() && now.Sub(l.last) < n.errorLogInterval {
		l.suppressed++
		return
	}

	message := fmt.Sprintf("%s: %v", context, err)
	switch kind {
	case "overflow":
		message += " (some changes were missed)"
	case "nospace":
		message += " (on Linux, the limit of inotify watches may be too low: fs.inotify.max_user_watches)"
	}
	if l.suppressed > 0 {
		message += fmt.Sprintf(" (%d similar errors not shown)", l.suppressed)
	}
	logger.Error("%s", message)
	l.last = now
	l.suppressed = 0
}
