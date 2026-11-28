package project

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// TestCreateProjectFillsInTheDefaults checks the two defaults a client may
// leave out: the provider and the branch to deploy.
func TestCreateProjectFillsInTheDefaults(t *testing.T) {
	svc := newTestService(t)
	project := model.Project{Name: "app", ProjectKey: "app", AppDir: "/data/app"}
	if err := svc.CreateProject(context.Background(), &project); err != nil {
		t.Fatal(err)
	}
	if project.GitProvider != model.GitProviderGitee {
		t.Fatalf("expected the gitee default, got %q", project.GitProvider)
	}
	if project.Branch != "main" {
		t.Fatalf("expected the main default, got %q", project.Branch)
	}
}

// TestCreateProjectRefusesWhatTheRulesRefuse checks that the rules are
// applied on the way in, and that the refusal carries the rule's own words.
func TestCreateProjectRefusesWhatTheRulesRefuse(t *testing.T) {
	cases := []struct {
		name    string
		project model.Project
		want    string
	}{
		{"no name", model.Project{ProjectKey: "k", GitProvider: model.GitProviderGitee, Branch: "main", AppDir: "/data/k"}, "name is required"},
		{"no key", model.Project{Name: "n", GitProvider: model.GitProviderGitee, Branch: "main", AppDir: "/data/k"}, "project_key is required"},
		{"bad provider", model.Project{Name: "n", ProjectKey: "k", GitProvider: "gitlab", Branch: "main", AppDir: "/data/k"}, "git_provider must be gitee or github"},
		{"no dir", model.Project{Name: "n", ProjectKey: "k", GitProvider: model.GitProviderGitee, Branch: "main"}, "app_dir is required"},
		{"relative dir", model.Project{Name: "n", ProjectKey: "k", GitProvider: model.GitProviderGitee, Branch: "main", AppDir: "relative/path"}, "app_dir must be an absolute path"},
		{"blank branch", model.Project{Name: "n", ProjectKey: "k", GitProvider: model.GitProviderGitee, Branch: "  ", AppDir: "/data/k"}, "branch is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)
			project := tc.project
			err := svc.CreateProject(context.Background(), &project)
			if err == nil {
				t.Fatalf("expected the project to be refused")
			}
			if err.Error() != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, err.Error())
			}
			var invalid *InvalidProjectError
			if !errors.As(err, &invalid) {
				t.Fatalf("expected an InvalidProjectError, got %T", err)
			}
			// Nothing may be written when the project is refused.
			assertRowCount(t, svc.DB, &model.Project{}, "id = ?", 0, project.ID)
		})
	}
}

