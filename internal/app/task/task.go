package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/webhook"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TaskFilter narrows a list of deploy tasks.
type TaskFilter struct {
	ProjectID string
	Status    string
}

// TaskPage is one page of deploy tasks and the number there are in total.
type TaskPage struct {
	Tasks []model.DeployTask
	Total int64
}

// ListTasks returns the deploy tasks that match the filter.
//
// The project each task belongs to is loaded with it, because a task without
// its project is a row of ids that means nothing on a screen.
func (s *TaskService) ListTasks(ctx context.Context, filter TaskFilter, sortClause string, limit int, offset int) (TaskPage, error) {
	query := s.DB.WithContext(ctx).Model(&model.DeployTask{})
	if filter.ProjectID != "" {
		query = query.Where("project_id = ?", filter.ProjectID)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	var total int64
	_ = query.Count(&total).Error
	var tasks []model.DeployTask
	if err := query.Preload("Project").Order(sortClause).Limit(limit).Offset(offset).Find(&tasks).Error; err != nil {
		return TaskPage{}, err
	}
	return TaskPage{Tasks: tasks, Total: total}, nil
}

// LoadTask reads one deploy task, with its project and its stages.
//
// The stages are loaded with the task because the task's own answer names
// them: a reader of one task wants to know which stages it ran.
func (s *TaskService) LoadTask(ctx context.Context, id uint64) (*model.DeployTask, error) {
	var task model.DeployTask
	if err := s.DB.WithContext(ctx).Preload("Project").Preload("Stages").First(&task, id).Error; err != nil {
		return nil, ErrTaskNotFound
	}
	return &task, nil
}

// LoadTaskStages returns the stages of one deploy task, in the order they ran.
func (s *TaskService) LoadTaskStages(ctx context.Context, taskID uint64) ([]model.DeployTaskStage, error) {
	var stages []model.DeployTaskStage
	if err := s.DB.WithContext(ctx).Where("task_id = ?", taskID).Order("id asc").Find(&stages).Error; err != nil {
		return nil, err
	}
	return stages, nil
}

// CreateDeployTask files a new deploy task and starts it.
//
// The project row is locked for the duration of the transaction, and the
// count of the project's live tasks is read under it, so a project cannot
// end up with two tasks in flight. The lock is what makes that true on a
// database with row-level locking; on SQLite the dialect drops it and the
// write lock the transaction takes at its start does the same work.
//
// A task that cannot be started is marked failed rather than left pending: a
// pending task with nobody running it would hold the project hostage.
func (s *TaskService) CreateDeployTask(ctx context.Context, project model.Project, triggerType string, branchOverride string, ev *webhook.Event) (*model.DeployTask, error) {
	if s.isShuttingDown() {
		return nil, ErrServiceShuttingDown
	}
	if triggerType == model.TriggerRollback && strings.TrimSpace(project.RollbackCmd) == "" {
		return nil, ErrMissingRollback
	}
	var task *model.DeployTask
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedProject model.Project
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedProject, project.ID).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.DeployTask{}).
			Where("project_id = ? AND status IN ?", project.ID, []string{model.TaskPending, model.TaskRunning}).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrProjectBusy
		}
		task = &model.DeployTask{
			ProjectID:   project.ID,
			TriggerType: triggerType,
			GitProvider: project.GitProvider,
			Branch:      project.Branch,
			Status:      model.TaskPending,
		}
		// A webhook push names the branch it fired for, and that branch wins.
		// For every other trigger, an explicit branch override (the branch the
		// operator picked in the run dialog) replaces the project default.
		if ev != nil {
			task.GitProvider = string(ev.Provider)
			task.Branch = ev.Branch
			task.CommitID = ev.CommitID
			task.BeforeCommitID = ev.BeforeCommitID
			task.CommitMessage = ev.CommitMessage
			task.CommitAuthor = ev.CommitAuthor
		} else if strings.TrimSpace(branchOverride) != "" {
			task.Branch = strings.TrimSpace(branchOverride)
		}
		if err := tx.Create(task).Error; err != nil {
			return err
		}
		task.LogFile = filepath.Join(s.Config.Deploy.LogDir, fmt.Sprintf("%d.log", task.ID))
		if err := tx.Model(task).Update("log_file", task.LogFile).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.startTask(task.ID); err != nil {
		now := time.Now()
		_ = s.DB.WithContext(ctx).Model(task).Updates(map[string]interface{}{
			"status":      model.TaskFailed,
			"fail_reason": err.Error(),
			"finished_at": now,
		}).Error
		return nil, err
	}
	return task, nil
}

