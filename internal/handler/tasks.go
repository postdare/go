package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	appproject "github.com/hellodeveye/postdare-go/internal/app/project"
	"github.com/hellodeveye/postdare-go/internal/app/task"
	"github.com/hellodeveye/postdare-go/internal/middleware"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// CreateProjectDeployTask starts a deploy of the project.
func (h *Handler) CreateProjectDeployTask(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	trigger := model.TriggerManual
	if middleware.IsMCP(c) {
		trigger = model.TriggerMCP
	}
	created, err := h.Tasks.CreateDeployTask(c.Request.Context(), *projectRow, trigger, nil)
	if err != nil {
		h.deployTaskError(c, err)
		return
	}
	util.Accepted(c, created)
}

// CreateProjectRollbackTask rolls the project back.
func (h *Handler) CreateProjectRollbackTask(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	created, err := h.Tasks.CreateDeployTask(c.Request.Context(), *projectRow, model.TriggerRollback, nil)
	if err != nil {
		h.deployTaskError(c, err)
		return
	}
	util.Accepted(c, created)
}

// ListDeployTasks returns the deploy tasks, newest first.
func (h *Handler) ListDeployTasks(c *gin.Context) {
	page, pageSize, offset := util.ParsePagination(c)
	sortClause := util.SortClause(c.Query("sort"), map[string]bool{"created_at": true, "updated_at": true, "started_at": true, "finished_at": true}, "created_at desc")
	result, err := h.Tasks.ListTasks(c.Request.Context(), task.TaskFilter{
		ProjectID: c.Query("project_id"),
		Status:    c.Query("status"),
	}, sortClause, pageSize, offset)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.DEPLOY_TASK_LIST_FAILED, "Failed to list deploy tasks", nil)
		return
	}
	util.List(c, maskTasks(result.Tasks), util.Pagination{Page: page, PageSize: pageSize, Total: result.Total})
}

// GetDeployTask returns one deploy task.
func (h *Handler) GetDeployTask(c *gin.Context) {
	id, ok := parseUintParam(c, "task_id")
	if !ok {
		return
	}
	row, err := h.Tasks.LoadTask(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.DEPLOY_TASK_NOT_FOUND, "Deploy task not found", nil)
		return
	}
	util.OK(c, maskTask(*row))
}

// GetDeployTaskStages returns the stages of one deploy task.
func (h *Handler) GetDeployTaskStages(c *gin.Context) {
	id, ok := parseUintParam(c, "task_id")
	if !ok {
		return
	}
	stages, err := h.Tasks.LoadTaskStages(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.STAGE_LIST_FAILED, "Failed to list task stages", nil)
		return
	}
	util.OK(c, stages)
}

// CancelDeployTask stops a deploy task that is still pending or running.
func (h *Handler) CancelDeployTask(c *gin.Context) {
	id, ok := parseUintParam(c, "task_id")
	if !ok {
		return
	}
	if err := h.Tasks.CancelTask(c.Request.Context(), id); err != nil {
		if errors.Is(err, task.ErrTaskNotFound) {
			util.Error(c, http.StatusNotFound, apierr.DEPLOY_TASK_NOT_FOUND, "Deploy task not found", nil)
			return
		}
		if errors.Is(err, task.ErrTaskNotCancelable) {
			util.Error(c, http.StatusConflict, apierr.DEPLOY_TASK_NOT_CANCELABLE, "Deploy task is not pending or running", nil)
			return
		}
		util.Error(c, http.StatusInternalServerError, apierr.TASK_CANCEL_FAILED, "Failed to cancel task", nil)
		return
	}
	util.Accepted(c, gin.H{"task_id": id, "status": model.TaskCanceled})
}

// AnalyzeDeployTask says what the console recognises in a failed deploy's log.
func (h *Handler) AnalyzeDeployTask(c *gin.Context) {
	row, ok := h.loadTask(c)
	if !ok {
		return
	}
	logText, _ := util.TailFileInDir(row.LogFile, 500, h.Config.Deploy.LogDir)
	util.OK(c, task.AnalyzeFailureLog(row.CurrentStage, logText))
}

// deployTaskError answers a deploy that could not be started.
func (h *Handler) deployTaskError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, task.ErrProjectBusy):
		util.Error(c, http.StatusConflict, apierr.PROJECT_DEPLOY_RUNNING, "Project already has a running deploy task", nil)
	case errors.Is(err, task.ErrMissingRollback):
		util.Error(c, http.StatusUnprocessableEntity, apierr.ROLLBACK_CMD_REQUIRED, "Project rollback_cmd is empty", nil)
	case errors.Is(err, task.ErrServiceShuttingDown):
		util.Error(c, http.StatusServiceUnavailable, apierr.SERVICE_SHUTTING_DOWN, "Service is shutting down", nil)
	default:
		util.Error(c, http.StatusInternalServerError, apierr.DEPLOY_TASK_CREATE_FAILED, "Failed to create deploy task", err.Error())
	}
}

// loadTask reads the task a request is about.
func (h *Handler) loadTask(c *gin.Context) (model.DeployTask, bool) {
	id, ok := parseUintParam(c, "task_id")
	if !ok {
		return model.DeployTask{}, false
	}
	row, err := h.Tasks.LoadTask(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.DEPLOY_TASK_NOT_FOUND, "Deploy task not found", nil)
		return model.DeployTask{}, false
	}
	return *row, true
}

// maskTasks masks the project each task carries.
//
// A task holds no secret of its own; the project it belongs to does, and a
// list of deploys is not a reason to hand that secret out.
func maskTasks(tasks []model.DeployTask) []model.DeployTask {
	out := make([]model.DeployTask, len(tasks))
	for i, task := range tasks {
		out[i] = maskTask(task)
	}
	return out
}

// maskTask masks the project a task carries.
func maskTask(task model.DeployTask) model.DeployTask {
	if task.Project != nil {
		masked := appproject.MaskProject(*task.Project)
		task.Project = &masked
	}
	return task
}
