package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUsableStdioReplacesInvalidHandles(t *testing.T) {
	closed, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close() // like a GUI process's invalid standard handle

	stdout, stderr, replaced := usableStdio(nil, closed)
	if !replaced || stdout == nil || stderr == nil || stdout == closed {
		t.Fatalf("invalid handles kept: stdout=%v stderr=%v replaced=%v", stdout, stderr, replaced)
	}
	if _, err := stderr.WriteString("progress\n"); err != nil {
		t.Fatalf("replacement stderr is not writable: %v", err)
	}

	valid, err := os.Create(filepath.Join(t.TempDir(), "valid"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = valid.Close() }()
	if out, errOut, replaced := usableStdio(valid, valid); replaced || out != valid || errOut != valid {
		t.Fatal("a usable console was replaced")
	}
}
