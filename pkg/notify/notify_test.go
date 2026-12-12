/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package notify

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/wtetsu/gaze/pkg/logger"
)

func TestUtilFunctions(t *testing.T) {
	logger.Level(logger.VERBOSE)

	tmpDir := createTempDir(t)

	if tmpDir == "" {
		t.Fatal("Temp files error")
	}

	mkdirAll(t, tmpDir+"/dir0")
	mkdirAll(t, tmpDir+"/dir1/dir2a/dir3a")
	mkdirAll(t, tmpDir+"/dir1/dir2a/dir3b")
	mkdirAll(t, tmpDir+"/dir1/dir2a/dir3c")
	mkdirAll(t, tmpDir+"/dir1/dir2b/dir3a")
	mkdirAll(t, tmpDir+"/dir1/dir2b/dir3b")
	mkdirAll(t, tmpDir+"/dir1/dir2b/dir3c")

	createTempFileWithDir(t, tmpDir+"/dir1/dir2b/dir3b", "*.tmp", `puts "Hello from Ruby`)

	actual1 := findActualDirs([]string{tmpDir + "/*"}, 100)
	sort.Strings(actual1)

	expected1 := []string{
		tmpDir,
		tmpDir + "/dir0",
		tmpDir + "/dir1",
	}

	for i := range expected1 {

		if filepath.Clean(actual1[i]) != filepath.Clean(expected1[i]) {
			t.Fatalf("%s != %s", actual1[i], expected1[i])
		}
	}

	actual2 := findActualDirs([]string{tmpDir + "/**"}, 100)
	sort.Strings(actual2)

	expected2 := []string{
		tmpDir,
		tmpDir + "/dir0",
		tmpDir + "/dir1",
		tmpDir + "/dir1/dir2a",
		tmpDir + "/dir1/dir2a/dir3a",
		tmpDir + "/dir1/dir2a/dir3b",
		tmpDir + "/dir1/dir2a/dir3c",
		tmpDir + "/dir1/dir2b",
		tmpDir + "/dir1/dir2b/dir3a",
		tmpDir + "/dir1/dir2b/dir3b",
		tmpDir + "/dir1/dir2b/dir3c",
	}

	for i := range expected2 {

		if filepath.Clean(actual2[i]) != filepath.Clean(expected2[i]) {
			t.Fatalf("%s != %s", actual2[i], expected2[i])
		}
	}
}

