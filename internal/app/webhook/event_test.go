package webhook

import (
	"context"
	"errors"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
	protocol "github.com/hellodeveye/postdare-go/internal/webhook"
)

// TestHandlePushStartsADeploy checks the happy path: a push that matches the
// project's provider, branch and auto-deploy setting starts a deploy, and the
// event is recorded as handled.
func TestHandlePushStartsADeploy(t *testing.T) {
	svc := newTestService(t)
	project := newProject(t, svc, "gh-proj", model.GitProviderGitHub, "secret", "main", true)

	decision, err := svc.HandlePush(context.Background(), Incoming{
		Provider:   model.GitProviderGitHub,
		ProjectKey: "gh-proj",
		Body:       []byte(`{"ref":"refs/heads/main"}`),
		Event:      pushEvent("main"),
		Verify:     func(secret string) bool { return true },
	})
	if err != nil {
		t.Fatalf("HandlePush returned error: %v", err)
	}
	if !decision.Handled {
		t.Fatalf("expected the push to be handled, got ignored: %s", decision.IgnoredReason)
	}
	if decision.Task == nil || decision.Task.ID != 7 {
		t.Fatalf("expected the deploy task, got %+v", decision.Task)
	}
	if svc.Deploys.Trigger != model.TriggerWebhook {
		t.Fatalf("trigger = %q, want %q", svc.Deploys.Trigger, model.TriggerWebhook)
	}

	// The event is recorded, and it is recorded as handled.
	var events []model.WebhookEvent
	if err := svc.DB.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 recorded event, got %d", len(events))
	}
	event := events[0]
	if !event.Handled {
		t.Fatalf("expected the recorded event to be handled")
	}
	if event.IgnoredReason != "" {
		t.Fatalf("expected no ignored reason, got %q", event.IgnoredReason)
	}
	if !event.SignatureValid {
		t.Fatalf("expected the recorded event to keep the signature verdict")
	}
	if event.ProjectID == nil || *event.ProjectID != project.ID {
		t.Fatalf("expected the event to point at the project, got %+v", event.ProjectID)
	}
	if event.DeliveryID != "delivery-1" || event.CommitID != "abc123" {
		t.Fatalf("expected the commit fields to be kept, got %+v", event)
	}
}

