package report

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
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

// deployStub is the deploy the report layer borrows.
//
// The report layer asks the deploy what commits it covers and what
// environment its command stages run with. The stub answers with the rule
// the deploy layer states, so the capture is exercised without the deploy
// pipeline running.
type deployStub struct{}

func (deployStub) CommitRange(task model.DeployTask) (string, string) {
	if task.TriggerType == model.TriggerWebhook {
		return strings.TrimSpace(task.BeforeCommitID), strings.TrimSpace(task.CommitID)
	}
	return "HEAD^", "HEAD"
}

func (deployStub) CommandEnv(project model.Project, task model.DeployTask) map[string]string {
	base, target := deployStub{}.CommitRange(task)
	return map[string]string{
		"POSTDARE_TASK_ID":          strconv.FormatUint(task.ID, 10),
		"POSTDARE_TRIGGER_TYPE":     task.TriggerType,
		"POSTDARE_PROJECT_DIR":      project.AppDir,
		"POSTDARE_COMMIT_ID":        target,
		"POSTDARE_BEFORE_COMMIT_ID": base,
	}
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
	svc := New(database, cfg, &runner.LocalCommandRunner{LogDir: cfg.Deploy.LogDir, Timeout: cfg.CommandTimeout(), Hub: hub, Logger: logger}, hub, recorder, deployStub{})
	return svc, recorder
}