// CancelTask stops a task that is still pending or running.
//
// A task that has already reached a terminal state cannot be canceled: there
// is nothing left to stop, and saying so is more useful than pretending it
// worked.
func (s *TaskService) CancelTask(ctx context.Context, taskID uint64) error {
	var task model.DeployTask
	if err := s.DB.WithContext(ctx).Select("id", "status").First(&task, taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTaskNotFound
		}
		return err
	}
	if task.Status != model.TaskPending && task.Status != model.TaskRunning {
		return ErrTaskNotCancelable
	}
	result := s.DB.WithContext(ctx).Model(&model.DeployTask{}).
		Where("id = ? AND status IN ?", taskID, []string{model.TaskPending, model.TaskRunning}).
		Updates(map[string]interface{}{
			"status":      model.TaskCanceled,
			"fail_reason": "canceled by user",
			"finished_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrTaskNotCancelable
	}
	// The row says canceled now, and only then is the running command told
	// to stop.
	//
	// The order matters. "Canceled" is a fact, and the row is where every
	// other part of the system looks it up: a stage that gets killed by the
	// cancellation reads the row to decide whether it was canceled or it
	// failed. Cancelling the context first leaves a window in which the row
	// still says "running" while the command has already been killed, and a
	// stage that reads it in that window decides it failed. A failed task
	// runs its deferred stages, so a task the operator canceled would send
	// its failure notification -- the one that says the deploy went wrong,
	// when in fact the operator stopped it.
	//
	// Marking the row first removes that window: by the time the command is
	// told to stop, the row already says "canceled", so the stage reads
	// "canceled" and the task ends canceled, with no failure notification.
	//
	// Nothing else changes. The task still ends up canceled, with the same
	// fail_reason, and the HTTP answer is the same.
	s.cancelTask(taskID)
	return nil
}

// ReconcileInterruptedTasks fails the tasks that were in flight when the
// server stopped.
//
// A task that was running when the process went away has nobody running it
// any more, and the console must not keep showing it as running.
func (s *TaskService) ReconcileInterruptedTasks() error {
	now := time.Now()
	return s.DB.Model(&model.DeployTask{}).
		Where("status IN ?", []string{model.TaskPending, model.TaskRunning}).
		Updates(map[string]interface{}{
			"status":      model.TaskFailed,
			"fail_reason": "task interrupted by server restart",
			"finished_at": now,
		}).Error
}

