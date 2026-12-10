package main

import (
	"io"
	"os"
	"testing"
)

// mustChmod sets a mode, failing the test if it cannot.
func mustChmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// restoreMode sets a mode when the test ends, so t.TempDir can be removed.
func restoreMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	t.Cleanup(func() {
		if err := os.Chmod(path, mode); err != nil {
			t.Error(err)
		}
	})
}

// mustMkdir makes a directory, failing the test if it cannot.
func mustMkdir(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(path, mode); err != nil {
		t.Fatal(err)
	}
}

// mustWriteFile writes a file, failing the test if it cannot.
func mustWriteFile(t *testing.T, path string, b []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, b, mode); err != nil {
		t.Fatal(err)
	}
}

// mustWrite writes s to w, failing the test if it cannot. Call it from the
// test goroutine only.
func mustWrite(t *testing.T, w io.Writer, s string) {
	t.Helper()
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatal(err)
	}
}
