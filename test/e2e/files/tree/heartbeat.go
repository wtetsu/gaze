package main

import (
	"fmt"
	"os"
	"time"
)

// Appends its own pid to heartbeat.log periodically so that tests can tell
// which processes are still alive.
func main() {
	pid := os.Getpid()
	appendLine("pids.log", pid)

	// Exit by itself eventually so that a failed test does not leave it behind forever
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		appendLine("heartbeat.log", pid)
		time.Sleep(100 * time.Millisecond)
	}
}

func appendLine(fileName string, pid int) {
	f, err := os.OpenFile(fileName, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, pid)
}
