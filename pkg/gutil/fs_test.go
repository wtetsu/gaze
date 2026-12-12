/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package gutil

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestFind(t *testing.T) {
	files, _ := Find("./*.go")

	if len(files) == 0 {
		t.Fatal()
	}
}

func TestGlob(t *testing.T) {

	if GlobMatch("*.py", "a.rb") {
		t.Fatal()
	}
	if !GlobMatch("*.rb", "a.rb") {
		t.Fatal()
	}
	if !GlobMatch(".", "a.rb") {
		t.Fatal()
	}
	if !GlobMatch("/**/*.rb", "/full/path/a.rb") {
		t.Fatal()
	}

	if !GlobMatch("xx9", "xx9") {
		t.Fatal()
	}
	if !GlobMatch("xx9", "xx9/a.rb") {
		t.Fatal()
	}

	if !GlobMatch("xx?yy", "xx9yy") {
		t.Fatal()
	}
	if !GlobMatch("xx?yy", "xx9yy/a.rb") {
		t.Fatal()
	}
	if GlobMatch("xx?yy", "xx99yy") {
		t.Fatal()
	}
	if GlobMatch("xx?yy", "xx99yy/a.rb") {
		t.Fatal()
	}

	if !GlobMatch("xx*yy", "xx9yy") {
		t.Fatal()
	}
	if !GlobMatch("xx*yy", "xx9yy/a.rb") {
		t.Fatal()
	}
	if !GlobMatch("xx*yy", "xx99yy") {
		t.Fatal()
	}
	if !GlobMatch("xx*yy", "xx99yy/a.rb") {
		t.Fatal()
	}
}

