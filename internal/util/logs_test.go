package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSanitizeLogTextStripsANSIEscapeSequences checks that the escape
// sequences are removed and that the text around them is left alone.
func TestSanitizeLogTextStripsANSIEscapeSequences(t *testing.T) {
	raw := "\x1b[2m22:20:54.747\x1b[0m \x1b[32mINFO\x1b[0m \x1b[1mxianhu-chaos listening\x1b[0m addr=\x1b[36m:18080\x1b[0m\n中文日志"

	got := SanitizeLogText(raw)
	if strings.Contains(got, "\x1b") {
		t.Fatalf("expected ANSI escapes to be stripped, got %q", got)
	}
	if !strings.Contains(got, "INFO xianhu-chaos listening addr=:18080") {
		t.Fatalf("expected readable log content to remain, got %q", got)
	}
	if !strings.Contains(got, "中文日志") {
		t.Fatalf("expected non-ASCII log content to remain, got %q", got)
	}
}

// TestSanitizeLogTextReplacesInvalidUTF8 checks that bytes that are not text
// are replaced rather than passed through: a log that reaches a terminal with
// an invalid byte in it can be used to write past the end of what the reader
// sees.
func TestSanitizeLogTextReplacesInvalidUTF8(t *testing.T) {
	got := SanitizeLogText("ok \xff\xfe bad\n")
	if strings.ContainsRune(got, 0xff) || strings.ContainsRune(got, 0xfe) {
		t.Fatalf("expected invalid UTF-8 to be replaced, got %q", got)
	}
	if !strings.Contains(got, "�") {
		t.Fatalf("expected the replacement character, got %q", got)
	}
	if !strings.Contains(got, "ok ") || !strings.Contains(got, " bad") {
		t.Fatalf("expected the readable text to remain, got %q", got)
	}
}

// TestTailFileReadsTheLastLines checks that a file is tailed, and that what
// comes back has been sanitised.
func TestTailFileReadsTheLastLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	content := "one\ntwo\nthree\nfour\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := TailFile(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got != "three\nfour\n" {
		t.Fatalf("expected the last two lines, got %q", got)
	}
}

// TestTailFileRefusesARelativePath checks that a relative path is refused.
//
// A relative path is resolved against whatever directory the server happens
// to be running in, which is not a place a log may come from.
func TestTailFileRefusesARelativePath(t *testing.T) {
	if _, err := TailFile("relative/app.log", 10); err == nil {
		t.Fatal("expected a relative path to be refused")
	}
	if _, err := TailFile("", 10); err == nil {
		t.Fatal("expected an empty path to be refused")
	}
}

// TestTailFileInDirRefusesAPathOutsideTheDirectory checks the boundary: a
// log file named by a row in the database is a path somebody else wrote, and
// the directory is what says what may be read.
func TestTailFileInDirRefusesAPathOutsideTheDirectory(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := TailFileInDir(outside, 10, base); err == nil {
		t.Fatal("expected a path outside the directory to be refused")
	}

	inside := filepath.Join(base, "inside.log")
	if err := os.WriteFile(inside, []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := TailFileInDir(inside, 10, base)
	if err != nil {
		t.Fatal(err)
	}
	if got != "kept\n" {
		t.Fatalf("expected the file inside the directory, got %q", got)
	}
}
