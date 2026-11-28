package project

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/db"
	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database.
//
// The DSN comes from internal/db.SQLiteDSN -- the very function that builds
// the connection string the server runs with -- so a test exercises the same
// pragmas and the same transaction behaviour as the deployment it guards.
func newTestService(t *testing.T) *ProjectService {
	t.Helper()
	path := filepath.Join(t.TempDir(), "postdare-go-test.db")
	database, err := gorm.Open(sqlite.Open(db.SQLiteDSN(path)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(
		&model.Project{},
		&model.DeployTask{},
		&model.DeployTaskStage{},
		&model.Report{},
		&model.Board{},
		&model.Issue{},
	); err != nil {
		t.Fatal(err)
	}
	// SQLite requires globally unique index names, so this test creates the
	// webhook table directly instead of AutoMigrating two idx_created_at models.
	if err := database.Exec(`CREATE TABLE webhook_events (
		id integer PRIMARY KEY AUTOINCREMENT,
		provider text NOT NULL,
		project_id integer,
		project_key text,
		event_type text,
		branch text,
		commit_id text,
		before_commit_id text,
		commit_message text,
		commit_author text,
		delivery_id text,
		signature_valid numeric NOT NULL DEFAULT false,
		handled numeric NOT NULL DEFAULT false,
		ignored_reason text,
		raw_payload json,
		created_at datetime
	)`).Error; err != nil {
		t.Fatal(err)
	}
	return New(database)
}

// newTestProject files a project the way the application layer would.
func newTestProject(t *testing.T, svc *ProjectService, key string) model.Project {
	t.Helper()
	project := model.Project{
		Name:        key,
		ProjectKey:  key,
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      "/data/" + key,
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

// assertRowCount checks how many rows a query matches.
func assertRowCount(t *testing.T, database *gorm.DB, modelValue interface{}, query string, want int64, args ...interface{}) {
	t.Helper()
	var got int64
	if err := database.Model(modelValue).Where(query, args...).Count(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("expected %s count %d, got %d", query, want, got)
	}
}
