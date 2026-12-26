package task

import (
	"context"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// seedTasks writes two projects and three tasks, so a listing has something
// to filter and a detail has something to load.
func seedTasks(t *testing.T, svc *TaskService) {
	t.Helper()
	projectA := model.Project{Name: "app", ProjectKey: "app", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&projectA).Error; err != nil {
		t.Fatal(err)
	}
	projectB := model.Project{Name: "other", ProjectKey: "other", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&projectB).Error; err != nil {
		t.Fatal(err)
	}
	tasks := []model.DeployTask{
		{ProjectID: projectA.ID, TriggerType: model.TriggerManual, GitProvider: projectA.GitProvider, Branch: projectA.Branch, Status: model.TaskSuccess},
		{ProjectID: projectA.ID, TriggerType: model.TriggerRollback, GitProvider: projectA.GitProvider, Branch: projectA.Branch, Status: model.TaskFailed},
		{ProjectID: projectB.ID, TriggerType: model.TriggerManual, GitProvider: projectB.GitProvider, Branch: projectB.Branch, Status: model.TaskRunning},
	}
	if err := svc.DB.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	// A stage on the first task, so a detail load has something to preload.
	stage := model.DeployTaskStage{TaskID: tasks[0].ID, Name: "build", Status: model.StageSuccess}
	if err := svc.DB.Create(&stage).Error; err != nil {
		t.Fatal(err)
	}
}

// A listing carries the project each task belongs to, because a task without
// its project is a row of ids that means nothing on a screen.
func TestListTasksPreloadsTheProject(t *testing.T) {
	svc := newTestService(t)
	seedTasks(t, svc)

	page, err := svc.ListTasks(context.Background(), TaskFilter{}, "created_at desc", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 {
		t.Fatalf("expected 3 tasks, got %d", page.Total)
	}
	if len(page.Tasks) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(page.Tasks))
	}
	for _, row := range page.Tasks {
		if row.Project == nil {
			t.Fatalf("task %d was returned without its project", row.ID)
		}
	}
}

