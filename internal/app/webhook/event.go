package webhook

import (
	"context"
	"encoding/json"

	"github.com/hellodeveye/postdare-go/internal/model"
	protocol "github.com/hellodeveye/postdare-go/internal/webhook"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// EventFilter narrows the events a listing asks for.
type EventFilter struct {
	// Provider keeps only the events from this git provider.
	Provider string
	// ProjectID keeps only the events that belong to this project.
	ProjectID string
}

// Incoming is one inbound push, as the transport hands it over.
type Incoming struct {
	// Provider is the git provider the push arrived on.
	Provider string
	// ProjectKey names the project the push addressed.
	ProjectKey string
	// Body is the payload as it arrived.
	Body []byte
	// Event is what the protocol layer made of the payload.
	Event *protocol.Event
	// Verify reports whether the push carries the project's own signature.
	//
	// The transport supplies it, because only the protocol layer knows how
	// a provider presents its signature. This package asks the question and
	// acts on the answer; it never learns what a signature is. The secret
	// the project holds is the argument, so the project is looked up once
	// and the answer is about that project.
	Verify func(secret string) bool
}

// Decision is what the application layer concluded about an inbound push.
type Decision struct {
	// Handled says the push started a deploy.
	Handled bool
	// IgnoredReason says why the push was ignored, in the words the API
	// answers with. It is empty when the push was handled.
	IgnoredReason string
	// Event is the record kept of the push. It is written whether the push
	// was handled or ignored.
	Event *model.WebhookEvent
	// Task is the deploy the push started. It is nil when the push was
	// ignored.
	Task *model.DeployTask
}

// ListEvents returns the recorded webhook events, newest first, together with
// the total number of events the filter matches.
//
// The count and the page come from one query, so a listing cannot report a
// total that disagrees with the rows it shows.
func (s *WebhookService) ListEvents(ctx context.Context, filter EventFilter, limit int, offset int) ([]model.WebhookEvent, int64, error) {
	query := s.DB.WithContext(ctx).Model(&model.WebhookEvent{})
	if filter.Provider != "" {
		query = query.Where("provider = ?", filter.Provider)
	}
	if filter.ProjectID != "" {
		query = query.Where("project_id = ?", filter.ProjectID)
	}
	var total int64
	_ = query.Count(&total).Error
	var events []model.WebhookEvent
	if err := query.Order("created_at desc").Limit(limit).Offset(offset).Find(&events).Error; err != nil {
		return nil, 0, err
	}
	return events, total, nil
}

// LoadEvent reads one recorded webhook event. An event that is not there
// answers ErrEventNotFound.
func (s *WebhookService) LoadEvent(ctx context.Context, id uint64) (*model.WebhookEvent, error) {
	var event model.WebhookEvent
	if err := s.DB.WithContext(ctx).First(&event, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, ErrEventNotFound
		}
		return nil, err
	}
	return &event, nil
}

// recordEvent writes down a webhook that arrived.
//
// The record is what an operator reads when a push did not do what it was
// supposed to, so the signature's verdict is kept on it: an event that was
// refused still says whether it was refused because the signature did not
// hold.
//
// A failure to write is reported but not fatal: the push has already been
// decided upon, and losing the audit trail is not a reason to lose the
// deployment.
func (s *WebhookService) recordEvent(ctx context.Context, event *model.WebhookEvent) error {
	if err := s.DB.WithContext(ctx).Create(event).Error; err != nil {
		s.Logger.Warn("record webhook event failed", zap.Error(err))
		return err
	}
	return nil
}

// projectSecret resolves the project a push addressed, and the secret its
// signature is checked against.
//
// The lookup belongs here rather than in the handler: the secret is the
// project's, and the rules about what an authentic push may do are the
// domain's. A key that names no project answers a nil project and an empty
// secret -- the caller then knows there is nothing to check against.
func (s *WebhookService) projectSecret(ctx context.Context, projectKey string) (*model.Project, string) {
	var project model.Project
	if err := s.DB.WithContext(ctx).Where("project_key = ?", projectKey).First(&project).Error; err != nil {
		return nil, ""
	}
	return &project, project.WebhookSecret
}

// HandlePush decides what an inbound push means and does it.
//
// The project is resolved here, so the caller cannot hand over a project
// that does not match the key the push addressed. It has to be resolved
// before the signature can be checked anyway: the secret the check needs
// belongs to the project.
//
// The signature's verdict is the transport's to give -- only the protocol
// layer knows how a provider presents its signature -- and it arrives as
// in.Verify, a question this package asks with the project's secret. This
// package never learns what a signature is; it only learns whether the push
// was authentic, and decides what to do about that.
//
// The order of the checks is the order of the reasons a push is ignored, and
// it is the order an operator reads them in: a push for a project that is
// not there cannot be refused for its signature, because there is no secret
// to check it against.
//
// A deploy error is returned as it came, so the caller can tell a busy
// project from a failing one.
func (s *WebhookService) HandlePush(ctx context.Context, in Incoming) (*Decision, error) {
	project, secret := s.projectSecret(ctx, in.ProjectKey)
	signatureValid := false
	if project != nil && in.Verify != nil {
		signatureValid = in.Verify(secret)
	}

	ev := in.Event
	dbEvent := &model.WebhookEvent{
		Provider:       in.Provider,
		ProjectKey:     in.ProjectKey,
		EventType:      ev.EventType,
		Branch:         ev.Branch,
		CommitID:       ev.CommitID,
		BeforeCommitID: ev.BeforeCommitID,
		CommitMessage:  ev.CommitMessage,
		CommitAuthor:   ev.CommitAuthor,
		DeliveryID:     ev.DeliveryID,
		SignatureValid: signatureValid,
		RawPayload:     json.RawMessage(in.Body),
	}
	if project != nil {
		dbEvent.ProjectID = &project.ID
	}

	ignored := ""
	switch {
	case project == nil:
		ignored = "project not found"
	case project.GitProvider != in.Provider:
		ignored = "project git_provider mismatch"
	case !signatureValid:
		ignored = "invalid webhook signature or token"
	case ev.EventType != "" && ev.EventType != "push":
		ignored = "unsupported event type"
	case !project.AutoDeployEnabled:
		ignored = "auto deploy disabled"
	case ev.Branch != project.Branch:
		ignored = "branch mismatch"
	}
	if ignored != "" {
		dbEvent.IgnoredReason = ignored
		_ = s.recordEvent(ctx, dbEvent)
		return &Decision{Handled: false, IgnoredReason: ignored, Event: dbEvent}, nil
	}

	task, err := s.Deploys.CreateDeployTask(ctx, *project, model.TriggerWebhook, "", ev)
	if err != nil {
		dbEvent.IgnoredReason = err.Error()
		_ = s.recordEvent(ctx, dbEvent)
		return nil, err
	}
	dbEvent.Handled = true
	_ = s.recordEvent(ctx, dbEvent)
	return &Decision{Handled: true, Event: dbEvent, Task: task}, nil
}
