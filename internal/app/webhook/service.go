// Package webhook is the application layer for the webhook event domain: the
// rules that decide what an inbound push means, and the record that is kept of
// it.
//
// It knows nothing about HTTP. The handler under internal/handler keeps the
// transport -- read the request, hand the payload to the protocol layer in
// internal/webhook, ask here, wrap the answer -- so the same questions can
// also be asked by a caller that is not a web request.
//
// The protocol layer stays where it is. This package never computes a
// signature and never learns what one is: it is told whether a push was
// authentic, and decides what to do with the answer.
package webhook

import (
	"context"
	"errors"

	"github.com/hellodeveye/postdare-go/internal/model"
	protocol "github.com/hellodeveye/postdare-go/internal/webhook"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// ErrEventNotFound answers a request for a webhook event that is not there.
var ErrEventNotFound = errors.New("webhook event not found")

// Deployer starts the deploy a push asks for.
//
// It is asked for through this port rather than imported, so the webhook's
// rules do not depend on where the deploy pipeline lives.
type Deployer interface {
	CreateDeployTask(ctx context.Context, project model.Project, triggerType string, branchOverride string, ev *protocol.Event) (*model.DeployTask, error)
}

// WebhookService holds the rules that decide what an inbound push means and
// the record kept of it. It is the one place that knows how a webhook event
// is put together.
type WebhookService struct {
	DB      *gorm.DB
	Logger  *zap.Logger
	Deploys Deployer
}

// New builds the application layer over a database, the logger it reports
// through, and the deploy pipeline it borrows.
func New(database *gorm.DB, logger *zap.Logger, deploys Deployer) *WebhookService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &WebhookService{DB: database, Logger: logger, Deploys: deploys}
}