func TestFindRealDirectory(t *testing.T) {
	tmpDir := createTempDir(t)

	if tmpDir == "" {
		t.Fatal("Temp files error")
	}

	mkdirAll(t, tmpDir+"/dir0/dir1/dir2/dir3")

	var r string

	r = findRealDirectory(tmpDir + "/dir0/dir1/dir2/dir3")
	if r != filepath.Clean(tmpDir+"/dir0/dir1/dir2/dir3") {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory(tmpDir + "/dir0/dir1/dir2/**")
	if r != filepath.Clean(tmpDir+"/dir0/dir1/dir2") {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory(tmpDir + "/dir0/dir1/")
	if r != filepath.Clean(tmpDir+"/dir0/dir1") {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory(tmpDir + "/dir0/dir1/**/dir3")
	if r != filepath.Clean(tmpDir+"/dir0/dir1") {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory(tmpDir + "/?ir?/dir1/dir2/dir3")
	if r != filepath.Clean(tmpDir) {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory(tmpDir + "/dir0/dir1/\\*\\?\\[\\]/dir3")
	if r != filepath.Clean(tmpDir+"/dir0/dir1") {
		t.Fatal("Unexpected result:" + r)
	}

	r = findRealDirectory("invalid/path/")
	if r != "" {
		t.Fatal("Unexpected result:" + r)
	}
}

func TestTooManyDirectories(t *testing.T) {
	tmpDir := createTempDir(t)

	if tmpDir == "" {
		t.Fatal("Temp files error")
	}

	// Create 100 directories
	for i := range 9 {
		for j := range 10 {
			path := fmt.Sprintf("%s/%d/%d", tmpDir, i, j)
			mkdirAll(t, path)
		}
	}

	t.Chdir(tmpDir)

	newNotify := func(maxWatchDirs int) error {
		n, err := New([]string{"**"}, maxWatchDirs)
		if n != nil {
			closeOnCleanup(t, n)
		}
		return err
	}

	// Safe
	if err := newNotify(100); err != nil {
		t.Fatal("Temp files error:" + err.Error())
	}

	// Out
	if err := newNotify(99); err == nil {
		t.Fatal("Temp files error")
	}

	// Exceeds 100 directories
	path := fmt.Sprintf("%s/%d/%d/%d", tmpDir, 99, 99, 99)
	mkdirAll(t, path)

	// Safe
	if err := newNotify(103); err != nil {
		t.Fatal("Temp files error")
	}

	// Out
	if err := newNotify(102); err == nil {
		t.Fatal("Temp files error")
	}
}

func TestFindCandidatesDirectories(t *testing.T) {
	type testData struct {
		args     []string
		expected []string
	}
	testDataList := []testData{
		{[]string{"aaa/bbb/ccc"}, []string{".", "aaa", "aaa/bbb", "aaa/bbb/ccc"}},
		{[]string{"../aaa/bbb/ccc"}, []string{"..", "../aaa", "../aaa/bbb", "../aaa/bbb/ccc"}},
		{[]string{"/aaa/bbb/ccc"}, []string{"/", "/aaa", "/aaa/bbb", "/aaa/bbb/ccc"}},
		{[]string{"aaa/bbb/ccc", "aaa/bbb/ddd", "."}, []string{".", "aaa", "aaa/bbb", "aaa/bbb/ccc", "aaa/bbb/ddd"}},

		{[]string{"aaa\\bbb\\ccc"}, []string{".", "aaa", "aaa\\bbb", "aaa\\bbb\\ccc"}},
	}

	if os.PathSeparator == '\\' {
		testDataList = append(testDataList, testData{[]string{"c:\\aaa\\bbb\\ccc"}, []string{"c:\\", "c:\\aaa", "c:\\aaa\\bbb", "c:\\aaa\\bbb\\ccc"}})
	}

	for _, rawData := range testDataList {
		actual := findCandidatesDirectories(rawData.args)
		if !reflect.DeepEqual(actual, rawData.expected) {
			t.Fatalf("param: %s, actual:%s, expected:%s",
				strings.Join(rawData.args, ","),
				strings.Join(actual, ","),
				strings.Join(rawData.expected, ","),
			)
		}
	}
}

func TestParsePathPattern(t *testing.T) {
	type testData struct {
		arg      string
		expected []string
	}

	testDataList := []testData{
		{"*", []string{"*", "."}},
		{"*/aaa", []string{"*/aaa", "*", "."}},
		{"aaa/*/bbb/ccc/*", []string{"aaa/*/bbb/ccc/*", "aaa/*/bbb/ccc", "aaa/*/bbb", "aaa/*", "aaa", "."}},
		{"*/aaa/*/bbb/ccc/*", []string{"*/aaa/*/bbb/ccc/*", "*/aaa/*/bbb/ccc", "*/aaa/*/bbb", "*/aaa/*", "*/aaa", "*", "."}},

		{"**", []string{"**", "."}},
		{"**/aaa", []string{"**/aaa", "**", "."}},
		{"aaa/**/bbb/ccc/**", []string{"aaa/**/bbb/ccc/**", "aaa/**/bbb/ccc", "aaa/**/bbb", "aaa/**", "aaa", "."}},
		{"**/aaa/**/bbb/ccc/**", []string{"**/aaa/**/bbb/ccc/**", "**/aaa/**/bbb/ccc", "**/aaa/**/bbb", "**/aaa/**", "**/aaa", "**", "."}},

		{"?", []string{"?", "."}},
		{"?/aaa", []string{"?/aaa", "?", "."}},
		{"aaa/?/bbb/ccc/?", []string{"aaa/?/bbb/ccc/?", "aaa/?/bbb/ccc", "aaa/?/bbb", "aaa/?", "aaa", "."}},
		{"?/aaa/?/bbb/ccc/?", []string{"?/aaa/?/bbb/ccc/?", "?/aaa/?/bbb/ccc", "?/aaa/?/bbb", "?/aaa/?", "?/aaa", "?", "."}},

		{"aaa/bbb/ccc/*/ddd/eee/*", []string{"aaa/bbb/ccc/*/ddd/eee/*", "aaa/bbb/ccc/*/ddd/eee", "aaa/bbb/ccc/*/ddd", "aaa/bbb/ccc/*", "aaa/bbb/ccc", "aaa/bbb", "aaa", "."}},
		{"aaa/bbb/ccc/?/ddd/eee/*", []string{"aaa/bbb/ccc/?/ddd/eee/*", "aaa/bbb/ccc/?/ddd/eee", "aaa/bbb/ccc/?/ddd", "aaa/bbb/ccc/?", "aaa/bbb/ccc", "aaa/bbb", "aaa", "."}},
		{"aaa/bbb/ccc/**/ddd/eee/*", []string{"aaa/bbb/ccc/**/ddd/eee/*", "aaa/bbb/ccc/**/ddd/eee", "aaa/bbb/ccc/**/ddd", "aaa/bbb/ccc/**", "aaa/bbb/ccc", "aaa/bbb", "aaa", "."}},

		{"../aaa", []string{"../aaa", ".."}},
		{"../aaa/bbb", []string{"../aaa/bbb", "../aaa", ".."}},
		{"../aaa/bbb/ccc", []string{"../aaa/bbb/ccc", "../aaa/bbb", "../aaa", ".."}},
		{"../aaa/bbb/ccc/ddd", []string{"../aaa/bbb/ccc/ddd", "../aaa/bbb/ccc", "../aaa/bbb", "../aaa", ".."}},

		{"./aaa", []string{"./aaa", "."}},
		{"./aaa/bbb", []string{"./aaa/bbb", "./aaa", "."}},
		{"./aaa/bbb/ccc", []string{"./aaa/bbb/ccc", "./aaa/bbb", "./aaa", "."}},
		{"./aaa/bbb/ccc/ddd", []string{"./aaa/bbb/ccc/ddd", "./aaa/bbb/ccc", "./aaa/bbb", "./aaa", "."}},

		{"", []string{}},
		{"/", []string{"/"}},
		{".", []string{"."}},
		{"..", []string{".."}},

		{"/aaa", []string{"/aaa", "/"}},
		{"/aaa/bbb", []string{"/aaa/bbb", "/aaa", "/"}},
		{"/aaa/bbb/ccc", []string{"/aaa/bbb/ccc", "/aaa/bbb", "/aaa", "/"}},
		{"/aaa/bbb/ccc/ddd", []string{"/aaa/bbb/ccc/ddd", "/aaa/bbb/ccc", "/aaa/bbb", "/aaa", "/"}},

		{"aaa", []string{"aaa", "."}},
		{"aaa/bbb", []string{"aaa/bbb", "aaa", "."}},
		{"aaa/bbb/ccc", []string{"aaa/bbb/ccc", "aaa/bbb", "aaa", "."}},
		{"aaa/bbb/ccc/ddd", []string{"aaa/bbb/ccc/ddd", "aaa/bbb/ccc", "aaa/bbb", "aaa", "."}},

		{"aaa", []string{"aaa", "."}},
		{"aaa\\bbb", []string{"aaa\\bbb", "aaa", "."}},
		{"aaa\\bbb\\ccc", []string{"aaa\\bbb\\ccc", "aaa\\bbb", "aaa", "."}},
		{"aaa\\bbb\\ccc\\ddd", []string{"aaa\\bbb\\ccc\\ddd", "aaa\\bbb\\ccc", "aaa\\bbb", "aaa", "."}},

		{"..\\aaa", []string{"..\\aaa", ".."}},
		{"..\\aaa\\bbb", []string{"..\\aaa\\bbb", "..\\aaa", ".."}},
		{"..\\aaa\\bbb\\ccc", []string{"..\\aaa\\bbb\\ccc", "..\\aaa\\bbb", "..\\aaa", ".."}},
		{"..\\aaa\\bbb\\ccc\\ddd", []string{"..\\aaa\\bbb\\ccc\\ddd", "..\\aaa\\bbb\\ccc", "..\\aaa\\bbb", "..\\aaa", ".."}},

		{".\\aaa", []string{".\\aaa", "."}},
		{".\\aaa\\bbb", []string{".\\aaa\\bbb", ".\\aaa", "."}},
		{".\\aaa\\bbb\\ccc", []string{".\\aaa\\bbb\\ccc", ".\\aaa\\bbb", ".\\aaa", "."}},
		{".\\aaa\\bbb\\ccc\\ddd", []string{".\\aaa\\bbb\\ccc\\ddd", ".\\aaa\\bbb\\ccc", ".\\aaa\\bbb", ".\\aaa", "."}},
	}

	if filepath.IsAbs("c:\\aaa") {
		testDataList = append(testDataList, []testData{
			{"c:\\aaa", []string{"c:\\aaa", "c:\\"}},
			{"c:\\aaa\\bbb", []string{"c:\\aaa\\bbb", "c:\\aaa", "c:\\"}},
			{"c:\\aaa\\bbb\\ccc", []string{"c:\\aaa\\bbb\\ccc", "c:\\aaa\\bbb", "c:\\aaa", "c:\\"}},
			{"c:\\aaa\\bbb\\ccc\\ddd", []string{"c:\\aaa\\bbb\\ccc\\ddd", "c:\\aaa\\bbb\\ccc", "c:\\aaa\\bbb", "c:\\aaa", "c:\\"}},
		}...)
	}

	for _, rawData := range testDataList {
		actual := parsePathPattern(rawData.arg)

		if !reflect.DeepEqual(actual, rawData.expected) {
			t.Fatalf("param: %s, actual:%s, expected:%s",
				rawData.arg,
				strings.Join(actual, ","),
				strings.Join(rawData.expected, ","),
			)
		}
	}
}

func TestUpdate(t *testing.T) {
	logger.Level(logger.VERBOSE)

	rb := createTempFile(t, "*.rb", `puts "Hello from Ruby`)
	py := createTempFile(t, "*.py", `print("Hello from Python")`)

	if rb == "" || py == "" {
		t.Fatal("Temp files error")
	}

	patterns := []string{filepath.Dir(rb) + "/*.rb", filepath.Dir(rb) + "/*.py"}

	notify, err := New(patterns, 100)
	if err != nil {
		t.Fatal()
	}
	closeOnCleanup(t, notify)

	notify.PendingPeriod(10)

	count := countEvents(notify, nil)

	for range 50 {
		touch(py)
		touch(rb)
		if count.Load() >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c := count.Load(); c < 2 {
		t.Fatalf("count:%d", c)
	}

	notify.Close()
	notify.Close()
}

func TestCreateAndMove(t *testing.T) {
	logger.Level(logger.VERBOSE)

	tmpDir := createTempDir(t)

	if tmpDir == "" {
		t.Fatal("Temp files error")
	}

	notify, err := New([]string{tmpDir}, 100)
	if err != nil {
		t.Fatal()
	}
	closeOnCleanup(t, notify)

	notify.PendingPeriod(10)

	count := countEvents(notify, nil)

	for range 50 {
		rb := createTempFileWithDir(t, tmpDir, "*.tmp", `puts "Hello from Ruby`)
		rename(t, rb, rb+".rb")
		py := createTempFileWithDir(t, tmpDir, "*.tmp", `print("Hello from Python")`)
		rename(t, py, py+".py")

		if count.Load() >= 4 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if c := count.Load(); c < 4 {
		t.Fatalf("count:%d", c)
	}

	notify.Close()
	notify.Close()
}

func TestDelete(t *testing.T) {
	logger.Level(logger.VERBOSE)

	rb1 := createTempFile(t, "*.rb", `puts "Hello from Ruby`)
	rb2 := createTempFile(t, "*.rb", `puts "Hello from Ruby`)
	py1 := createTempFile(t, "*.py", `print("Hello from Python")`)
	py2 := createTempFile(t, "*.py", `print("Hello from Python")`)

	if rb1 == "" || rb2 == "" || py1 == "" || py2 == "" {
		t.Fatal("Temp files error")
	}

	patterns := []string{
		filepath.Dir(rb1) + "/*.rb",
		filepath.Dir(rb2) + "/*.rb",
		filepath.Dir(py1) + "/*.py",
		filepath.Dir(py2) + "/*.py",
	}

	notify, err := New(patterns, 100)
	if err != nil {
		t.Fatal()
	}
	closeOnCleanup(t, notify)

	notify.PendingPeriod(10)

	// The parent directories (e.g. /tmp) are watched as well, so files created there
	// by tests of other packages running in parallel also produce events.
	// Count only the events for the files of this test.
	ownDirs := []string{filepath.Dir(rb1), filepath.Dir(rb2), filepath.Dir(py1), filepath.Dir(py2)}
	isOwnFile := func(name string) bool {
		for _, dir := range ownDirs {
			if filepath.Dir(name) == dir {
				return true
			}
		}
		return false
	}

	count := countEvents(notify, isOwnFile)

	remove(t, rb1)
	remove(t, rb2)
	remove(t, py1)
	remove(t, py2)

	time.Sleep(20 * time.Millisecond)

	if c := count.Load(); c != 0 {
		t.Fatalf("count:%d", c)
	}

	notify.Close()
	notify.Close()
}

// createTempDir returns a new directory, which is removed when the test ends.
func createTempDir(t *testing.T) string {
	return t.TempDir()
}

// createTempFile creates a file in a new directory, which is removed when the test ends.
func createTempFile(t *testing.T, pattern string, content string) string {
	return createTempFileWithDir(t, createTempDir(t), pattern, content)
}

func createTempFileWithDir(t *testing.T, dirpath string, pattern string, content string) string {
	t.Helper()
	file, err := os.CreateTemp(dirpath, pattern)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

func mkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, os.ModePerm); err != nil {
		t.Fatal(err)
	}
}

func rename(t *testing.T, from string, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func touch(fileName string) {
	file, err := os.OpenFile(fileName, os.O_RDWR|os.O_APPEND, 0666)
	if err != nil {
		return
	}
	// touch may race with the test's cleanup: a failure only means no event
	_, _ = file.WriteString(" ")
	_ = file.Close()
}

func TestShouldExecute(t *testing.T) {
	// create a temporary file to test with
	tmpFile := createTempFile(t, "test-*.txt", "content")
	if tmpFile == "" {
		t.Fatal("failed to create temp file")
	}

	// Create a dummy Notify instance with minimal fields for testing
	n := &Notify{
		times:                   make(map[string]int64),
		regardRenameAsModPeriod: 1000, // in ms
		detectCreate:            true,
	}
	n.PendingPeriod(10) // in ms

	// Test 1: Valid Write event.
	// Set lastExecutionTime to 0 so the elapsed time (file mod time - 0) is large.
	n.times[tmpFile] = 0
	eventWrite := fsnotify.Event{Name: tmpFile, Op: fsnotify.Write}
	if !n.shouldExecute(tmpFile, eventWrite) {
		t.Fatalf("shouldExecute returned false for a valid Write event")
	}

	// Test 2: Too frequent Write event.
	// Set lastExecutionTime to current time and update file mod time to now.
	now := time.Now().UnixNano()
	n.times[tmpFile] = now
	_, err := os.Stat(tmpFile)
	if err != nil {
		t.Fatal(err)
	}
	currentTime := time.Unix(0, now)
	err = os.Chtimes(tmpFile, currentTime, currentTime)
	if err != nil {
		t.Fatal(err)
	}
	if n.shouldExecute(tmpFile, eventWrite) {
		t.Fatalf("shouldExecute returned true for a too frequent Write event")
	}

	// Test 3: Valid Create event.
	n.times[tmpFile] = 0
	eventCreate := fsnotify.Event{Name: tmpFile, Op: fsnotify.Create}
	if !n.shouldExecute(tmpFile, eventCreate) {
		t.Fatalf("shouldExecute returned false for a valid Create event")
	}

	// Test 4: Valid Rename event.
	// For Rename, the elapsed time is measured as (now - file mod time).
	// Set file mod time to current time so that elapsed is small.
	now = time.Now().UnixNano()
	n.times[tmpFile] = 0
	currentTime = time.Unix(0, now)
	err = os.Chtimes(tmpFile, currentTime, currentTime)
	if err != nil {
		t.Fatal(err)
	}
	eventRename := fsnotify.Event{Name: tmpFile, Op: fsnotify.Rename}
	if !n.shouldExecute(tmpFile, eventRename) {
		t.Fatalf("shouldExecute returned false for a valid Rename event")
	}

	// Test 5: Too old Rename event.
	// Set the file modification time in the past such that
	// (current time - modifiedTime) > regardRenameAsModPeriod*1e6.
	pastTime := time.Now().UnixNano() - (n.regardRenameAsModPeriod*1000000 + 1)
	past := time.Unix(0, pastTime)
	err = os.Chtimes(tmpFile, past, past)
	if err != nil {
		t.Fatal(err)
	}
	if n.shouldExecute(tmpFile, eventRename) {
		t.Fatalf("shouldExecute returned true for a too old Rename event")
	}

	// Test 6: Non-existent file should be skipped.
	nonExistent := tmpFile + "_nonexistent"
	eventNonExistent := fsnotify.Event{Name: nonExistent, Op: fsnotify.Write}
	if n.shouldExecute(nonExistent, eventNonExistent) {
		t.Fatalf("shouldExecute returned true for a non-existent file")
	}

	// Test 7: File with unsupported characters.
	invalidName := tmpFile + `"`
	eventInvalidChar := fsnotify.Event{Name: invalidName, Op: fsnotify.Write}
	if n.shouldExecute(invalidName, eventInvalidChar) {
		t.Fatalf("shouldExecute returned true for a file with unsupported characters")
	}
}

// A watcher error must not stop event delivery, even when nobody reads Errors.
func TestWatcherErrorDoesNotStopEvents(t *testing.T) {
	f := newFakeWatcher(50)
	n, dir := newFakeNotify(t, f, "*.py")
	py := filepath.Join(dir, "a.py")

	captureStderr(t, func() {
		// More errors than Errors can hold: forwarding them must never block.
		for i := range errorBufferSize + 2 {
			f.emitError(fmt.Errorf("error %d", i+1))
		}
		f.emit(fsnotify.Event{Name: py, Op: fsnotify.Write})
		receiveEvent(t, n, py)
	})
}

// Watcher errors must reach a reader of Errors in order, even when the reader is not waiting at that moment.
func TestWatcherErrorIsForwarded(t *testing.T) {
	f := newFakeWatcher(50)
	n, _ := newFakeNotify(t, f, "*.py")

	captureStderr(t, func() {
		for i := 1; i <= 3; i++ {
			f.emitError(fmt.Errorf("error %d", i))
		}
		for i := 1; i <= 3; i++ {
			want := fmt.Sprintf("error %d", i)
			select {
			case err := <-n.Errors:
				if err.Error() != want {
					t.Fatalf("got %q, want %q", err, want)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%q was not forwarded to Errors", want)
			}
		}
	})
}

// Close() must stop wait() and return, without reporting the stop as unexpected.
func TestWaitReturnsAfterClose(t *testing.T) {
	f := newFakeWatcher(50)
	n, _ := newFakeNotify(t, f, "*.py")

	stderr := captureStderr(t, func() {
		closeWithin(t, n, 2*time.Second)
	})
	if strings.Contains(stderr, "stopped unexpectedly") {
		t.Errorf("a normal Close() was reported as unexpected: %q", stderr)
	}
	if f.overlapped() {
		t.Error("watcher calls overlapped")
	}
}

// Close() must stop wait() even while wait() is blocked sending an event that nobody reads.
func TestCloseWithUnreadEvent(t *testing.T) {
	f := newFakeWatcher(50)
	n, dir := newFakeNotify(t, f, "*.py")

	captureStderr(t, func() {
		f.emit(fsnotify.Event{Name: filepath.Join(dir, "a.py"), Op: fsnotify.Write})
		waitUntilBlocked(t, f)
		closeWithin(t, n, 2*time.Second)
	})
}

// Adding a watch for a new directory must not wait for someone to read Events. On Windows, fsnotify
// answers Add only after it has sent the events before it, and its event buffer holds 50.
func TestAddWhileEventsPileUp(t *testing.T) {
	f := newFakeWatcher(2)
	n, dir := newFakeNotify(t, f, filepath.Join("**", "*.py"))
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	// More events than the buffer holds come right after the directory's Create. They are for files
	// that do not exist, so wait() does not deliver them and nobody needs to read n.Events.
	events := []fsnotify.Event{{Name: sub, Op: fsnotify.Create}}
	for i := range 10 {
		events = append(events, fsnotify.Event{Name: filepath.Join(dir, fmt.Sprintf("gone%d.py", i)), Op: fsnotify.Write})
	}
	f.emit(events...)

	waitForAdd(t, f, sub)
	closeWithin(t, n, 2*time.Second)
}

// Starting must not hang when files change while the first watches are being added: nobody can read
// n.Events before New returns. The events must still be delivered afterwards, in order.
func TestStartWhileEventsPileUp(t *testing.T) {
	f := newFakeWatcher(2)
	dir := t.TempDir()
	var files []string
	var events []fsnotify.Event
	for i := range 5 {
		file := filepath.Join(dir, fmt.Sprintf("f%d.py", i))
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
		events = append(events, fsnotify.Event{Name: file, Op: fsnotify.Write})
	}
	f.emit(events...)

	n := startWithin(t, f, []string{dir, t.TempDir()}, findCandidatesDirectories([]string{filepath.Join(dir, "*.py")}))
	for _, want := range files {
		receiveEvent(t, n, want)
	}
}

// Close() while a watch is being added must wait for that Add, never call the watcher at the same
// time, and add no more watches afterwards.
func TestCloseWhileAdding(t *testing.T) {
	f := newFakeWatcher(50)
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	if err := os.MkdirAll(filepath.Join(a, "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	f.addGates[a] = gate
	n := startWithin(t, f, []string{dir}, findCandidatesDirectories([]string{filepath.Join(dir, "**", "*.py")}))

	f.emit(fsnotify.Event{Name: a, Op: fsnotify.Create})
	waitForCall(t, f, "Add "+a)

	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !n.stopped() {
		if time.Now().After(deadline) {
			t.Fatal("Close() did not start stopping")
		}
		time.Sleep(time.Millisecond)
	}
	close(gate)

	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close() did not return")
	}
	if got, want := f.addedDirs(), []string{dir, a}; !reflect.DeepEqual(got, want) {
		t.Errorf("added %v, want %v", got, want)
	}
	if f.overlapped() {
		t.Error("watcher calls overlapped")
	}
}

// An error reported while a watch is being added must still be forwarded, without waiting for the Add.
func TestErrorWhileAdding(t *testing.T) {
	f := newFakeWatcher(50)
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	f.addGates[a] = gate
	defer close(gate)
	n := startWithin(t, f, []string{dir}, findCandidatesDirectories([]string{filepath.Join(dir, "**", "*.py")}))

	captureStderr(t, func() {
		f.emit(fsnotify.Event{Name: a, Op: fsnotify.Create})
		waitForCall(t, f, "Add "+a)
		f.emitError(errors.New("during add"))
		select {
		case err := <-n.Errors:
			if err.Error() != "during add" {
				t.Fatalf("got %q", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("the error was not forwarded while the Add was in progress")
		}
	})
}

// Errors of one kind that come in a burst must be logged once, with the number not shown added to
// the next one. Every error must still be forwarded to Errors.
func TestRepeatedErrorsAreThrottled(t *testing.T) {
	f := newFakeWatcher(50)
	n, _ := newFakeNotify(t, f, "*.py")
	// wait() reads this only after it takes an error, which comes after this write through channels.
	n.errorLogInterval = 300 * time.Millisecond

	emit := func(errs ...error) {
		for _, err := range errs {
			f.emitError(err)
		}
		for _, want := range errs {
			select {
			case got := <-n.Errors:
				if got != want {
					t.Fatalf("forwarded %v, want %v", got, want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("an error was not forwarded")
			}
		}
	}
	stderr := captureStderr(t, func() {
		emit(errors.New("e0"), errors.New("e1"), errors.New("e2"), fsnotify.ErrEventOverflow, fsnotify.ErrEventOverflow)
		time.Sleep(400 * time.Millisecond)
		emit(errors.New("e3"))
	})

	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	var logged []string
	for _, line := range lines {
		if line != "" {
			logged = append(logged, line)
		}
	}
	if len(logged) != 3 {
		t.Fatalf("logged %d lines, want 3: %q", len(logged), stderr)
	}
	if !strings.Contains(logged[0], "e0") {
		t.Errorf("first line: %q", logged[0])
	}
	if !strings.Contains(logged[1], fsnotify.ErrEventOverflow.Error()) || !strings.Contains(logged[1], "missed") {
		t.Errorf("overflow line: %q", logged[1])
	}
	if !strings.Contains(logged[2], "e3") || !strings.Contains(logged[2], "2 similar errors not shown") {
		t.Errorf("last line: %q", logged[2])
	}
}

// Close() must return even when an Add in progress never does.
func TestCloseWhileAddHangs(t *testing.T) {
	f := newFakeWatcher(50)
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	f.addGates[a] = gate
	t.Cleanup(func() { close(gate) })
	n := startWithin(t, f, []string{dir}, findCandidatesDirectories([]string{filepath.Join(dir, "**", "*.py")}))
	n.closeTimeout = 100 * time.Millisecond

	f.emit(fsnotify.Event{Name: a, Op: fsnotify.Create})
	waitForCall(t, f, "Add "+a)
	stderr := captureStderr(t, func() { closeWithin(t, n, 2*time.Second) })
	if stderr != "" {
		t.Errorf("giving up was logged as an error: %q", stderr)
	}
}

// Every directory that cannot be watched at the start must be logged, so that the user knows.
func TestStartLogsEveryFailedDir(t *testing.T) {
	f := newFakeWatcher(50)
	var dirs []string
	for range 3 {
		dir := t.TempDir()
		dirs = append(dirs, dir)
		f.addErrors[dir] = errors.New("cannot watch")
	}
	var n *Notify
	stderr := captureStderr(t, func() { n = startWithin(t, f, dirs, nil) })
	for _, dir := range dirs {
		if !strings.Contains(stderr, dir) {
			t.Errorf("%s was not logged: %q", dir, stderr)
		}
	}
	_ = n
}

// Running out of watches at the start must be logged once with a hint, not once for each directory.
func TestStartThrottlesWatchLimit(t *testing.T) {
	f := newFakeWatcher(50)
	var dirs []string
	for range 3 {
		dir := t.TempDir()
		dirs = append(dirs, dir)
		f.addErrors[dir] = fmt.Errorf("add: %w", syscall.ENOSPC)
	}
	stderr := captureStderr(t, func() { startWithin(t, f, dirs, nil) })
	if c := strings.Count(stderr, "max_user_watches"); c != 1 {
		t.Errorf("logged the hint %d times, want once: %q", c, stderr)
	}
}

// Close() must return even when the watcher's Close never does (fsnotify can lose its close token).
func TestCloseGivesUpOnStuckWatcher(t *testing.T) {
	f := newFakeWatcher(50)
	f.closeGate = make(chan struct{})
	t.Cleanup(func() { close(f.closeGate) })
	n, _ := newFakeNotify(t, f, "*.py")
	n.closeTimeout = 100 * time.Millisecond

	closeWithin(t, n, 2*time.Second)
}

// Close() must return promptly while wait() is adding watches for a new directory tree, and must
// not let wait() use the watcher after it has been closed. This one uses the real fsnotify.
func TestCloseDuringRecursiveWatch(t *testing.T) {
	if testing.Short() {
		t.Skip("creates a large directory tree")
	}
	logger.Level(logger.NORMAL) // no "gazing at" line for each directory

	root := t.TempDir()
	watched := filepath.Join(root, "watched")
	if err := os.Mkdir(watched, 0o755); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(root, "tree")
	for i := range 40 {
		for j := range 40 {
			if err := os.MkdirAll(filepath.Join(tree, fmt.Sprint(i), fmt.Sprint(j)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}

	n, err := New([]string{filepath.Join(watched, "**", "*.py")}, 100)
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, n)

	stderr := captureStderr(t, func() {
		if err := os.Rename(tree, filepath.Join(watched, "tree")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond) // let wait() start adding watches for the 1,600 directories
		closeWithin(t, n, 5*time.Second)
	})
	if c := strings.Count(stderr, fsnotify.ErrClosed.Error()); c > 0 {
		t.Errorf("the watcher was used %d times after it had been closed", c)
	}
}

// Close() must close Events, so that a reader knows that no more events come, and Err() must be nil.
func TestEventsClosedAfterClose(t *testing.T) {
	f := newFakeWatcher(50)
	n, _ := newFakeNotify(t, f, "*.py")

	closeWithin(t, n, 2*time.Second)
	select {
	case _, ok := <-n.Events:
		if ok {
			t.Fatal("got an event after Close()")
		}
	case <-time.After(time.Second):
		t.Fatal("Events was not closed")
	}
	if err := n.Err(); err != nil {
		t.Errorf("Err() = %v after Close()", err)
	}
}

// When the watcher stops without Close(), Events must be closed and Err() must say why, instead of
// silently watching nothing.
func TestWatcherStoppedUnexpectedly(t *testing.T) {
	f := newFakeWatcher(50)
	n, _ := newFakeNotify(t, f, "*.py")

	if err := f.Close(); err != nil { // the watcher stops on its own, not through n.Close()
		t.Fatal(err)
	}
	select {
	case _, ok := <-n.Events:
		if ok {
			t.Fatal("got an event")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Events was not closed after the watcher stopped")
	}
	if err := n.Err(); err == nil || !strings.Contains(err.Error(), "stopped unexpectedly") {
		t.Errorf("Err() = %v", err)
	}
}

// A new directory must be watched, with the real fsnotify and without an error log.
func TestWatchNewDir(t *testing.T) {
	dir := t.TempDir()
	n, err := New([]string{filepath.Join(dir, "**", "*.py")}, 100)
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, n)
	n.PendingPeriod(10)

	stderr := captureStderr(t, func() {
		sub := filepath.Join(dir, "sub")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		py := filepath.Join(sub, "a.py")
		deadline := time.After(5 * time.Second)
		for {
			if err := os.WriteFile(py, []byte("#"), 0o644); err != nil {
				t.Fatal(err)
			}
			select {
			case e := <-n.Events:
				if e.Name == py {
					return
				}
			case <-time.After(50 * time.Millisecond):
			case <-deadline:
				t.Fatal("no event came from the new directory")
			}
		}
	})
	if stderr != "" {
		t.Errorf("unexpected error log: %q", stderr)
	}
}

// countEvents counts the events from n for which accept returns true (all of them when accept is nil),
// and the errors, until Events is closed.
func countEvents(n *Notify, accept func(name string) bool) *atomic.Int32 {
	var count atomic.Int32
	go func() {
		for {
			select {
			case e, ok := <-n.Events:
				if !ok {
					return
				}
				if accept != nil && !accept(e.Name) {
					log.Println("ignored:", e.Name)
					continue
				}
				count.Add(1)
			case err := <-n.Errors:
				log.Println("error:", err)
				count.Add(1)
			}
		}
	}()
	return &count
}

// newFakeNotify returns a Notify that watches a new temporary directory with f, for files matching
// pattern in it, and the directory. The directory holds a.py.
func newFakeNotify(t *testing.T, f *fakeWatcher, pattern string) (*Notify, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	candidates := findCandidatesDirectories([]string{filepath.Join(dir, pattern)})
	return startWithin(t, f, []string{dir}, candidates), dir
}

// startWithin calls start and fails the test if it does not return. The Notify is closed when the test ends.
func startWithin(t *testing.T, f *fakeWatcher, watchDirs []string, candidates []string) *Notify {
	t.Helper()
	started := make(chan *Notify, 1)
	go func() { started <- start(f, watchDirs, candidates) }()
	select {
	case n := <-started:
		closeOnCleanup(t, n)
		n.PendingPeriod(10)
		return n
	case <-time.After(3 * time.Second):
		t.Fatal("start did not return")
		return nil
	}
}

// closeOnCleanup closes n when the test ends, without hanging the test run if Close() hangs.
func closeOnCleanup(t *testing.T, n *Notify) {
	t.Cleanup(func() {
		closed := make(chan struct{})
		go func() {
			n.Close()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Error("Close() did not return during cleanup")
		}
	})
}

// closeWithin calls n.Close() and fails the test if it does not return within d,
// or if it returns before wait() has stopped.
func closeWithin(t *testing.T, n *Notify, d time.Duration) {
	t.Helper()
	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(d):
		t.Fatal("Close() did not return")
	}
	select {
	case <-n.done:
	default:
		t.Fatal("Close() returned before wait() had stopped")
	}
}

// waitUntilBlocked returns once wait() has stopped taking from the watcher, that is, once it is blocked
// somewhere outside its select. The watcher's Errors is unbuffered, so an error sent to it directly
// is taken only while wait() is in its select.
func waitUntilBlocked(t *testing.T, f *fakeWatcher) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f.errors <- errors.New("probe"): // still in its select: try again
		case <-time.After(200 * time.Millisecond):
			return
		case <-deadline:
			t.Fatal("wait() never blocked")
		}
	}
}

// waitForAdd waits until f has added a watch for dir.
func waitForAdd(t *testing.T, f *fakeWatcher, dir string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if slices.Contains(f.addedDirs(), dir) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no watch was added for %s (added: %v)", dir, f.addedDirs())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitForCall waits until a call to f has started, such as "Add <dir>".
func waitForCall(t *testing.T, f *fakeWatcher, call string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case c := <-f.entered:
			if c == call {
				return
			}
		case <-deadline:
			t.Fatalf("%q was never called", call)
		}
	}
}

// receiveEvent waits for the next event, which must be for path.
func receiveEvent(t *testing.T, n *Notify, path string) {
	t.Helper()
	select {
	case e := <-n.Events:
		if e.Name != filepath.Clean(path) {
			t.Fatalf("got an event for %s, want %s", e.Name, path)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("no event was delivered for %s", path)
	}
}

// captureStderr runs f and returns the error logs written meanwhile.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	var stderr bytes.Buffer
	restore := logger.Redirect(nil, &stderr)
	func() {
		defer restore()
		f()
	}()
	return stderr.String() // logs are written under the logger's lock, which restore() has taken since
}