// The filter narrows the listing by project and by status, and the total
// counts what the filter matched rather than everything.
func TestListTasksFiltersByProjectAndStatus(t *testing.T) {
	svc := newTestService(t)
	seedTasks(t, svc)

	byProject, err := svc.ListTasks(context.Background(), TaskFilter{ProjectID: "1"}, "created_at desc", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if byProject.Total != 2 || len(byProject.Tasks) != 2 {
		t.Fatalf("expected 2 tasks for the project, got %d (total %d)", len(byProject.Tasks), byProject.Total)
	}

	byStatus, err := svc.ListTasks(context.Background(), TaskFilter{Status: model.TaskRunning}, "created_at desc", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if byStatus.Total != 1 || len(byStatus.Tasks) != 1 {
		t.Fatalf("expected 1 running task, got %d (total %d)", len(byStatus.Tasks), byStatus.Total)
	}

	both, err := svc.ListTasks(context.Background(), TaskFilter{ProjectID: "1", Status: model.TaskSuccess}, "created_at desc", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if both.Total != 1 || len(both.Tasks) != 1 {
		t.Fatalf("expected 1 task for both filters, got %d (total %d)", len(both.Tasks), both.Total)
	}
}

// The detail load carries the stages the task ran, and the project it belongs
// to. A task's own answer names both.
func TestLoadTaskCarriesTheStagesAndTheProject(t *testing.T) {
	svc := newTestService(t)
	seedTasks(t, svc)

	row, err := svc.LoadTask(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if row.Project == nil {
		t.Fatal("the task was loaded without its project")
	}
	if len(row.Stages) != 1 || row.Stages[0].Name != "build" {
		t.Fatalf("expected the task's stage to be loaded, got %+v", row.Stages)
	}
}

// A task that is not there answers ErrTaskNotFound, so the caller can tell it
// from a database that could not be read.
func TestLoadTaskReportsAMissingTask(t *testing.T) {
	svc := newTestService(t)

	if _, err := svc.LoadTask(context.Background(), 404); err != ErrTaskNotFound {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
}

// The stages come back in the order they ran.
func TestLoadTaskStagesKeepsTheOrder(t *testing.T) {
	svc := newTestService(t)
	seedTasks(t, svc)

	stages := []model.DeployTaskStage{
		{TaskID: 1, Name: "checkout", Status: model.StageSuccess},
		{TaskID: 1, Name: "build", Status: model.StageSuccess},
		{TaskID: 1, Name: "ship", Status: model.StageFailed},
	}
	if err := svc.DB.Create(&stages).Error; err != nil {
		t.Fatal(err)
	}

	loaded, err := svc.LoadTaskStages(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 4 {
		t.Fatalf("expected 4 stages, got %d", len(loaded))
	}
	if loaded[0].Name != "build" || loaded[3].Name != "ship" {
		t.Fatalf("expected the stages in the order they ran, got %+v", loaded)
	}
}

// A task that is not there has no stages, and that is not an error.
func TestLoadTaskStagesOfAMissingTaskIsEmpty(t *testing.T) {
	svc := newTestService(t)

	stages, err := svc.LoadTaskStages(context.Background(), 404)
	if err != nil {
		t.Fatal(err)
	}
	if len(stages) != 0 {
		t.Fatalf("expected no stages, got %d", len(stages))
	}
}

// One project has one live task at a time: a second deploy for a project
// whose task is still running is refused.
func TestCreateDeployTaskRefusesASecondLiveTask(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{Name: "app", ProjectKey: "app", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	live := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskRunning}
	if err := svc.DB.Create(&live).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "", nil); err != ErrProjectBusy {
		t.Fatalf("expected ErrProjectBusy, got %v", err)
	}
}

// A project with no live task may be deployed again.
func TestCreateDeployTaskAllowsANewLiveTask(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{Name: "app", ProjectKey: "app", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	finished := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess}
	if err := svc.DB.Create(&finished).Error; err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != model.TaskPending {
		t.Fatalf("expected a pending task, got %s", created.Status)
	}
	_ = svc.Shutdown(context.Background())
}

// A rollback for a project with no rollback command is refused before a task
// is filed: there is nothing to run.
func TestCreateDeployTaskRefusesARollbackWithoutACommand(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{Name: "app", ProjectKey: "app", GitProvider: model.GitProviderGitHub, Branch: "main", AppDir: t.TempDir()}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CreateDeployTask(context.Background(), project, model.TriggerRollback, "", nil); err != ErrMissingRollback {
		t.Fatalf("expected ErrMissingRollback, got %v", err)
	}
}

// A task that was in flight when the server stopped is failed, so the console
// does not keep showing it as running.
func TestReconcileInterruptedTasksFailsTheLiveOnes(t *testing.T) {
	svc := newTestService(t)
	tasks := []model.DeployTask{
		{ProjectID: 1, TriggerType: model.TriggerManual, Status: model.TaskRunning},
		{ProjectID: 1, TriggerType: model.TriggerManual, Status: model.TaskPending},
		{ProjectID: 1, TriggerType: model.TriggerManual, Status: model.TaskSuccess},
	}
	if err := svc.DB.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.ReconcileInterruptedTasks(); err != nil {
		t.Fatal(err)
	}
	var running, pending, success int64
	if err := svc.DB.Model(&model.DeployTask{}).Where("status = ?", model.TaskFailed).Count(&running).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&model.DeployTask{}).Where("status = ?", model.TaskPending).Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&model.DeployTask{}).Where("status = ?", model.TaskSuccess).Count(&success).Error; err != nil {
		t.Fatal(err)
	}
	if running != 2 || pending != 0 || success != 1 {
		t.Fatalf("expected the live tasks to fail and the finished one to stand, got %d failed, %d pending, %d success", running, pending, success)
	}
}
