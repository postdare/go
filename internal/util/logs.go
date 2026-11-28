package util

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ansiEscapePattern matches the ANSI escape sequences a terminal would act on.
var ansiEscapePattern = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\))`)

// SanitizeLogText strips what a log must not be able to say to a terminal.
//
// Two things go. The ANSI escape sequences go because they are instructions
// for the terminal, not text: one of them can clear the screen, another can
// recolour what follows, and an operator reading a log is looking at a
// terminal that obeys them. The bytes that are not valid UTF-8 go because
// they are not text either -- they are what a log holds when a program
// writes a byte it meant as something else.
//
// The order matters, and it is the order the bytes have to be dealt with in.
// The escapes are removed first, so a sequence is recognised while it is
// still intact. The invalid bytes are replaced after, so an escape sequence
// that was split by an invalid byte in the middle is still removed rather
// than being left behind as the tail of a sequence nobody recognised.
//
// Every log that leaves this server goes through here: the tailed logs and
// the streamed ones alike. A log that reaches a terminal without it is a log
// that can write to that terminal.
func SanitizeLogText(text string) string {
	return strings.ToValidUTF8(ansiEscapePattern.ReplaceAllString(text, ""), "�")
}

// TailFile reads the last lines of a file and sanitises what it reads.
//
// The path has to be absolute, because a relative path is resolved against
// whatever directory the server happens to be running in, and that is not a
// place a log may come from.
func TailFile(path string, lines int) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("log path must be absolute")
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	cmd := exec.Command("tail", "-n", strconv.Itoa(lines), path)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return SanitizeLogText(string(out)), nil
}

// TailFileInDir reads the last lines of a file, and refuses to read a file
// that is not under the directory it is supposed to be in.
//
// It is SafePathInDir with a tail on the end: the path is resolved and
// refused unless it stays under baseDir, and only what survived that is
// read. A log file named by a row in the database is a path somebody else
// wrote, and the directory is the boundary that says what may be read.
func TailFileInDir(path string, lines int, baseDir string) (string, error) {
	safePath, err := SafePathInDir(path, baseDir)
	if err != nil {
		return "", err
	}
	return TailFile(safePath, lines)
}