// GlobMatch matches a file when the pattern matches the file or its directory.
func TestGlobMatchPatterns(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"**/*.go", "a.go", true},
		{"**/*.go", "src/sub/a.go", true},
		{"**/*.go", "src/sub/a.py", false},
		{"src/**/*.js", "src/a.js", true},
		{"src/**/*.js", "src/sub/deep/a.js", true},
		{"src/**/*.js", "lib/a.js", false},
		{"src/**", "src/sub/a.js", true},
		{"src/*", "src/a.js", true},
		{"src/*", "src/sub/a.js", true}, // its directory, src/sub, matches
		{"*.go", "src/a.go", false},     // * does not cross /
		{"{src,lib}/*.go", "lib/a.go", true},
		{"{src,lib}/*.go", "cmd/a.go", false},
		{"*.{go,py}", "a.py", true},
		{"[ab].go", "b.go", true},
		{"[ab].go", "c.go", false},
		{"*.[gp]?", "a.go", true},
		{"a b/*.go", "a b/c.go", true},
		{"C:/src/**/*.go", "C:/src/gaze/a.go", true},
		{".", "a.go", true},
		{"src", "src/a.go", true},
		{"[", "[", false}, // a broken pattern matches nothing
		{"src/[", "src/a.go", false},
	}
	for _, tt := range tests {
		if got := GlobMatch(tt.pattern, tt.path); got != tt.want {
			t.Errorf("GlobMatch(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

// Windows paths and patterns may use backslashes.
func TestGlobMatchBackslashes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslashes are not separators outside Windows")
	}
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{`src\**\*.js`, `src\sub\a.js`, true},
		{`src/**/*.js`, `src\sub\a.js`, true},
		{`src\*.js`, `src/a.js`, true},
		{`C:\src\**\*.go`, `C:\src\gaze\a.go`, true},
		{`src\*.js`, `lib\a.js`, false},
	}
	for _, tt := range tests {
		if got := GlobMatch(tt.pattern, tt.path); got != tt.want {
			t.Errorf("GlobMatch(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

// Find returns the files that match the pattern and the directories they are in.
func TestFindPatterns(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, f := range []string{"a.go", "b.py", ".hidden.go", "src/main.go", "src/x.js", "src/sub/y.js", "src/sub/deep/z.js",
		"lib/a.go", "a b/c.go"} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("empty", 0o755); err != nil {
		t.Fatal(err)
	}

	j := filepath.Join
	tests := []struct {
		pattern string
		files   []string
		dirs    []string
	}{
		{"*.go", []string{".hidden.go", "a.go"}, []string{"."}},
		{"./*.go", []string{".hidden.go", "a.go"}, []string{"."}},
		{"**/*.js", []string{j("src", "sub", "deep", "z.js"), j("src", "sub", "y.js"), j("src", "x.js")},
			[]string{"src", j("src", "sub"), j("src", "sub", "deep")}},
		{"src/**/*.js", []string{j("src", "sub", "deep", "z.js"), j("src", "sub", "y.js"), j("src", "x.js")},
			[]string{"src", j("src", "sub"), j("src", "sub", "deep")}},
		{"{src,lib}/*.go", []string{j("lib", "a.go"), j("src", "main.go")}, []string{"lib", "src"}},
		{"a b/*.go", []string{j("a b", "c.go")}, []string{"a b"}},
		{"src", nil, []string{"src"}},
		{"empty", nil, []string{"empty"}},
		{"a.go", []string{"a.go"}, []string{"."}},
		{"nothing/*.go", nil, nil},
		{"[", nil, nil},
	}
	for _, tt := range tests {
		files, dirs := Find(tt.pattern)
		if !sameSet(files, tt.files) || !sameSet(dirs, tt.dirs) {
			t.Errorf("Find(%q) = %q, %q, want %q, %q", tt.pattern, files, dirs, tt.files, tt.dirs)
		}
	}
}

func sameSet(got []string, want []string) bool {
	g := slices.Clone(got)
	w := slices.Clone(want)
	for i := range g {
		g[i] = filepath.Clean(g[i])
	}
	slices.Sort(g)
	slices.Sort(w)
	return slices.Equal(g, w)
}

func TestIs(t *testing.T) {
	if !IsFile("fs.go") {
		t.Fatal()
	}
	if IsFile("__fs.go") {
		t.Fatal()
	}
	if !IsDir(".") || !IsDir("..") {
		t.Fatal()
	}
	if IsDir("fs.go") {
		t.Fatal()
	}
	if IsDir("__fs.go") {
		t.Fatal()
	}
}

func TestGlobFuncWithError(t *testing.T) {
	// Define a custom glob function that returns an error.
	errorGlob := func(pattern string) ([]string, error) {
		return nil, fmt.Errorf("dummy error")
	}
	files, dirs := find("dummy", errorGlob)
	if len(files) != 0 || len(dirs) != 0 {
		t.Fatal("expected empty lists when glob function returns an error")
	}
}

func TestGlobFuncWithCustomSuccess(t *testing.T) {
	// Create a temporary file so that os.Stat can return valid info.
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.txt")
	f, err := os.Create(filePath)
	if err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// Define a custom glob function that returns our test file.
	customGlob := func(pattern string) ([]string, error) {
		return []string{filePath}, nil
	}

	files, dirs := find(filePath, customGlob)

	// Check that the file is listed.
	if len(files) == 0 {
		t.Fatal("expected test file in files list")
	}
	found := slices.Contains(files, filePath)
	if !found {
		t.Fatal("test file not found in files list")
	}

	// Check that the file's directory is included in the directory list.
	dirFound := false
	fileDir := filepath.Dir(filePath)
	for _, d := range dirs {
		if filepath.Clean(d) == filepath.Clean(fileDir) {
			dirFound = true
			break
		}
	}
	if !dirFound {
		t.Fatal("directory of test file not found in dirs list")
	}
}
func TestDoFileDir(t *testing.T) {
	// Create a temporary directory for testing.
	tmpDir := t.TempDir()

	// Create a temporary file inside tmpDir.
	filePath := filepath.Join(tmpDir, "test.txt")
	f, err := os.Create(filePath)
	if err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// Create a temporary subdirectory inside tmpDir.
	subDir := filepath.Join(tmpDir, "subdir")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatalf("failed to create test directory: %v", err)
	}

	// Build the entries list including:
	// - A file entry (twice to test uniqueness)
	// - A directory entry
	// - A non-existent file entry (which should be ignored)
	entries := []string{
		filePath,
		subDir,
		filePath,
		filepath.Join(tmpDir, "nonexistent"),
	}

	files, dirs := doFileDir(entries)

	// Verify that the file list contains exactly one element: filePath.
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	if files[0] != filePath {
		t.Fatalf("expected file path %s, got %s", filePath, files[0])
	}

	// The expected directories are:
	// - tmpDir (the parent of filePath)
	// - subDir (from the directory entry)
	expectedDirs := map[string]struct{}{
		filepath.Clean(tmpDir): {},
		filepath.Clean(subDir): {},
	}

	// Check that each expected directory is present in the results.
	for _, d := range dirs {
		cleaned := filepath.Clean(d)
		delete(expectedDirs, cleaned)
	}

	if len(expectedDirs) != 0 {
		t.Fatal("not all expected directories were found in the results")
	}
}
