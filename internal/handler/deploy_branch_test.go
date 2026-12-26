package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"github.com/hellodeveye/postdare-go/internal/wire"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupDeployBranchTest(t *testing.T) (*gorm.DB, *gin.Engine, *wire.Server) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Project{}, &model.DeployTask{}, &model.DeployTaskStage{}, &model.Report{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	srv := wire.New(database, cfg, sse.NewHub(), zap.NewNop())
	h := New(srv, "")
	router := gin.New()
	router.POST("/projects/:project_id/deploy-tasks", h.CreateProjectDeployTask)
	router.GET("/projects/:project_id/branches", h.ListProjectBranches)
	return database, router, srv
}

// A manual deploy with a branch in the body deploys that branch.
func TestCreateProjectDeployTaskReadsBranch(t *testing.T) {
	database, router, srv := setupDeployBranchTest(t)
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	_ = createHandlerTestProject(t, database, "app")

	body := bytes.NewBufferString(`{"branch":"release/2.0"}`)
	req := httptest.NewRequest(http.MethodPost, "/projects/1/deploy-tasks", body)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", res.Code, res.Body.String())
	}
	var envelope struct {
		Data struct {
			Branch string `json:"branch"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Branch != "release/2.0" {
		t.Fatalf("expected branch release/2.0, got %q", envelope.Data.Branch)
	}
}

// An empty deploy body falls back to the project's default branch.
func TestCreateProjectDeployTaskEmptyBodyUsesProjectBranch(t *testing.T) {
	database, router, srv := setupDeployBranchTest(t)
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	_ = createHandlerTestProject(t, database, "app")

	req := httptest.NewRequest(http.MethodPost, "/projects/1/deploy-tasks", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", res.Code, res.Body.String())
	}
	var envelope struct {
		Data struct {
			Branch string `json:"branch"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Branch != "main" {
		t.Fatalf("expected branch main, got %q", envelope.Data.Branch)
	}
}

// A project with no repo_url cannot list refs, and the answer says so rather
// than silently returning an empty list.
func TestListProjectBranchesWithoutRepoURLIsUnprocessable(t *testing.T) {
	database, router, _ := setupDeployBranchTest(t)
	_ = createHandlerTestProject(t, database, "app")

	req := httptest.NewRequest(http.MethodGet, "/projects/1/branches", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", res.Code, res.Body.String())
	}
	assertErrorCode(t, res.Body.String(), "REPO_URL_NOT_CONFIGURED")
}

// The handler→service→provider chain lists real refs for a configured repo.
func TestListProjectBranchesListsRefs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"main"},{"name":"develop"}]`))
	}))
	defer server.Close()

	database, router, _ := setupDeployBranchTest(t)
	project := createHandlerTestProject(t, database, "app")
	if err := database.Model(&project).Updates(map[string]interface{}{
		"git_provider": model.GitProviderGitee,
		"repo_url":     "https://gitee.com/owner/repo",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// The provider base URL is a config-level knob, so a second server points
	// its gitclient at the test host.
	cfg := &config.Config{GitProviders: config.GitProvidersConfig{
		Gitee: config.GitProviderConfig{BaseURL: server.URL},
	}}
	srv := wire.New(database, cfg, sse.NewHub(), zap.NewNop())
	h := New(srv, "")
	router = gin.New()
	router.GET("/projects/:project_id/branches", h.ListProjectBranches)

	req := httptest.NewRequest(http.MethodGet, "/projects/1/branches", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
	var envelope struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data) != 2 || envelope.Data[0] != "main" || envelope.Data[1] != "develop" {
		t.Fatalf("unexpected refs %v", envelope.Data)
	}
}
