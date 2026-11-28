package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// TestDeleteProjectRefusesWhileATaskIsRunning checks that a project that is
// still deploying is not retired underneath the deployment.
func TestDeleteProjectRefusesWhileATaskIsRunning(t *testing.T) {
	svc := newTestService(t)
	project := newTestProject(t, svc, "app")
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskRunning}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	stage := model.DeployTaskStage{TaskID: task.ID, Name: "deploy", Status: model.StageRunning}
	if err := svc.DB.Create(&stage).Error; err != nil {
		t.Fatal(err)
	}
	eventProjectID := project.ID
	event := model.WebhookEvent{Provider: model.GitProviderGitHub, ProjectID: &eventProjectID, ProjectKey: project.ProjectKey}
	if err := svc.DB.Create(&event).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.DeleteProject(context.Background(), project.ID); err != ErrProjectHasActiveTask {
		t.Fatalf("expected ErrProjectHasActiveTask, got %v", err)
	}

	// Nothing may be touched: the refusal has to leave the whole project as
	// it was, not half of it cleaned up.
	assertRowCount(t, svc.DB, &model.Project{}, "id = ?", 1, project.ID)
	assertRowCount(t, svc.DB, &model.DeployTask{}, "id = ?", 1, task.ID)
	assertRowCount(t, svc.DB, &model.DeployTaskStage{}, "id = ?", 1, stage.ID)
	assertRowCount(t, svc.DB, &model.WebhookEvent{}, "id = ?", 1, event.ID)
}

// TestDeleteProjectAnswersNotFoundForAMissingProject checks that deleting a
// project that is not there is answered as such rather than as a failure.
func TestDeleteProjectAnswersNotFoundForAMissingProject(t *testing.T) {
	svc := newTestService(t)
	if err := svc.DeleteProject(context.Background(), 404); err != ErrProjectNotFound {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
}

// TestDeleteProjectCascadesRelatedRecordsAndKeepsLogFile checks what goes
// with a retired project and what stays behind.
//
// The deploy history goes with the project. The board does not: it keeps its
// issues and simply loses the link to the project that was serving them,
// because work is not undone by retiring the service that shipped it.
func TestDeleteProjectCascadesRelatedRecordsAndKeepsLogFile(t *testing.T) {
	svc := newTestService(t)
	project := newTestProject(t, svc, "app")
	otherProject := newTestProject(t, svc, "other")
	logFile := filepath.Join(t.TempDir(), "deploy.log")
	if err := os.WriteFile(logFile, []byte("deploy output\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tasks := []model.DeployTask{
		{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: logFile},
		{ProjectID: project.ID, TriggerType: model.TriggerRollback, Status: model.TaskFailed},
		{ProjectID: otherProject.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess},
	}
	if err := svc.DB.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	taskA, taskB, otherTask := tasks[0], tasks[1], tasks[2]
	reports := []model.Report{
		{Type: model.ReportTypeAIReview, ProjectID: project.ID, TaskID: taskA.ID, Status: model.ReportSuccess},
		{Type: model.ReportTypeAIReview, ProjectID: otherProject.ID, TaskID: otherTask.ID, Status: model.ReportSuccess},
	}
	if err := svc.DB.Create(&reports).Error; err != nil {
		t.Fatal(err)
	}

	stages := []model.DeployTaskStage{
		{TaskID: taskA.ID, Name: "build", Status: model.StageSuccess},
		{TaskID: taskB.ID, Name: "rollback", Status: model.StageFailed},
		{TaskID: otherTask.ID, Name: "build", Status: model.StageSuccess},
	}
	if err := svc.DB.Create(&stages).Error; err != nil {
		t.Fatal(err)
	}
	projectID := project.ID
	otherProjectID := otherProject.ID
	events := []model.WebhookEvent{
		{Provider: model.GitProviderGitHub, ProjectID: &projectID, ProjectKey: project.ProjectKey},
		{Provider: model.GitProviderGitee, ProjectKey: project.ProjectKey},
		{Provider: model.GitProviderGitHub, ProjectID: &otherProjectID, ProjectKey: otherProject.ProjectKey},
	}
	if err := svc.DB.Create(&events).Error; err != nil {
		t.Fatal(err)
	}

	// A board that points at the project keeps its issues and loses the link.
	board := model.Board{Name: "ENG board", Key: "ENG", ProjectID: &projectID}
	if err := svc.DB.Create(&board).Error; err != nil {
		t.Fatal(err)
	}
	issue := model.Issue{BoardID: board.ID, Number: 1, Title: "ship it", Status: model.IssueTodo, Position: "a"}
	if err := svc.DB.Create(&issue).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.DeleteProject(context.Background(), project.ID); err != nil {
		t.Fatal(err)
	}

	assertRowCount(t, svc.DB, &model.Project{}, "id = ?", 0, project.ID)
	assertRowCount(t, svc.DB, &model.Project{}, "id = ?", 1, otherProject.ID)
	assertRowCount(t, svc.DB, &model.DeployTask{}, "project_id = ?", 0, project.ID)
	assertRowCount(t, svc.DB, &model.DeployTask{}, "project_id = ?", 1, otherProject.ID)
	assertRowCount(t, svc.DB, &model.DeployTaskStage{}, "task_id IN ?", 0, []uint64{taskA.ID, taskB.ID})
	assertRowCount(t, svc.DB, &model.DeployTaskStage{}, "task_id = ?", 1, otherTask.ID)
	assertRowCount(t, svc.DB, &model.Report{}, "project_id = ?", 0, project.ID)
	assertRowCount(t, svc.DB, &model.Report{}, "project_id = ?", 1, otherProject.ID)
	assertRowCount(t, svc.DB, &model.WebhookEvent{}, "project_id = ? OR project_key = ?", 0, project.ID, project.ProjectKey)
	assertRowCount(t, svc.DB, &model.WebhookEvent{}, "project_id = ? OR project_key = ?", 1, otherProject.ID, otherProject.ProjectKey)

	// The board survives, and so do the issues on it.
	var keptBoard model.Board
	if err := svc.DB.First(&keptBoard, board.ID).Error; err != nil {
		t.Fatal(err)
	}
	if keptBoard.ProjectID != nil {
		t.Fatalf("expected the board to lose its project link, got %v", *keptBoard.ProjectID)
	}
	assertRowCount(t, svc.DB, &model.Issue{}, "id = ?", 1, issue.ID)

	// The physical deploy log stays on disk: it belongs to the machine, not
	// to the row that pointed at it.
	if _, err := os.Stat(logFile); err != nil {
		t.Fatalf("expected physical deploy log file to remain, got %v", err)
	}
}