// TestHandlePushRecordsTheReasonItDidNothing checks every branch that
// refuses a push: each records the event and says why.
func TestHandlePushRecordsTheReasonItDidNothing(t *testing.T) {
	tests := []struct {
		name       string
		provider   string
		projectKey string
		// signatureValid is what the verifier answers when it is asked.
		signatureValid bool
		eventType      string
		branch         string
		wantReason     string
		// wantSignatureValid is what ends up on the recorded event. It
		// differs from signatureValid for a project that is not there:
		// there is no secret to check against, so the verdict is false
		// however good the signature was.
		wantSignatureValid bool
	}{
		{
			name:               "project not found",
			provider:           model.GitProviderGitHub,
			projectKey:         "no-such-project",
			signatureValid:     true,
			eventType:          "push",
			branch:             "main",
			wantReason:         "project not found",
			wantSignatureValid: false,
		},
		{
			name:           "provider mismatch",
			provider:       model.GitProviderGitHub,
			projectKey:     "gitee-proj",
			signatureValid: true,
			eventType:      "push",
			branch:         "main",
			wantReason:         "project git_provider mismatch",
			wantSignatureValid: true,
		},
		{
			name:           "invalid signature",
			provider:       model.GitProviderGitHub,
			projectKey:     "gh-proj",
			signatureValid: false,
			eventType:      "push",
			branch:         "main",
			wantReason:         "invalid webhook signature or token",
			wantSignatureValid: false,
		},
		{
			name:           "unsupported event type",
			provider:       model.GitProviderGitHub,
			projectKey:     "gh-proj",
			signatureValid: true,
			eventType:      "issues",
			branch:         "main",
			wantReason:         "unsupported event type",
			wantSignatureValid: true,
		},
		{
			name:           "auto deploy disabled",
			provider:       model.GitProviderGitHub,
			projectKey:     "noauto-proj",
			signatureValid: true,
			eventType:      "push",
			branch:         "main",
			wantReason:         "auto deploy disabled",
			wantSignatureValid: true,
		},
		{
			name:           "branch mismatch",
			provider:       model.GitProviderGitHub,
			projectKey:     "branch-proj",
			signatureValid: true,
			eventType:      "push",
			branch:         "main",
			wantReason:         "branch mismatch",
			wantSignatureValid: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestService(t)
			newProject(t, svc, "gh-proj", model.GitProviderGitHub, "secret", "main", true)
			newProject(t, svc, "gitee-proj", model.GitProviderGitee, "secret", "main", true)
			newProject(t, svc, "noauto-proj", model.GitProviderGitHub, "secret", "main", false)
			newProject(t, svc, "branch-proj", model.GitProviderGitHub, "secret", "release", true)

			event := pushEvent(tt.branch)
			event.EventType = tt.eventType

			decision, err := svc.HandlePush(context.Background(), Incoming{
				Provider:   tt.provider,
				ProjectKey: tt.projectKey,
				Body:       []byte(`{"ref":"refs/heads/main"}`),
				Event:      event,
				Verify:     func(secret string) bool { return tt.signatureValid },
			})
			if err != nil {
				t.Fatalf("HandlePush returned error: %v", err)
			}
			if decision.Handled {
				t.Fatalf("expected the push to be ignored")
			}
			if decision.IgnoredReason != tt.wantReason {
				t.Fatalf("ignored reason = %q, want %q", decision.IgnoredReason, tt.wantReason)
			}
			if svc.Deploys.Calls != 0 {
				t.Fatalf("expected no deploy to be started, got %d calls", svc.Deploys.Calls)
			}

			// The event is still recorded, so the refusal can be read back.
			var events []model.WebhookEvent
			if err := svc.DB.Find(&events).Error; err != nil {
				t.Fatal(err)
			}
			if len(events) != 1 {
				t.Fatalf("expected 1 recorded event, got %d", len(events))
			}
			if events[0].IgnoredReason != tt.wantReason {
				t.Fatalf("recorded ignored reason = %q, want %q", events[0].IgnoredReason, tt.wantReason)
			}
			if events[0].Handled {
				t.Fatalf("expected the recorded event not to be handled")
			}
			if events[0].SignatureValid != tt.wantSignatureValid {
				t.Fatalf("recorded signature verdict = %v, want %v", events[0].SignatureValid, tt.wantSignatureValid)
			}
		})
	}
}

// TestHandlePushRecordsADeployFailure checks that a push that could not start
// a deploy is still recorded, with the reason it failed.
func TestHandlePushRecordsADeployFailure(t *testing.T) {
	svc := newTestService(t)
	newProject(t, svc, "gh-proj", model.GitProviderGitHub, "secret", "main", true)
	svc.Deploys.Err = errors.New("project has a running deploy task")

	_, err := svc.HandlePush(context.Background(), Incoming{
		Provider:   model.GitProviderGitHub,
		ProjectKey: "gh-proj",
		Body:       []byte(`{"ref":"refs/heads/main"}`),
		Event:      pushEvent("main"),
		Verify:     func(secret string) bool { return true },
	})
	if err == nil {
		t.Fatalf("expected the deploy error to come back")
	}

	var events []model.WebhookEvent
	if err := svc.DB.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 recorded event, got %d", len(events))
	}
	if events[0].IgnoredReason != "project has a running deploy task" {
		t.Fatalf("recorded ignored reason = %q", events[0].IgnoredReason)
	}
	if events[0].Handled {
		t.Fatalf("expected the recorded event not to be handled")
	}
}

// TestHandlePushKeepsTheRawPayload checks that what arrived is kept as it
// arrived: the payload is the evidence of what the provider sent.
func TestHandlePushKeepsTheRawPayload(t *testing.T) {
	svc := newTestService(t)
	newProject(t, svc, "gh-proj", model.GitProviderGitHub, "secret", "main", true)
	body := []byte(`{"ref":"refs/heads/main","after":"abc"}`)

	if _, err := svc.HandlePush(context.Background(), Incoming{
		Provider:   model.GitProviderGitHub,
		ProjectKey: "gh-proj",
		Body:       body,
		Event:      pushEvent("main"),
		Verify:     func(secret string) bool { return true },
	}); err != nil {
		t.Fatalf("HandlePush returned error: %v", err)
	}

	var events []model.WebhookEvent
	if err := svc.DB.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if string(events[0].RawPayload) != string(body) {
		t.Fatalf("recorded payload = %s, want %s", events[0].RawPayload, body)
	}
}

