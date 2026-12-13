/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package logger

import "os"

// SGR color codes (ECMA-48).
const (
	red       = "31"
	cyan      = "36"
	hiMagenta = "95"
	hiCyan    = "96"
)

// colorSupported reports whether f shows color codes as colors, and turns them on where the
// terminal needs it (Windows).
func colorSupported(f *os.File) bool {
	return !colorDisabledByEnv() && enableColor(f)
}

// colorDisabledByEnv reports whether the environment asks for no colors: NO_COLOR
// (https://no-color.org/) or a terminal that cannot show them.
func colorDisabledByEnv() bool {
	return os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb"
}
