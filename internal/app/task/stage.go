package task

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/app/report"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/runner"
)

// stageOutcome is the result of running a single command stage without any
// task-level side effects. Callers decide how a failure affects the task
// (deploy honors continue_on_error, rollback always aborts).
type stageOutcome int

const (
	stageOK stageOutcome = iota
	stageFailed
	stageCanceled
)

// runCommandStage executes one shell-command stage and records its DeployTaskStage row.
// It never mutates task-level status; on failure it returns the underlying error
// so the caller can surface it via failTask when appropriate.
func (s *TaskService) runCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name string, command string) (stageOutcome, error) {
	canceled, err := s.isCanceled(ctx, task.ID)
	if err != nil {
		// The row could not be read, so whether the task was canceled is
		// unknown. Running the command anyway would deploy on top of a task
		// the operator may already have stopped, so the stage fails and says
		// why.
		return stageFailed, err
	}
	if canceled {
		return stageCanceled, nil
	}
	stage := s.startStage(ctx, task, name)
	if strings.TrimSpace(command) == "" {
		now := time.Now()
		stage.Status = model.StageSkipped
		stage.FinishedAt = &now
		_ = s.DB.WithContext(ctx).Save(&stage).Error
		runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "stage skipped: empty command")
		return stageOK, nil
	}
	runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "stage started")
	runErr := s.Runner.RunWithEnv(ctx, task.ID, name, command, stageCommandEnv(project, *task))
	now := time.Now()
	stage.FinishedAt = &now
	if runErr != nil {
		exit := 1
		stage.ExitCode = &exit
		stage.Status = model.StageFailed
		stage.ErrorMessage = runErr.Error()
		_ = s.DB.WithContext(ctx).Save(&stage).Error
		canceled, cancelErr := s.isCanceled(context.Background(), task.ID)
		if cancelErr != nil {
			// The command failed and the row could not be read to say why.
			// The command's own failure is the answer that can be acted on.
			return stageFailed, runErr
		}
		if canceled {
			return stageCanceled, runErr
		}
		return stageFailed, runErr
	}
	exit := 0
	stage.ExitCode = &exit
	stage.Status = model.StageSuccess
	_ = s.DB.WithContext(ctx).Save(&stage).Error
	return stageOK, nil
}

// executeCommandStage runs a stage and applies the default "fail the whole task on
// error" behavior. Used by the rollback path, which has no per-stage error policy.
func (s *TaskService) executeCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name string, command string) bool {
	switch outcome, err := s.runCommandStage(ctx, project, task, name, command); outcome {
	case stageOK:
		return true
	case stageCanceled:
		s.finishTask(context.Background(), task, model.TaskCanceled, "canceled by user")
		return false
	default: // stageFailed
		s.failTask(ctx, task, name, err)
		return false
	}
}

// deployStages returns the ordered stages configured for a deploy.
func deployStages(project model.Project) []model.ProjectStage {
	return project.Stages
}

// shouldRunInMainFlow reports whether a stage belongs to the deploy itself.
//
// A stage with a run_when policy is deferred: it runs after the deploy has
// reached a terminal state, not as a step of it.
func shouldRunInMainFlow(stage model.ProjectStage) bool {
	return stage.Enabled && strings.TrimSpace(stage.RunWhen) == ""
}

// shouldRunDeferred reports whether a deferred stage runs after the deploy
// reached the given terminal status.
func shouldRunDeferred(stage model.ProjectStage, terminalStatus string) bool {
	if !stage.Enabled {
		return false
	}
	switch stage.RunWhen {
	case model.ProjectStageRunWhenAlways:
		return true
	case model.ProjectStageRunWhenSuccess:
		return terminalStatus == model.TaskSuccess || terminalStatus == model.TaskRollbacked
	case model.ProjectStageRunWhenFailed:
		return terminalStatus == model.TaskFailed
	default:
		return false
	}
}

// executeDeferredStages runs the stages that were deferred to the end of the
// deploy, in the order they were configured.
func (s *TaskService) executeDeferredStages(ctx context.Context, project model.Project, task *model.DeployTask) {
	for _, stage := range deployStages(project) {
		if !shouldRunDeferred(stage, task.Status) {
			continue
		}
		outcome, err := s.runProjectStage(ctx, project, task, stage)
		if outcome == stageCanceled {
			return
		}
		if err != nil {
			runner.AppendLog(task.LogFile, s.Hub, task.ID, stage.Name, fmt.Sprintf("deferred stage failed: %v", err))
		}
	}
}

