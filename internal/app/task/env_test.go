package task

import (
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// The commit range a task covers is the task's own rule: a task started by a
// push deploys the commits the push named, and any other task deploys what
// is checked out on the server.
func TestCommitRangeFollowsTheTrigger(t *testing.T) {
	svc := newTestService(t)

	base, target := svc.CommitRange(model.DeployTask{
		TriggerType:    model.TriggerWebhook,
		CommitID:       "aaaaaaa",
		BeforeCommitID: "bbbbbbb",
	})
	if base != "bbbbbbb" || target != "aaaaaaa" {
		t.Fatalf("expected the push's own commits, got %q..%q", base, target)
	}

	base, target = svc.CommitRange(model.DeployTask{TriggerType: model.TriggerManual})
	if base != "HEAD^" || target != "HEAD" {
		t.Fatalf("expected the checked-out commits, got %q..%q", base, target)
	}
}

// The environment a command stage runs with names the task, the trigger, the
// project directory and the commit range -- so a script can find the checkout
// and the range it is deploying.
func TestCommandEnvNamesTheTaskAndTheRange(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{AppDir: "/data/app"}

	env := svc.CommandEnv(project, model.DeployTask{
		ID:             42,
		TriggerType:    model.TriggerWebhook,
		CommitID:       "aaaaaaa",
		BeforeCommitID: "bbbbbbb",
	})
	if env["POSTDARE_TASK_ID"] != "42" {
		t.Fatalf("expected the task id in the environment, got %q", env["POSTDARE_TASK_ID"])
	}
	if env["POSTDARE_TRIGGER_TYPE"] != model.TriggerWebhook {
		t.Fatalf("expected the trigger type in the environment, got %q", env["POSTDARE_TRIGGER_TYPE"])
	}
	if env["POSTDARE_PROJECT_DIR"] != "/data/app" {
		t.Fatalf("expected the project directory in the environment, got %q", env["POSTDARE_PROJECT_DIR"])
	}
	if env["POSTDARE_COMMIT_ID"] != "aaaaaaa" || env["POSTDARE_BEFORE_COMMIT_ID"] != "bbbbbbb" {
		t.Fatalf("expected the commit range in the environment, got %q..%q", env["POSTDARE_BEFORE_COMMIT_ID"], env["POSTDARE_COMMIT_ID"])
	}
}
