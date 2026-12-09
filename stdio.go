package main

import (
	"os"

	croclog "github.com/schollz/croc/v11/src/logger"
)

// ensureUsableStdio points stdout and stderr at the null device when the
// process has no usable console. A Windows GUI build (-H windowsgui) starts
// with invalid standard handles, and croc writes terminal output there: its
// hash progress bar for files of 200 MB or more shares an io.MultiWriter with
// the hash, so the failed write aborted sends with
// "write /dev/stderr: The handle is invalid."
func ensureUsableStdio() {
	stdout, stderr, replaced := usableStdio(os.Stdout, os.Stderr)
	if !replaced {
		return
	}
	os.Stdout, os.Stderr = stdout, stderr
	// croc's logger captured the original stdout during package init.
	croclog.SetOutput(os.Stdout)
}

func usableStdio(stdout, stderr *os.File) (*os.File, *os.File, bool) {
	var null *os.File
	replace := func(f *os.File) (*os.File, bool) {
		if f != nil {
			if _, err := f.Stat(); err == nil {
				return f, false
			}
		}
		if null == nil {
			var err error
			if null, err = os.OpenFile(os.DevNull, os.O_WRONLY, 0); err != nil {
				return f, false
			}
		}
		return null, true
	}
	stdout, outReplaced := replace(stdout)
	stderr, errReplaced := replace(stderr)
	return stdout, stderr, outReplaced || errReplaced
}
