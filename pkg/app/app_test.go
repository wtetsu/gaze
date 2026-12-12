/**
* Gaze (https://github.com/wtetsu/gaze/)
* Copyright 2020-present wtetsu
* Licensed under MIT
 */

package app

import (
	"os"
	"reflect"
	"testing"
	"time"
)

func TestCreateCommandConfig(t *testing.T) {
	commandConfigs, err := createCommandConfig("", "")
	if err != nil {
		t.Fatal(err)
	}
	if commandConfigs == nil || len(commandConfigs.Commands) == 0 {
		t.Fatal()
	}
}

func TestCreateCommandConfigWithUserCommand(t *testing.T) {
	commandConfigs, err := createCommandConfig("ls", "")
	if err != nil {
		t.Fatal(err)
	}
	if commandConfigs == nil || len(commandConfigs.Commands) != 1 {
		t.Fatal()
	}
}

func TestCreateCommandConfigWithFile(t *testing.T) {

	commandConfigs, err := createCommandConfig("", "no.yml")
	if commandConfigs != nil || err == nil {
		t.Fatal(err)
	}

	ymlFile := createTempFile(t, "*.yml", yaml())

	commandConfigs, err = createCommandConfig("", ymlFile)
	if commandConfigs == nil || err != nil {
		t.Fatal(err)
	}
	if len(commandConfigs.Commands) != 0 {
		t.Fatal()
	}
}

func TestEndTopEnd(t *testing.T) {
	rb := createTempFile(t, "*.rb", `puts "Hello from Ruby`)
	py := createTempFile(t, "*.py", `print("Hello from Python")`)

	watchFiles := []string{rb, py}
	userCommand := ""
	file := ""
	appOptions := NewAppOptions(0, false, 100)

	// Start returns at once, as the timeout 0 is invalid. Wait for it: it watches the directories
	// that t.TempDir removes when the test ends.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Start(watchFiles, userCommand, file, appOptions)
	}()

	time.Sleep(100 * time.Millisecond)
	touch(rb)
	time.Sleep(100 * time.Millisecond)
	touch(py)
	time.Sleep(300 * time.Millisecond)
	<-done
}

func TestEndTopEndError(t *testing.T) {
	rb := createTempFile(t, "*.rb", `puts "Hello from Ruby`)
	py := createTempFile(t, "*.py", `print("Hello from Python")`)

	watchFiles := []string{rb, py}
	userCommand := ""
	file := "--invalid--"
	appOptions := NewAppOptions(0, false, 100)

	err := Start(watchFiles, userCommand, file, appOptions)
	if err == nil {
		t.Fatal()
	}
}

func TestParseArgs(t *testing.T) {
	usage := func() {}
	if !ParseArgs([]string{"", "-h"}, usage).Help() {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "-r"}, usage).Restart() {
		t.Fatal()
	}
	if ParseArgs([]string{"", "-c", "echo"}, usage).UserCommand() != "echo" {
		t.Fatal()
	}
	if ParseArgs([]string{"", "-t", "999"}, usage).Timeout() != 999 {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "-y"}, usage).Yaml() {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "-q"}, usage).Quiet() {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "-v"}, usage).Verbose() {
		t.Fatal()
	}
	if ParseArgs([]string{"", "-f", "abc.yml"}, usage).File() != "abc.yml" {
		t.Fatal()
	}
	if ParseArgs([]string{"", "-c", "1"}, usage).Color() != 1 {
		t.Fatal()
	}
	if ParseArgs([]string{"", "-w", "9999"}, usage).MaxWatchDirs() != 9999 {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "--debug"}, usage).Debug() {
		t.Fatal()
	}
	if !ParseArgs([]string{"", "--version"}, usage).Version() {
		t.Fatal()
	}
	if !reflect.DeepEqual(ParseArgs([]string{"", "a.txt", "b.txt", "c.txt"}, usage).Targets(), []string{"a.txt", "b.txt", "c.txt"}) {
		t.Fatal()
	}
	if !reflect.DeepEqual(ParseArgs([]string{"", "-v", "a.txt", "b.txt", "c.txt"}, usage).Targets(), []string{"a.txt", "b.txt", "c.txt"}) {
		t.Fatal()
	}
	if !reflect.DeepEqual(ParseArgs([]string{"", "a.txt", "b.txt", "c.txt", "-v"}, usage).Targets(), []string{"a.txt", "b.txt", "c.txt"}) {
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
	return file.Name()
}

func touch(fileName string) {
	file, err := os.OpenFile(fileName, os.O_RDWR|os.O_APPEND, 0666)
	if err != nil {
		return
	}
	// touch may race with the test's cleanup: a failure only means no event
	_, _ = file.WriteString("")
	_ = file.Close()
}

func yaml() string {
	return `#
commands:
- ext: .py
  run: python "{{file}}"
- ext: .rb
  run: ruby "{{file}}"
- ext: .js
  run: node "{{file}}"
`
}
