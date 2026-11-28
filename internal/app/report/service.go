// Package report is the application layer for the report domain: the queries
// that read a report, the shape it takes on the wire, the capture that writes
// one, and the rules that decide who may read a shared one.
//
// It knows nothing about HTTP. The handlers under internal/handler keep the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
package report

import (
	"context"
	"errors"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"gorm.io/gorm"
)

var (
	// ErrReportNotFound answers a request for a report that is not there.
	ErrReportNotFound = errors.New("report not found")
	// ErrDeployTaskNotFound answers a request for the reports of a task that
	// is not there.
	ErrDeployTaskNotFound = errors.New("deploy task not found")
)

// Stages is the deploy-stage bookkeeping the report capture needs: it opens
// the stage row a capture is recorded on and stores how the capture ended.
//
// It is asked for through this port rather than imported, so the report's
// rules do not depend on where the deploy stages are run.
type Stages interface {
	StartStage(ctx context.Context, task *model.DeployTask, name string) model.DeployTaskStage
	SaveStage(ctx context.Context, stage model.DeployTaskStage) error
}

// Deploy is the deploy a report capture is recorded against.
//
// A report says what a deploy changed, so it needs two things the deploy
// owns: the range of commits the deploy covers, and the environment the
// deploy's own command stages run with. Both are asked for through this
// port rather than imported, because the deploy owns them -- the commit ids
// are columns of the deploy's own row, and the environment is what a deploy
// stage is run with.
//
// The port is declared on this side, so the dependency runs one way: the
// report layer asks, and the deploy layer answers without importing the
// report layer.
type Deploy interface {
	CommitRange(task model.DeployTask) (string, string)
	CommandEnv(project model.Project, task model.DeployTask) map[string]string
}

// ReportService holds the queries and the rules that decide what a report
// looks like, how it is captured and who may read it. It is the one place
// that knows how a report is put together.
type ReportService struct {
	DB     *gorm.DB
	Config *config.Config
	Runner runner.CommandRunner
	Hub    *sse.Hub
	Stages Stages
	// Deploy is the deploy the captures are recorded against. It answers
	// what commits the deploy covers and what environment its command
	// stages run with.
	Deploy Deploy
}

// New builds the application layer over a database, the configuration the
// share tokens are derived from, the runner that captures a report, the hub
// its log lines go to, the deploy-stage bookkeeping it borrows and the deploy
// it records its captures against.
func New(database *gorm.DB, cfg *config.Config, cmdRunner runner.CommandRunner, hub *sse.Hub, stages Stages, deploy Deploy) *ReportService {
	return &ReportService{
		DB:     database,
		Config: cfg,
		Runner: cmdRunner,
		Hub:    hub,
		Stages: stages,
		Deploy: deploy,
	}
}
