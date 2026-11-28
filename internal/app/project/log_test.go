package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// TestTailProjectAppLogReadsTheProjectLog checks that the project's own log
// is the one that comes back.
func TestTailProjectAppLogReadsTheProjectLog(t *testing.T) {
	appDir := t.TempDir()
	logPath := filepath.Join(appDir, "app.log")
	if err := os.WriteFile(logPath, []byte("first\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	project := model.Project{AppDir: appDir, AppLogPath: logPath}
	got, err := TailProjectAppLog(project, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got != "first\nsecond\n" {
		t.Fatalf("expected the project's log, got %q", got)
	}
}

// TestTailProjectAppLogRefusesALogOutsideTheProjectDirectory checks the
// boundary the project's own rules draw.
//
// A project that can name any path on the host could point its log at
// another application's secrets and have them read back through the API, so
// the log is refused rather than read.
func TestTailProjectAppLogRefusesALogOutsideTheProjectDirectory(t *testing.T) {
	appDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	project := model.Project{AppDir: appDir, AppLogPath: outside}
	if _, err := TailProjectAppLog(project, 10); err == nil {
		t.Fatal("expected a log outside the project directory to be refused")
	}
}

// TestTailProjectAppLogSanitisesWhatItReads checks that the log that comes
// back cannot write to the terminal of whoever is reading it.
func TestTailProjectAppLogSanitisesWhatItReads(t *testing.T) {
	appDir := t.TempDir()
	logPath := filepath.Join(appDir, "app.log")
	if err := os.WriteFile(logPath, []byte("\x1b[31mred\x1b[0m and \xff\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	project := model.Project{AppDir: appDir, AppLogPath: logPath}
	got, err := TailProjectAppLog(project, 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "\x1b") {
		t.Fatalf("expected ANSI escapes to be stripped, got %q", got)
	}
	if strings.ContainsRune(got, 0xff) {
		t.Fatalf("expected invalid UTF-8 to be replaced, got %q", got)
	}
	if !strings.Contains(got, "red and") {
		t.Fatalf("expected the readable text to remain, got %q", got)
	}
}

// TestTailProjectAppLogRefusesAnEmptyLogPath checks that a project with no
// application log configured is refused rather than answered with nothing.
func TestTailProjectAppLogRefusesAnEmptyLogPath(t *testing.T) {
	project := model.Project{AppDir: t.TempDir()}
	if _, err := TailProjectAppLog(project, 10); err == nil {
		t.Fatal("expected an empty app_log_path to be refused")
	}
}
