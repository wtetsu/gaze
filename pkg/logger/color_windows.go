/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package logger

import (
	"os"
	"regexp"
	"unsafe"

	"golang.org/x/sys/windows"
)

// enableColor reports whether f is a console, and turns on its handling of color codes
// (virtual terminal processing). The terminal of Cygwin and MSYS2 (mintty, used by Git Bash)
// is a pipe with a known name, and handles color codes itself.
func enableColor(f *os.File) bool {
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return isCygwinTerminal(h)
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	return windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}

var cygwinTerminalName = regexp.MustCompile(`^\\(cygwin|msys)-[0-9a-f]{16}-pty[0-9]+-(from|to)-master$`)

func isCygwinTerminal(h windows.Handle) bool {
	if t, err := windows.GetFileType(h); err != nil || t != windows.FILE_TYPE_PIPE {
		return false
	}
	// FILE_NAME_INFO: the length of the name in bytes (a DWORD), then the name in UTF-16.
	buf := make([]uint16, 2+windows.MAX_PATH)
	err := windows.GetFileInformationByHandleEx(h, windows.FileNameInfo, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*2))
	if err != nil {
		return false
	}
	n := int(uint32(buf[0])|uint32(buf[1])<<16) / 2
	if n > len(buf)-2 {
		return false
	}
	return cygwinTerminalName.MatchString(windows.UTF16ToString(buf[2 : 2+n]))
}
