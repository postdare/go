package task

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/notifier"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database.
func newTestService(t *testing.T) *TaskService {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Project{}, &model.DeployTask{}, &model.DeployTaskStage{}, &model.Report{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Deploy.LogDir = t.TempDir()
	cfg.Deploy.CommandTimeoutMinutes = 1
	cfg.AppLog.MaxTailLines = 500
	cfg.AppLog.MaxAllowedLines = 5000
	hub := sse.NewHub()
	logger := zap.NewNop()
	svc := New(database, cfg, &runner.LocalCommandRunner{LogDir: cfg.Deploy.LogDir, Timeout: cfg.CommandTimeout(), Hub: hub, Logger: logger}, hub, notifier.New(logger), logger, nil)
	// A deploy runs on its own goroutine. A test that starts one must wait for
	// it before the temp directory is removed, or the cleanup races the log
	// writer and surfaces as a flaky cleanup failure rather than a real one.
	t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	return svc
}

// commandStage builds a command stage for a test project.
func commandStage(name string, command string, enabled bool) model.ProjectStage {
	return model.ProjectStage{
		Name:    name,
		Type:    model.ProjectStageTypeCommand,
		Enabled: enabled,
		Config:  rawStageConfig(model.CommandStageConfig{Command: command}),
	}
}

// commandStageWithPolicy builds a command stage that carries a run_when policy
// and a continue_on_error flag.
func commandStageWithPolicy(name string, command string, runWhen string, continueOnError bool) model.ProjectStage {
	stage := commandStage(name, command, true)
	stage.RunWhen = runWhen
	stage.ContinueOnError = continueOnError
	return stage
}

// healthCheckStage builds a health check stage for a test project.
func healthCheckStage(name string, url string, runWhen string) model.ProjectStage {
	return model.ProjectStage{
		Name:    name,
		Type:    model.ProjectStageTypeHealthCheck,
		Enabled: true,
		RunWhen: runWhen,
		Config:  rawStageConfig(model.HealthCheckStageConfig{URL: url}),
	}
}

// outboundWebhookStage builds an outbound webhook stage for a test project.
func outboundWebhookStage(name string, url string, runWhen string) model.ProjectStage {
	return model.ProjectStage{
		Name:            name,
		Type:            model.ProjectStageTypeOutboundWebhook,
		Enabled:         true,
		RunWhen:         runWhen,
		ContinueOnError: true,
		Config: rawStageConfig(model.OutboundWebhookStageConfig{
			URL:      url,
			Template: "dingtalk_text",
		}),
	}
}

// rawStageConfig encodes a stage's configuration.
func rawStageConfig(value interface{}) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