// Shutdown stops the tasks in flight and waits for them to finish.
//
// The server is going down, so a task that is still running has to be told
// to stop and then waited for: a command left running would outlive the
// process that is meant to supervise it.
func (s *TaskService) Shutdown(ctx context.Context) error {
	s.cancelMu.Lock()
	s.shuttingDown = true
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, cancel := range s.cancels {
		cancels = append(cancels, cancel)
	}
	s.cancelMu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		s.taskWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// unregisterCancel forgets the cancel function of a task that has ended.
func (s *TaskService) unregisterCancel(taskID uint64) {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	delete(s.cancels, taskID)
}

// startTask launches a task in the background.
//
// The cancel function is registered before the goroutine is started, so a task
// that is canceled the moment it is created can still be stopped. The other
// order would leave a window in which the task runs and cannot be canceled.
func (s *TaskService) startTask(taskID uint64) error {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelMu.Lock()
	if s.shuttingDown {
		s.cancelMu.Unlock()
		cancel()
		return ErrServiceShuttingDown
	}
	s.cancels[taskID] = cancel
	s.taskWG.Add(1)
	s.cancelMu.Unlock()

	go func() {
		defer s.taskWG.Done()
		defer s.unregisterCancel(taskID)
		defer cancel()
		s.executeTask(ctx, taskID)
	}()
	return nil
}

// cancelTask stops the command a task is running, if it is running one.
func (s *TaskService) cancelTask(taskID uint64) {
	s.cancelMu.Lock()
	cancel := s.cancels[taskID]
	s.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// isShuttingDown reports whether the server is on its way down.
func (s *TaskService) isShuttingDown() bool {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	return s.shuttingDown
}

// isCanceled reports whether a task has been canceled.
//
// The second answer is the honest one. The row is where every other part of
// the system looks up whether a task was canceled -- the cancel marks the
// row before it stops the command, precisely so that a killed stage can read
// the row and tell "canceled" from "failed" -- so a row that cannot be read
// is not the same fact as a task that is not canceled.
//
// Answering "no" to a read that failed would keep a stage running a command
// for a task the operator may already have stopped, and it would do so
// silently: the failure would look exactly like a task that is not
// canceled. So a read that failed is reported as an error, and the caller
// stops the stage instead of guessing.
//
// A task that is gone is not an error: there is nothing to cancel and
// nothing running.
func (s *TaskService) isCanceled(ctx context.Context, taskID uint64) (bool, error) {
	var task model.DeployTask
	if err := s.DB.WithContext(ctx).Select("status").First(&task, taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("read task %d status: %w", taskID, err)
	}
	return task.Status == model.TaskCanceled, nil
}

// executeTask runs a deploy task to its end.
//
// It is the entry point the background goroutine calls. A task that has
// already been canceled does not run at all: the cancel that came before the
// launch has to win.
func (s *TaskService) executeTask(ctx context.Context, taskID uint64) {
	var task model.DeployTask
	if err := s.DB.WithContext(ctx).First(&task, taskID).Error; err != nil {
		s.Logger.Error("load task failed", zap.Uint64("task_id", taskID), zap.Error(err))
		return
	}
	if task.Status == model.TaskCanceled {
		return
	}
	var project model.Project
	if err := s.DB.WithContext(ctx).First(&project, task.ProjectID).Error; err != nil {
		s.failTask(ctx, &task, "load_project", err)
		return
	}
	started := time.Now()
	task.StartedAt = &started
	task.Status = model.TaskRunning
	task.LogFile = filepath.Join(s.Config.Deploy.LogDir, fmt.Sprintf("%d.log", task.ID))
	_ = os.MkdirAll(s.Config.Deploy.LogDir, 0o755)
	_ = s.DB.WithContext(ctx).Save(&task).Error
	runner.AppendLog(task.LogFile, s.Hub, task.ID, "task", "task started")

	if task.TriggerType == model.TriggerRollback {
		s.executeRollback(ctx, project, &task)
		return
	}
	s.executeDeploy(ctx, project, &task)
}

// executeDeploy runs the project's stages in order.
//
// A stage that fails ends the deploy, unless it carries continue_on_error --
// then it is recorded as failed and the pipeline carries on, because the
// project asked for that.
func (s *TaskService) executeDeploy(ctx context.Context, project model.Project, task *model.DeployTask) {
	for _, stage := range deployStages(project) {
		if !shouldRunInMainFlow(stage) {
			continue
		}
		outcome, err := s.runProjectStage(ctx, project, task, stage)
		switch outcome {
		case stageOK:
			continue
		case stageCanceled:
			s.finishTask(context.Background(), task, model.TaskCanceled, "canceled by user")
			return
		default: // stageFailed
			if stage.ContinueOnError {
				runner.AppendLog(task.LogFile, s.Hub, task.ID, stage.Name, fmt.Sprintf("stage failed but continue_on_error is set, continuing: %v", err))
				continue
			}
			s.failTask(ctx, task, stage.Name, err)
			s.executeDeferredStages(context.Background(), project, task)
			return
		}
	}
	s.finishTask(ctx, task, model.TaskSuccess, "")
	s.executeDeferredStages(context.Background(), project, task)
}

// executeRollback runs the project's rollback command.
//
// A rollback has one command and no per-stage error policy: it either ran or
// it did not.
func (s *TaskService) executeRollback(ctx context.Context, project model.Project, task *model.DeployTask) {
	if !s.executeCommandStage(ctx, project, task, "rollback", project.RollbackCmd) {
		if task.Status != model.TaskCanceled {
			s.executeDeferredStages(context.Background(), project, task)
		}
		return
	}
	s.finishTask(ctx, task, model.TaskRollbacked, "")
	s.executeDeferredStages(context.Background(), project, task)
}

// failTask ends a task as failed, and says which stage it died on.
func (s *TaskService) failTask(ctx context.Context, task *model.DeployTask, stage string, err error) {
	s.finishTask(ctx, task, model.TaskFailed, err.Error())
	task.CurrentStage = stage
	runner.AppendLog(task.LogFile, s.Hub, task.ID, stage, "task failed: "+err.Error())
}

// finishTask writes a task's terminal state.
func (s *TaskService) finishTask(ctx context.Context, task *model.DeployTask, status string, failReason string) {
	now := time.Now()
	task.Status = status
	task.FailReason = failReason
	task.FinishedAt = &now
	_ = s.DB.WithContext(ctx).Model(task).Updates(map[string]interface{}{
		"status":        status,
		"fail_reason":   failReason,
		"finished_at":   now,
		"current_stage": task.CurrentStage,
	}).Error
	runner.AppendLog(task.LogFile, s.Hub, task.ID, "task", "task finished with status "+status)
}