// TestUpdateProjectWritesOnlyTheNamedFields checks that a patch writes the
// fields it names and leaves the rest alone.
func TestUpdateProjectWritesOnlyTheNamedFields(t *testing.T) {
	svc := newTestService(t)
	project := newTestProject(t, svc, "app")

	updated, err := svc.UpdateProject(context.Background(), &project, map[string]interface{}{
		"name":  "renamed",
		"field": "not a project field",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "renamed" {
		t.Fatalf("expected the name to change, got %q", updated.Name)
	}
	if updated.ProjectKey != "app" {
		t.Fatalf("expected the key to be untouched, got %q", updated.ProjectKey)
	}
}

// TestUpdateProjectRefusesAnInvalidPipeline checks that a pipeline that could
// not run is refused, and that the refusal leaves the stored pipeline alone.
func TestUpdateProjectRefusesAnInvalidPipeline(t *testing.T) {
	svc := newTestService(t)
	project := newTestProject(t, svc, "app")
	stored := []model.ProjectStage{{
		Name:    "build",
		Type:    model.ProjectStageTypeCommand,
		Enabled: true,
		Config:  testStageConfig(model.CommandStageConfig{Command: "make"}),
	}}
	project.Stages = stored
	if err := svc.DB.Save(&project).Error; err != nil {
		t.Fatal(err)
	}

	_, err := svc.UpdateProject(context.Background(), &project, map[string]interface{}{
		"deploy_stages": []map[string]interface{}{{
			"name":    "build",
			"type":    model.ProjectStageTypeCommand,
			"enabled": true,
			"config":  map[string]interface{}{},
		}},
	})
	if err == nil {
		t.Fatalf("expected the pipeline to be refused")
	}
	var invalid *InvalidProjectError
	if !errors.As(err, &invalid) {
		t.Fatalf("expected an InvalidProjectError, got %T", err)
	}

	var reloaded model.Project
	if err := svc.DB.First(&reloaded, project.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Stages) != 1 || reloaded.Stages[0].Name != "build" {
		t.Fatalf("expected the stored pipeline to be untouched, got %+v", reloaded.Stages)
	}
}

// TestUpdateProjectEmptiesThePipeline checks that an emptied pipeline is
// written as an empty list rather than read as "no change".
func TestUpdateProjectEmptiesThePipeline(t *testing.T) {
	svc := newTestService(t)
	project := newTestProject(t, svc, "app")
	project.Stages = []model.ProjectStage{{
		Name:    "build",
		Type:    model.ProjectStageTypeCommand,
		Enabled: true,
		Config:  testStageConfig(model.CommandStageConfig{Command: "make"}),
	}}
	if err := svc.DB.Save(&project).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.UpdateProject(context.Background(), &project, map[string]interface{}{
		"deploy_stages": []interface{}{},
	}); err != nil {
		t.Fatal(err)
	}

	var reloaded model.Project
	if err := svc.DB.First(&reloaded, project.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Stages) != 0 {
		t.Fatalf("expected the pipeline to be emptied, got %+v", reloaded.Stages)
	}
}

// TestMaskProjectHidesTheSecrets checks that a read of a project does not
// hand over the secrets it holds.
func TestMaskProjectHidesTheSecrets(t *testing.T) {
	project := model.Project{
		WebhookSecret: "supersecretvalue",
		Stages: []model.ProjectStage{{
			Name: "notify",
			Type: model.ProjectStageTypeOutboundWebhook,
			Config: testStageConfig(model.OutboundWebhookStageConfig{
				URL:      "https://hooks.example.com/notify",
				Template: "dingtalk_text",
			}),
		}},
	}
	masked := MaskProject(project)
	if masked.WebhookSecret == project.WebhookSecret {
		t.Fatalf("expected the webhook secret to be masked, got %q", masked.WebhookSecret)
	}
	var cfg model.OutboundWebhookStageConfig
	if err := json.Unmarshal(masked.Stages[0].Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.URL == "https://hooks.example.com/notify" {
		t.Fatalf("expected the outbound webhook URL to be masked, got %q", cfg.URL)
	}
	// The template is not a secret and must survive.
	if cfg.Template != "dingtalk_text" {
		t.Fatalf("expected the template to survive, got %q", cfg.Template)
	}
}

// TestMaskTaskHidesTheProjectSecret checks that a deploy task does not hand
// out the secret of the project it belongs to, and that a task carrying no
// project is left alone.
func TestMaskTaskHidesTheProjectSecret(t *testing.T) {
	project := model.Project{WebhookSecret: "supersecretvalue"}
	task := model.DeployTask{ProjectID: 1, Project: &project}

	masked := MaskTask(task)
	if masked.Project == nil {
		t.Fatal("expected the task to keep its project")
	}
	if masked.Project.WebhookSecret == project.WebhookSecret {
		t.Fatalf("expected the project's webhook secret to be masked, got %q", masked.Project.WebhookSecret)
	}
	// The task itself carries no secret, so it must survive the masking
	// untouched.
	if masked.ID != task.ID || masked.ProjectID != task.ProjectID {
		t.Fatalf("expected the task's own fields to survive, got %+v", masked)
	}

	// A task with no project has nothing to mask, and it must not gain one.
	bare := MaskTask(model.DeployTask{ID: 7})
	if bare.Project != nil {
		t.Fatalf("expected a task without a project to stay without one, got %+v", bare.Project)
	}
	if bare.ID != 7 {
		t.Fatalf("expected the task to survive the masking, got %+v", bare)
	}
}

// TestMaskTasksHidesEveryProjectSecret checks that a list of deploy tasks has
// every project's secret masked, not only the first one's.
func TestMaskTasksHidesEveryProjectSecret(t *testing.T) {
	tasks := []model.DeployTask{
		{ID: 1, Project: &model.Project{WebhookSecret: "firstsecretvalue"}},
		{ID: 2, Project: &model.Project{WebhookSecret: "secondsecretvalue"}},
		{ID: 3},
	}
	masked := MaskTasks(tasks)
	if len(masked) != len(tasks) {
		t.Fatalf("expected %d tasks, got %d", len(tasks), len(masked))
	}
	for i, task := range masked {
		if task.Project == nil {
			if i == 2 {
				continue
			}
			t.Fatalf("expected task %d to keep its project", i)
		}
		if task.Project.WebhookSecret == tasks[i].Project.WebhookSecret {
			t.Fatalf("expected task %d's project secret to be masked, got %q", i, task.Project.WebhookSecret)
		}
	}
}

// TestMaskedOutboundWebhookURLIsPreserved checks that a patch that sends the
// masked URL back does not destroy the real one.
func TestMaskedOutboundWebhookURLIsPreserved(t *testing.T) {
	svc := newTestService(t)
	realURL := "https://hooks.example.com/notify"
	project := newTestProject(t, svc, "app")
	project.Stages = []model.ProjectStage{{
		Name:    "notify",
		Type:    model.ProjectStageTypeOutboundWebhook,
		Enabled: true,
		RunWhen: model.ProjectStageRunWhenAlways,
		Config:  testStageConfig(model.OutboundWebhookStageConfig{URL: realURL, Template: "dingtalk_text"}),
	}}
	if err := svc.DB.Save(&project).Error; err != nil {
		t.Fatal(err)
	}

	masked := MaskProject(project)
	// The client reads the masked project and sends it back. The update runs
	// against the row as it is stored, which still holds the real URL.
	current, err := svc.LoadProject(context.Background(), project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateProject(context.Background(), current, map[string]interface{}{
		"deploy_stages": masked.Stages,
	}); err != nil {
		t.Fatal(err)
	}

	var reloaded model.Project
	if err := svc.DB.First(&reloaded, project.ID).Error; err != nil {
		t.Fatal(err)
	}
	var cfg model.OutboundWebhookStageConfig
	if err := json.Unmarshal(reloaded.Stages[0].Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.URL != realURL {
		t.Fatalf("expected the real URL to be preserved, got %q", cfg.URL)
	}
}

// testStageConfig encodes a stage config the way the API carries it.
func testStageConfig(value interface{}) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