// runProjectStage runs one stage of the project's pipeline, by its type.
func (s *TaskService) runProjectStage(ctx context.Context, project model.Project, task *model.DeployTask, stage model.ProjectStage) (stageOutcome, error) {
	switch stage.Type {
	case model.ProjectStageTypeCommand:
		cfg, err := commandStageConfig(stage)
		if err != nil {
			return stageFailed, err
		}
		if reportType := model.NormalizeReportType(cfg.CaptureAs); reportType != "" {
			return s.runReportCommandStage(ctx, project, task, stage.Name, cfg.Command, reportType)
		}
		return s.runCommandStage(ctx, project, task, stage.Name, cfg.Command)
	case model.ProjectStageTypeHealthCheck:
		cfg, err := healthCheckStageConfig(stage)
		if err != nil {
			return stageFailed, err
		}
		return s.runHealthCheckStage(ctx, task, stage.Name, strings.TrimSpace(cfg.URL))
	case model.ProjectStageTypeOutboundWebhook:
		cfg, err := outboundWebhookStageConfig(stage)
		if err != nil {
			return stageFailed, err
		}
		return s.runOutboundWebhookStage(ctx, project, task, stage.Name, cfg)
	default:
		return stageFailed, fmt.Errorf("unsupported stage type %q", stage.Type)
	}
}

// runReportCommandStage runs a command stage whose stdout is a structured report.
//
// The capture itself belongs to the report application layer: a report is an
// artifact of the deploy and never a gate on it, so a failed capture leaves
// the deploy outcome alone.
func (s *TaskService) runReportCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name, command, reportType string) (stageOutcome, error) {
	if s.Reports != nil {
		s.Reports.RunReportCommandStage(ctx, project, task, name, command, reportType)
	}
	return stageOK, nil
}

// stageCommandEnv is injected into every command stage so scripts can locate
// the project checkout and the commit range the task is deploying.
//
// It is the same environment the report capture runs its command with, so a
// capture script and a deploy script see the same task.
func stageCommandEnv(project model.Project, task model.DeployTask) map[string]string {
	return report.StageCommandEnv(project, task)
}

// commandStageConfig reads the configuration of a command stage.
func commandStageConfig(stage model.ProjectStage) (model.CommandStageConfig, error) {
	var cfg model.CommandStageConfig
	if err := decodeStageConfig(stage, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// healthCheckStageConfig reads the configuration of a health check stage.
func healthCheckStageConfig(stage model.ProjectStage) (model.HealthCheckStageConfig, error) {
	var cfg model.HealthCheckStageConfig
	if err := decodeStageConfig(stage, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// outboundWebhookStageConfig reads the configuration of an outbound webhook stage.
func outboundWebhookStageConfig(stage model.ProjectStage) (model.OutboundWebhookStageConfig, error) {
	var cfg model.OutboundWebhookStageConfig
	if err := decodeStageConfig(stage, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// decodeStageConfig reads a stage's configuration blob.
func decodeStageConfig(stage model.ProjectStage, out interface{}) error {
	if len(stage.Config) == 0 {
		return nil
	}
	if err := json.Unmarshal(stage.Config, out); err != nil {
		return fmt.Errorf("invalid config for stage %s: %w", stage.Name, err)
	}
	return nil
}

// startStage opens a deploy stage and records it as the task's current stage.
func (s *TaskService) startStage(ctx context.Context, task *model.DeployTask, name string) model.DeployTaskStage {
	now := time.Now()
	task.CurrentStage = name
	_ = s.DB.WithContext(ctx).Model(task).Updates(map[string]interface{}{
		"current_stage": name,
	}).Error
	stage := model.DeployTaskStage{
		TaskID:    task.ID,
		Name:      name,
		Status:    model.StageRunning,
		StartedAt: &now,
	}
	_ = s.DB.WithContext(ctx).Create(&stage).Error
	return stage
}

// StartStage opens a deploy stage. It is the port the report application layer
// borrows: the report capture is recorded on a deploy stage, and it does not
// own the stage rows.
func (s *TaskService) StartStage(ctx context.Context, task *model.DeployTask, name string) model.DeployTaskStage {
	return s.startStage(ctx, task, name)
}

// SaveStage stores how a deploy stage ended. It is the other half of the port
// the report application layer borrows.
func (s *TaskService) SaveStage(ctx context.Context, stage model.DeployTaskStage) error {
	return s.DB.WithContext(ctx).Save(&stage).Error
}
