/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gazer

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`go run "{{file}}"`, []string{"go", "run", "{{file}}"}},
		{"  spaced \t out\n", []string{"spaced", "out"}},
		{`a '' c`, []string{"a", "", "c"}},
		{`a "" c`, []string{"a", "", "c"}},
		{`'A B C' c`, []string{"A B C", "c"}},
		{`'A "B' c`, []string{`A "B`, "c"}},
		{`"A 'B" c`, []string{`A 'B`, "c"}},
		{`a"b c"d`, []string{"ab cd"}},
		{`echo $HOME`, []string{"echo", "$HOME"}},
		{"echo `date`", []string{"echo", "`date`"}},
		{`echo (a) #x {y}`, []string{"echo", "(a)", "#x", "{y}"}},
		{`echo "a;b|c&d<e>f" 'g;h'`, []string{"echo", "a;b|c&d<e>f", "g;h"}},
		{`foo=bar cmd`, []string{"foo=bar", "cmd"}},
		{`'C:\a b\c'`, []string{`C:\a b\c`}},
		{`python "日本語 ファイル.py" ü`, []string{"python", "日本語 ファイル.py", "ü"}},
		{`echo 'ε"λ' 表`, []string{"echo", `ε"λ`, "表"}},
		{"a b\r\n", []string{"a", "b"}},
		{"a\r\nb", []string{"a", "b"}},
	}
	for _, c := range cases {
		for _, backslashEscapes := range []bool{true, false} {
			got, err := splitCommandLine(c.in, backslashEscapes)
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("splitCommandLine(%q, %v) = %q, %v; want %q", c.in, backslashEscapes, got, err, c.want)
			}
		}
	}
}

// With backslash escapes (Unix), backslashes work as in sh: outside quotes they take the next
// character as it is; inside double quotes only before $ ` " \ and a line break.
func TestSplitCommandLineBackslashEscapes(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`a\ b c`, []string{"a b", "c"}},
		{`a\\b`, []string{`a\b`}},
		{`\'a\"`, []string{`'a"`}},
		{`echo \; \&\& \|`, []string{"echo", ";", "&&", "|"}},
		{"a\\\nb", []string{"ab"}},
		{`"a\"b" c`, []string{`a"b`, "c"}},
		{`"a\b"`, []string{`a\b`}},
		{`"a\\b"`, []string{`a\b`}},
		{`"\$x \` + "`" + `"`, []string{"$x `"}},
		{"\"a\\\nb\"", []string{"ab"}},
		{`'a\b' c`, []string{`a\b`, "c"}},
	}
	for _, c := range cases {
		got, err := splitCommandLine(c.in, true)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("splitCommandLine(%q, true) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

// Without backslash escapes (Windows), a backslash is an ordinary character, so paths keep theirs.
func TestSplitCommandLineLiteralBackslashes(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`type C:\foo\bar.txt`, []string{"type", `C:\foo\bar.txt`}},
		{`"C:\Program Files\x.exe" y`, []string{`C:\Program Files\x.exe`, "y"}},
		{`"C:\dir\" x`, []string{`C:\dir\`, "x"}},
		{`a\ b`, []string{`a\`, "b"}},
		{`\\server\share`, []string{`\\server\share`}},
		{`a\`, []string{`a\`}},
	}
	for _, c := range cases {
		got, err := splitCommandLine(c.in, false)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("splitCommandLine(%q, false) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestSplitCommandLineErrors(t *testing.T) {
	cases := []struct {
		in               string
		backslashEscapes bool
		wantInError      string
	}{
		{"", true, "empty"},
		{" \t\n", false, "empty"},
		{`"unclosed`, true, "quote"},
		{`'unclosed`, false, "quote"},
		{`a "b' c`, true, "quote"},
		{`a\`, true, "backslash"},
		{`make build && make test`, true, "&"},
		{`make build && make test`, false, "&"},
		{`echo a | wc`, true, "|"},
		{`echo a > out.txt`, false, ">"},
		{`sort < in.txt`, true, "<"},
		{`echo a; echo b`, true, ";"},
		{`go test 2>&1`, false, ">"},
	}
	for _, c := range cases {
		got, err := splitCommandLine(c.in, c.backslashEscapes)
		if err == nil {
			t.Errorf("splitCommandLine(%q, %v) = %q, want an error", c.in, c.backslashEscapes, got)
			continue
		}
		if !strings.Contains(err.Error(), c.wantInError) {
			t.Errorf("splitCommandLine(%q, %v): error %q does not mention %q", c.in, c.backslashEscapes, err, c.wantInError)
		}
	}
}
