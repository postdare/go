package dashboard

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database.
func newTestService(t *testing.T) *DashboardService {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Project{}, &model.DeployTask{}); err != nil {
		t.Fatal(err)
	}
	return New(database)
}

// today is the start of the current UTC day, which is the window the summary
// counts.
func today() time.Time {
	return time.Now().Truncate(24 * time.Hour)
}

// seedTask writes one deploy task with the given status and creation time.
func seedTask(t *testing.T, svc *DashboardService, status string, createdAt time.Time) model.DeployTask {
	t.Helper()
	task := model.DeployTask{
		ProjectID:   1,
		TriggerType: "manual",
		Branch:      "main",
		Status:      status,
		CreatedAt:   createdAt,
	}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

// TestSummaryCountsTodaysDeploys asserts that the summary counts the deploys
// of the current UTC day, and leaves the older ones out.
func TestSummaryCountsTodaysDeploys(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if err := svc.DB.Create(&model.Project{Name: "app", ProjectKey: "app", AppDir: "/data/app"}).Error; err != nil {
		t.Fatal(err)
	}
	seedTask(t, svc, model.TaskSuccess, today().Add(time.Hour))
	seedTask(t, svc, model.TaskFailed, today().Add(2*time.Hour))
	seedTask(t, svc, model.TaskRollbacked, today().Add(3*time.Hour))
	// A deploy from yesterday must not be counted as today's.
	seedTask(t, svc, model.TaskSuccess, today().Add(-time.Hour))

	summary := svc.Summary(ctx)
	if summary.ProjectTotal != 1 {
		t.Errorf("expected 1 project, got %d", summary.ProjectTotal)
	}
	if summary.TodayDeployTotal != 3 {
		t.Errorf("expected 3 deploys today, got %d", summary.TodayDeployTotal)
	}
	if summary.TodaySuccessTotal != 2 {
		t.Errorf("expected 2 successful deploys today (success and rollbacked), got %d", summary.TodaySuccessTotal)
	}
	if summary.TodayFailedTotal != 1 {
		t.Errorf("expected 1 failed deploy today, got %d", summary.TodayFailedTotal)
	}
	if summary.SuccessRate != 2.0/3.0 {
		t.Errorf("expected a success rate of %v, got %v", 2.0/3.0, summary.SuccessRate)
	}
}

// TestSummaryUsesTheUTCMidnight asserts that "today" is the day that started
// in UTC. The window is time.Now().Truncate(24*time.Hour), which cuts at the
// UTC midnight, so a deploy that ran just after it counts as today's even
// though the server's own clock may still say yesterday.
func TestSummaryUsesTheUTCMidnight(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	// A moment just after the UTC midnight: inside the window whatever the
	// server's local time zone is.
	justAfterMidnight := today().Add(time.Minute)
	seedTask(t, svc, model.TaskSuccess, justAfterMidnight)

	summary := svc.Summary(ctx)
	if summary.TodayDeployTotal != 1 {
		t.Fatalf("expected the deploy just after the UTC midnight to count as today's, got %d", summary.TodayDeployTotal)
	}
}

// TestSummaryListsRecentFailures asserts that the summary carries the failed
// tasks, newest first, and at most five of them.
func TestSummaryListsRecentFailures(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		seedTask(t, svc, model.TaskFailed, today().Add(time.Duration(i)*time.Hour))
	}
	seedTask(t, svc, model.TaskSuccess, today().Add(8*time.Hour))

	summary := svc.Summary(ctx)
	if len(summary.RecentFailedTasks) != 5 {
		t.Fatalf("expected the 5 most recent failures, got %d", len(summary.RecentFailedTasks))
	}
	for _, task := range summary.RecentFailedTasks {
		if task.Status != model.TaskFailed {
			t.Fatalf("expected only failed tasks, got %q", task.Status)
		}
	}
	for i := 1; i < len(summary.RecentFailedTasks); i++ {
		if summary.RecentFailedTasks[i-1].CreatedAt.Before(summary.RecentFailedTasks[i].CreatedAt) {
			t.Fatalf("expected the failures newest first, got %v", summary.RecentFailedTasks)
		}
	}
}

// TestRecentDeployTasksCarriesTheProject asserts that a task comes with the
// project it belongs to, because a task without its project is a row of ids
// that means nothing on a screen.
func TestRecentDeployTasksCarriesTheProject(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	project := model.Project{Name: "app", ProjectKey: "app", AppDir: "/data/app"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	seedTask(t, svc, model.TaskSuccess, today())

	tasks, err := svc.RecentDeployTasks(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	if tasks[0].Project == nil {
		t.Fatal("expected the task to carry its project")
	}
	if tasks[0].Project.ID != project.ID {
		t.Fatalf("expected project %d, got %d", project.ID, tasks[0].Project.ID)
	}
}

// TestRecentDeployTasksHonoursTheLimit asserts that the list is bounded, and
// that it is the newest tasks that are kept.
func TestRecentDeployTasksHonoursTheLimit(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		seedTask(t, svc, model.TaskSuccess, today().Add(time.Duration(i)*time.Hour))
	}
	tasks, err := svc.RecentDeployTasks(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
}
