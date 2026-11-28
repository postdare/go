package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/service"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// The rules about what a delete removes live with the rules that decide what
// a project is, in internal/app/project, and are covered by the tests there.
// What is checked here is the transport: the status code and the error code a
// client sees.
func TestDeleteProjectReturnsNotFound(t *testing.T) {
	_, router := setupDeleteProjectTest(t)

	req := httptest.NewRequest(http.MethodDelete, "/projects/404", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", res.Code, res.Body.String())
	}
	assertErrorCode(t, res.Body.String(), "PROJECT_NOT_FOUND")
}

func TestDeleteProjectBlocksActiveTask(t *testing.T) {
	database, router := setupDeleteProjectTest(t)
	project := createHandlerTestProject(t, database, "app")
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskRunning}
	if err := database.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/projects/1", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", res.Code, res.Body.String())
	}
	assertErrorCode(t, res.Body.String(), "PROJECT_HAS_ACTIVE_TASK")

	// The refusal has to leave the project alone.
	assertRowCount(t, database, &model.Project{}, "id = ?", 1, project.ID)
	assertRowCount(t, database, &model.DeployTask{}, "id = ?", 1, task.ID)
}

func TestDeleteProjectSucceeds(t *testing.T) {
	database, router := setupDeleteProjectTest(t)
	project := createHandlerTestProject(t, database, "app")

	req := httptest.NewRequest(http.MethodDelete, "/projects/1", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", res.Code, res.Body.String())
	}
	assertRowCount(t, database, &model.Project{}, "id = ?", 0, project.ID)
}

func setupDeleteProjectTest(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Project{}, &model.DeployTask{}, &model.DeployTaskStage{}, &model.Report{}, &model.Board{}, &model.Issue{}); err != nil {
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
	cfg := &config.Config{}
	svc := service.New(database, cfg, sse.NewHub(), zap.NewNop())
	h := New(database, cfg, svc, sse.NewHub(), "")
	router := gin.New()
	router.DELETE("/projects/:project_id", h.DeleteProject)
	return database, router
}

func createHandlerTestProject(t *testing.T, database *gorm.DB, key string) model.Project {
	t.Helper()
	project := model.Project{Name: key, ProjectKey: key, GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: "/data/" + key}
	if err := database.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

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

// assertErrorCode checks the code a client is told to branch on.
func assertErrorCode(t *testing.T, body string, want string) {
	t.Helper()
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("parse error body %q: %v", body, err)
	}
	if envelope.Error.Code != want {
		t.Fatalf("expected error code %s, got %s (body %s)", want, envelope.Error.Code, body)
	}
}