// TestProjectSecretAnswersTheProjectItFinds checks that the project lookup
// used for the signature check answers the project and its secret, and
// answers nothing for a key that names no project.
func TestProjectSecretAnswersTheProjectItFinds(t *testing.T) {
	svc := newTestService(t)
	newProject(t, svc, "gh-proj", model.GitProviderGitHub, "s3cr3t", "main", true)

	project, secret := svc.projectSecret(context.Background(), "gh-proj")
	if project == nil {
		t.Fatalf("expected the project to be found")
	}
	if secret != "s3cr3t" {
		t.Fatalf("secret = %q, want %q", secret, "s3cr3t")
	}

	project, secret = svc.projectSecret(context.Background(), "no-such-project")
	if project != nil {
		t.Fatalf("expected no project for an unknown key, got %+v", project)
	}
	if secret != "" {
		t.Fatalf("expected an empty secret for an unknown key, got %q", secret)
	}
}

// TestListEventsFiltersAndCounts checks that the listing filters by provider
// and project, and that the total counts the whole filter rather than the
// page.
func TestListEventsFiltersAndCounts(t *testing.T) {
	svc := newTestService(t)
	project := newProject(t, svc, "gh-proj", model.GitProviderGitHub, "secret", "main", true)
	for i := 0; i < 3; i++ {
		event := model.WebhookEvent{
			Provider:   model.GitProviderGitHub,
			ProjectKey: "gh-proj",
			ProjectID:  &project.ID,
			EventType:  "push",
		}
		if err := svc.RecordEvent(context.Background(), &event); err != nil {
			t.Fatal(err)
		}
	}
	other := model.WebhookEvent{Provider: model.GitProviderGitee, ProjectKey: "gitee-proj", EventType: "push"}
	if err := svc.RecordEvent(context.Background(), &other); err != nil {
		t.Fatal(err)
	}

	events, total, err := svc.ListEvents(context.Background(), EventFilter{Provider: model.GitProviderGitHub}, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}

	events, total, err = svc.ListEvents(context.Background(), EventFilter{ProjectID: "1"}, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}

	// A page is a window on the same filter, not a different count.
	_, total, err = svc.ListEvents(context.Background(), EventFilter{Provider: model.GitProviderGitHub}, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 {
		t.Fatalf("total on a page = %d, want 3", total)
	}
}

// TestLoadEventAnswersTheEventItFinds checks that one event is read back, and
// that an id that names no event is refused.
func TestLoadEventAnswersTheEventItFinds(t *testing.T) {
	svc := newTestService(t)
	event := model.WebhookEvent{Provider: model.GitProviderGitHub, ProjectKey: "gh-proj", EventType: "push"}
	if err := svc.RecordEvent(context.Background(), &event); err != nil {
		t.Fatal(err)
	}

	loaded, err := svc.LoadEvent(context.Background(), event.ID)
	if err != nil {
		t.Fatalf("LoadEvent returned error: %v", err)
	}
	if loaded.ID != event.ID {
		t.Fatalf("loaded id = %d, want %d", loaded.ID, event.ID)
	}

	if _, err := svc.LoadEvent(context.Background(), 999999); err != ErrEventNotFound {
		t.Fatalf("expected ErrEventNotFound, got %v", err)
	}
}

// TestHandlePushKeepsTheEventProvider checks that the provider recorded is the
// one the push arrived on, not the one the event was parsed with.
func TestHandlePushKeepsTheEventProvider(t *testing.T) {
	svc := newTestService(t)
	newProject(t, svc, "gitee-proj", model.GitProviderGitee, "secret", "main", true)
	event := pushEvent("main")
	event.Provider = protocol.GitProviderGitHub

	if _, err := svc.HandlePush(context.Background(), Incoming{
		Provider:   model.GitProviderGitee,
		ProjectKey: "gitee-proj",
		Body:       []byte(`{}`),
		Event:      event,
		Verify:     func(secret string) bool { return true },
	}); err != nil {
		t.Fatalf("HandlePush returned error: %v", err)
	}

	var events []model.WebhookEvent
	if err := svc.DB.Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events[0].Provider != model.GitProviderGitee {
		t.Fatalf("recorded provider = %q, want %q", events[0].Provider, model.GitProviderGitee)
	}
}
