package task

import (
	"context"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/webhook"
)

// createTestProject writes a deployable project and returns it.
func createTestProject(t *testing.T, svc *TaskService) model.Project {
	t.Helper()
	project := model.Project{Name: "app", ProjectKey: "app", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

// A manual deploy with an explicit branch override deploys that branch, not the
// project default.
func TestCreateDeployTaskUsesBranchOverride(t *testing.T) {
	svc := newTestService(t)
	project := createTestProject(t, svc)

	task, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "release/2.0", nil)
	if err != nil {
		t.Fatalf("CreateDeployTask error: %v", err)
	}
	if task.Branch != "release/2.0" {
		t.Fatalf("expected branch release/2.0, got %q", task.Branch)
	}
}

// A manual deploy without an override falls back to the project default branch.
func TestCreateDeployTaskFallsBackToProjectBranch(t *testing.T) {
	svc := newTestService(t)
	project := createTestProject(t, svc)

	task, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "", nil)
	if err != nil {
		t.Fatalf("CreateDeployTask error: %v", err)
	}
	if task.Branch != "main" {
		t.Fatalf("expected branch main, got %q", task.Branch)
	}
}

// A webhook push names its own branch and that branch wins, even when a manual
// override is passed -- the webhook's event is the truth about what fired.
func TestCreateDeployTaskWebhookBranchWins(t *testing.T) {
	svc := newTestService(t)
	project := createTestProject(t, svc)

	ev := &webhook.Event{
		Provider:       webhook.GitProviderGitHub,
		Branch:         "feature/from-push",
		CommitID:       "abc123",
		BeforeCommitID: "def456",
	}
	task, err := svc.CreateDeployTask(context.Background(), project, model.TriggerWebhook, "release/2.0", ev)
	if err != nil {
		t.Fatalf("CreateDeployTask error: %v", err)
	}
	if task.Branch != "feature/from-push" {
		t.Fatalf("expected branch feature/from-push, got %q", task.Branch)
	}
}

// The task row carries the branch into the command environment, so a deploy
// script can checkout the branch the operator picked.
func TestCommandEnvCarriesBranch(t *testing.T) {
	svc := newTestService(t)
	project := createTestProject(t, svc)

	task, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "hotfix/1.2", nil)
	if err != nil {
		t.Fatalf("CreateDeployTask error: %v", err)
	}
	env := svc.CommandEnv(project, *task)
	if env["POSTDARE_BRANCH"] != "hotfix/1.2" {
		t.Fatalf("expected POSTDARE_BRANCH=hotfix/1.2, got %q", env["POSTDARE_BRANCH"])
	}
}
