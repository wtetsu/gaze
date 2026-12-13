/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"errors"
	"fmt"
	"strings"
)

// splitCommandLine splits a command line into the command and its arguments, the way sh splits
// one simple command, without expanding anything ($, `, globs and ~ stay as they are):
//   - Unquoted spaces, tabs and line breaks separate the words.
//   - 'single quotes' keep everything inside as it is.
//   - "double quotes" do too, except for backslashes (below).
//   - Quoted and unquoted parts next to each other make one word, and a pair of quotes with nothing inside an empty word.
//
// With backslashEscapes (Unix), a backslash outside quotes takes the next character as it is, and
// inside double quotes it does so only before $ ` " \ and a line break; a backslash before a line
// break removes both. Without it (Windows), a backslash is an ordinary character, so paths such as
// C:\dir\ keep theirs.
//
// Gaze runs the command without a shell, so the unquoted ; & | < > of shell syntax are errors rather
// than arguments.
func splitCommandLine(s string, backslashEscapes bool) ([]string, error) {
	var args []string
	var word strings.Builder
	inWord := false
	// Every special character is ASCII, so going byte by byte keeps other UTF-8 text whole.
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if inWord {
				args = append(args, word.String())
				word.Reset()
				inWord = false
			}
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New(`unclosed quote (')`)
			}
			word.WriteString(s[i+1 : i+1+end])
			i += end + 1
			inWord = true
		case c == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && backslashEscapes && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
				}
				word.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New(`unclosed quote (")`)
			}
			inWord = true
		case c == '\\' && backslashEscapes:
			if i+1 >= len(s) {
				return nil, errors.New("the command line ends with a backslash")
			}
			i++
			if s[i] != '\n' {
				word.WriteByte(s[i])
				inWord = true
			}
		case strings.IndexByte(";&|<>", c) >= 0:
			return nil, fmt.Errorf("%q is shell syntax, but gaze runs commands without a shell: quote it to pass it as it is, or run a shell (sh -c '...')", c)
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		args = append(args, word.String())
	}
	if len(args) == 0 {
		return nil, errors.New("the command line is empty")
	}
	return args, nil
}
