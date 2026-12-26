package task

import (
	"strconv"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// CommitRange is the range of commits the task is deploying.
//
// A task that was started by a push deploys the commits the push named, so
// the range is the one the push carried. Any other task deploys what is
// checked out on the server, so the range is the commit before HEAD and HEAD
// itself.
//
// The task owns this rule because the task owns the commit ids: they are
// columns of the task's own row, and the row says what the task is
// deploying.
func (s *TaskService) CommitRange(task model.DeployTask) (string, string) {
	if task.TriggerType == model.TriggerWebhook {
		return strings.TrimSpace(task.BeforeCommitID), strings.TrimSpace(task.CommitID)
	}
	return "HEAD^", "HEAD"
}

// CommandEnv is the environment every command stage runs with.
//
// It is injected into every command stage so scripts can locate the project
// checkout and the commit range the task is deploying.
//
// It is the same environment the report capture runs its command with, so a
// capture script and a deploy script see the same task. The report layer
// borrows it through a port rather than importing this package, which is why
// it is a method on the service: the report layer asks for it, and the task
// layer is the one that answers.
func (s *TaskService) CommandEnv(project model.Project, task model.DeployTask) map[string]string {
	base, target := s.CommitRange(task)
	return map[string]string{
		"POSTDARE_TASK_ID":          strconv.FormatUint(task.ID, 10),
		"POSTDARE_TRIGGER_TYPE":     task.TriggerType,
		"POSTDARE_PROJECT_DIR":      project.AppDir,
		"POSTDARE_COMMIT_ID":        target,
		"POSTDARE_BEFORE_COMMIT_ID": base,
		"POSTDARE_BRANCH":           task.Branch,
	}
}
