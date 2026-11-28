package handler

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	appproject "github.com/hellodeveye/postdare-go/internal/app/project"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"github.com/hellodeveye/postdare-go/internal/util"
)

func (h *Handler) GetDeployTaskLogs(c *gin.Context) {
	task, ok := h.loadTask(c)
	if !ok {
		return
	}
	lines := util.ParseLines(c.Query("lines"), h.Config.AppLog.MaxTailLines, h.Config.AppLog.MaxAllowedLines)
	logText, err := util.TailFileInDir(task.LogFile, lines, h.Config.Deploy.LogDir)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.LOG_NOT_FOUND, "Deploy log not found", err.Error())
		return
	}
	util.OK(c, gin.H{"task_id": task.ID, "lines": lines, "log": logText})
}

func (h *Handler) StreamDeployTaskLogs(c *gin.Context) {
	task, ok := h.loadTask(c)
	if !ok {
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	if existing, err := util.TailFileInDir(task.LogFile, 100, h.Config.Deploy.LogDir); err == nil && existing != "" {
		for _, line := range strings.Split(strings.TrimSuffix(existing, "\n"), "\n") {
			c.SSEvent("message", line)
		}
		c.Writer.Flush()
	}
	ch, unsubscribe := h.Hub.Subscribe(sse.DeployTopic(task.ID))
	defer unsubscribe()
	c.Stream(func(w io.Writer) bool {
		select {
		case <-c.Request.Context().Done():
			return false
		case line := <-ch:
			c.SSEvent("message", util.SanitizeLogText(strings.TrimSuffix(line, "\n")))
			return true
		}
	})
}

func (h *Handler) GetProjectAppLogs(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	if projectRow.AppLogPath == "" {
		util.Error(c, http.StatusUnprocessableEntity, apierr.APP_LOG_NOT_CONFIGURED, "Project app_log_path is empty", nil)
		return
	}
	lines := util.ParseLines(c.Query("lines"), h.Config.AppLog.MaxTailLines, h.Config.AppLog.MaxAllowedLines)
	logText, err := tailProjectAppLog(*projectRow, lines)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.APP_LOG_NOT_FOUND, "Application log not found", err.Error())
		return
	}
	util.OK(c, gin.H{"project_id": projectRow.ID, "lines": lines, "log": logText})
}

func (h *Handler) StreamProjectAppLogs(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	if projectRow.AppLogPath == "" {
		util.Error(c, http.StatusUnprocessableEntity, apierr.APP_LOG_NOT_CONFIGURED, "Project app_log_path is empty", nil)
		return
	}
	appLogPath, err := appproject.SafeProjectAppLogPath(*projectRow)
	if err != nil {
		util.Error(c, http.StatusUnprocessableEntity, apierr.INVALID_APP_LOG_PATH, err.Error(), nil)
		return
	}
	if _, err := os.Stat(appLogPath); err != nil {
		util.Error(c, http.StatusNotFound, apierr.APP_LOG_NOT_FOUND, "Application log not found", err.Error())
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "tail", "-n", "100", "-F", appLogPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.APP_LOG_STREAM_FAILED, "Failed to stream application log", err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.APP_LOG_STREAM_FAILED, "Failed to stream application log", err.Error())
		return
	}
	scanner := bufio.NewScanner(stdout)
	c.Stream(func(w io.Writer) bool {
		if !scanner.Scan() {
			return false
		}
		c.SSEvent("message", util.SanitizeLogText(scanner.Text()))
		return true
	})
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func tailProjectAppLog(projectRow model.Project, lines int) (string, error) {
	path, err := appproject.SafeProjectAppLogPath(projectRow)
	if err != nil {
		return "", err
	}
	return util.TailFile(path, lines)
}
