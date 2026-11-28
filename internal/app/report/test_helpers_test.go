package report

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// stageRecorder is the deploy-stage bookkeeping the report layer borrows. It
// records the stages a capture opened and how they ended, so a test can assert
// on the capture without reaching into the deploy pipeline.
type stageRecorder struct {
	Stages []model.DeployTaskStage
}

func (r *stageRecorder) StartStage(ctx context.Context, task *model.DeployTask, name string) model.DeployTaskStage {
	stage := model.DeployTaskStage{TaskID: task.ID, Name: name, Status: model.StageRunning}
	r.Stages = append(r.Stages, stage)
	return stage
}

func (r *stageRecorder) SaveStage(ctx context.Context, stage model.DeployTaskStage) error {
	for i := range r.Stages {
		if r.Stages[i].Name == stage.Name {
			r.Stages[i] = stage
		}
	}
	return nil
}

// newTestReportService builds the application layer over a fresh database.
func newTestReportService(t *testing.T) (*ReportService, *stageRecorder) {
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
	cfg.DataDir = t.TempDir()
	hub := sse.NewHub()
	logger := zap.NewNop()
	recorder := &stageRecorder{}
	svc := New(database, cfg, &runner.LocalCommandRunner{LogDir: cfg.Deploy.LogDir, Timeout: cfg.CommandTimeout(), Hub: hub, Logger: logger}, hub, logger, recorder)
	return svc, recorder
}
