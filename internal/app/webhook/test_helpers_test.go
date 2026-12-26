package webhook

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/model"
	protocol "github.com/hellodeveye/postdare-go/internal/webhook"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// fakeDeployer stands in for the deploy pipeline, so a test can ask what a
// push would have deployed without running anything.
type fakeDeployer struct {
	Task       *model.DeployTask
	Err        error
	Calls      int
	Project    model.Project
	Trigger    string
	Event      *protocol.Event
}

// CreateDeployTask records the call and hands back what the test set up.
func (f *fakeDeployer) CreateDeployTask(ctx context.Context, project model.Project, triggerType string, branchOverride string, ev *protocol.Event) (*model.DeployTask, error) {
	f.Calls++
	f.Project = project
	f.Trigger = triggerType
	f.Event = ev
	if f.Err != nil {
		return nil, f.Err
	}
	return f.Task, nil
}

// webhookFixture is the application layer over a database and a stand-in for
// the deploy pipeline.
type webhookFixture struct {
	*WebhookService
	Deploys *fakeDeployer
}

// newTestService builds the application layer over a fresh database.
func newTestService(t *testing.T) *webhookFixture {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Project{}, &model.DeployTask{}, &model.WebhookEvent{}); err != nil {
		t.Fatal(err)
	}
	deploys := &fakeDeployer{Task: &model.DeployTask{ID: 7, Status: model.TaskPending}}
	return &webhookFixture{WebhookService: New(database, zap.NewNop(), deploys), Deploys: deploys}
}

// newProject files a project the pushes can be addressed to.
func newProject(t *testing.T, svc *webhookFixture, key string, provider string, secret string, branch string, autoDeploy bool) model.Project {
	t.Helper()
	project := model.Project{
		Name:              key + " project",
		ProjectKey:        key,
		GitProvider:       provider,
		Branch:            branch,
		AppDir:            "/tmp/" + key,
		WebhookSecret:     secret,
		AutoDeployEnabled: autoDeploy,
	}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

// pushEvent is a push the protocol layer would have parsed.
func pushEvent(branch string) *protocol.Event {
	return &protocol.Event{
		Provider:       protocol.GitProviderGitHub,
		EventType:      "push",
		Branch:         branch,
		CommitID:       "abc123",
		BeforeCommitID: "def456",
		CommitMessage:  "feat: a push",
		CommitAuthor:   "Probe",
		DeliveryID:     "delivery-1",
	}
}
