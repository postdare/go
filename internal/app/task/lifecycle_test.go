package task

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
)

func TestCancelTaskReturnsStateErrors(t *testing.T) {
	svc := newTestService(t)
	if err := svc.CancelTask(context.Background(), 999); err != ErrTaskNotFound {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	task := model.DeployTask{ProjectID: 1, TriggerType: model.TriggerManual, Status: model.TaskSuccess}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.CancelTask(context.Background(), task.ID); err != ErrTaskNotCancelable {
		t.Fatalf("expected ErrTaskNotCancelable, got %v", err)
	}
}

func TestShutdownRejectsNewDeployTasks(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{
		Name:        "app",
		ProjectKey:  "app",
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      t.TempDir(),
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateDeployTask(context.Background(), project, model.TriggerManual, "", nil); err != ErrServiceShuttingDown {
		t.Fatalf("expected ErrServiceShuttingDown, got %v", err)
	}
}

func TestStartTaskRegistersCancelBeforeLaunch(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{
		Name:        "app",
		ProjectKey:  "app",
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      t.TempDir(),
		Stages: []model.ProjectStage{
			commandStage("wait", "sleep 2", true),
		},
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, GitProvider: project.GitProvider, Branch: project.Branch, Status: model.TaskPending}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.startTask(task.ID); err != nil {
		t.Fatal(err)
	}
	svc.cancelMu.Lock()
	_, registered := svc.cancels[task.ID]
	svc.cancelMu.Unlock()
	if !registered {
		t.Fatal("task cancel was not registered before launch returned")
	}
	_ = svc.Shutdown(context.Background())
}

func TestCanceledDeployDoesNotSendFailureNotification(t *testing.T) {
	var notifyCalls int32
	notifyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&notifyCalls, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer notifyServer.Close()

	svc := newTestService(t)
	project := model.Project{
		Name:        "app",
		ProjectKey:  "app",
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      t.TempDir(),
		Stages: []model.ProjectStage{
			commandStage("wait", "sleep 30", true),
			outboundWebhookStage("outbound_webhook", notifyServer.URL, model.ProjectStageRunWhenAlways),
		},
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, GitProvider: project.GitProvider, Branch: project.Branch, Status: model.TaskPending}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.startTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if !waitForTaskStatus(t, svc, task.ID, model.TaskRunning, 5*time.Second) {
		t.Fatal("task did not start running")
	}
	if err := svc.CancelTask(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&notifyCalls); got != 0 {
		t.Fatalf("expected no failure notification for canceled task, got %d", got)
	}
}

// waitForTaskStatus waits until the task reaches the wanted status.
//
// The earlier version of this waited in a loop that broke on the status but
// did not say whether it had ever seen it, so a task that never started was
// indistinguishable from one that started late. A test that cannot tell
// "it did not happen" from "it happened" is a test that passes for the
// wrong reason.
func waitForTaskStatus(t *testing.T, svc *TaskService, taskID uint64, status string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var current model.DeployTask
		if err := svc.DB.First(&current, taskID).Error; err == nil && current.Status == status {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

// TestCancelTaskMarksTheRowBeforeStoppingTheCommand pins the ordering that
// keeps a canceled task from reporting itself as failed.
//
// The row is where every other part of the system looks up whether a task
// was canceled. A stage that is killed by a cancellation reads that row to
// decide whether it was canceled or it failed, and a task that failed runs
// its deferred stages -- so a task the operator canceled would send its
// failure notification.
//
// CancelTask therefore has to mark the row canceled BEFORE it stops the
// running command. The other order leaves a window in which the command is
// already dead and the row still says "running", and a stage reading it in
// that window decides the deploy failed.
//
// The test checks the ordering directly instead of waiting for a
// notification that may or may not arrive: it wraps the cancellation the
// task registered, and reads the row at the exact moment the command is
// told to stop. That moment is the one that matters, because it is when a
// killed stage looks the row up.
func TestCancelTaskMarksTheRowBeforeStoppingTheCommand(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{
		Name:        "app",
		ProjectKey:  "app",
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      t.TempDir(),
		Stages: []model.ProjectStage{
			commandStage("wait", "sleep 30", true),
		},
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, GitProvider: project.GitProvider, Branch: project.Branch, Status: model.TaskPending}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.startTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if !waitForTaskStatus(t, svc, task.ID, model.TaskRunning, 5*time.Second) {
		t.Fatal("task did not start running")
	}

	// Wrap the cancellation the task registered, so the row is read at the
	// moment the running command is told to stop.
	//
	// The wrapper is called more than once -- CancelTask stops the command,
	// and Shutdown stops it again on the way out -- so it records only the
	// first call and never blocks. A wrapper that waited for a reader would
	// deadlock the shutdown it is supposed to observe.
	statusAtStop := make(chan string, 1)
	var record sync.Once
	svc.cancelMu.Lock()
	registered := svc.cancels[task.ID]
	if registered == nil {
		svc.cancelMu.Unlock()
		t.Fatal("the task did not register a cancellation")
	}
	svc.cancels[task.ID] = func() {
		record.Do(func() {
			var current model.DeployTask
			status := "unreadable"
			if err := svc.DB.Select("status").First(&current, task.ID).Error; err == nil {
				status = current.Status
			}
			select {
			case statusAtStop <- status:
			default:
			}
		})
		registered()
	}
	svc.cancelMu.Unlock()

	if err := svc.CancelTask(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	if status := <-statusAtStop; status != model.TaskCanceled {
		t.Fatalf("the task row read %q when the running command was told to stop; "+
			"it must already read %q, or a killed stage decides the deploy failed",
			status, model.TaskCanceled)
	}

	var final model.DeployTask
	if err := svc.DB.First(&final, task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if final.Status != model.TaskCanceled {
		t.Fatalf("expected the task to end canceled, got %s", final.Status)
	}
	if final.FailReason != "canceled by user" {
		t.Fatalf("expected the cancel reason to be kept, got %q", final.FailReason)
	}
}

func TestCanceledHealthCheckDoesNotSendFailureNotification(t *testing.T) {
	var notifyCalls int32
	notifyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&notifyCalls, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer notifyServer.Close()

	healthRequestStarted := make(chan struct{})
	var closeStarted sync.Once
	healthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		closeStarted.Do(func() { close(healthRequestStarted) })
		<-r.Context().Done()
	}))
	defer healthServer.Close()

	svc := newTestService(t)
	project := model.Project{
		Name:        "app",
		ProjectKey:  "app",
		GitProvider: model.GitProviderGitHub,
		Branch:      "main",
		AppDir:      t.TempDir(),
		Stages: []model.ProjectStage{
			commandStage("noop", "true", true),
			healthCheckStage("health_check", healthServer.URL, ""),
			outboundWebhookStage("outbound_webhook", notifyServer.URL, model.ProjectStageRunWhenAlways),
		},
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, GitProvider: project.GitProvider, Branch: project.Branch, Status: model.TaskPending}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.startTask(task.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-healthRequestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("health check did not start")
	}
	if err := svc.CancelTask(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&notifyCalls); got != 0 {
		t.Fatalf("expected no failure notification for canceled health check, got %d", got)
	}

	var got model.DeployTask
	if err := svc.DB.First(&got, task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != model.TaskCanceled {
		t.Fatalf("expected canceled task, got %s", got.Status)
	}
}
