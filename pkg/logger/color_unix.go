//go:build !windows

/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package logger

import "os"

// enableColor reports whether f is a terminal. Terminals are character devices; so is
// /dev/null, which gets color codes it throws away.
func enableColor(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
