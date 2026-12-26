// Package task is the application layer for the deploy task domain: the
// queries that read a task, the rules that decide what a task may do next,
// and the pipeline that runs one to its end.
//
// It knows nothing about HTTP. The handlers under internal/handler keep the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
//
// A deploy task's whole life lives here: it is created under the rule that a
// project has one live task at a time, it runs as a sequence of stages, it can
// be canceled while it runs, and it ends in a state the console reports. The
// runtime state that makes cancellation possible -- the cancel functions of
// the tasks in flight, and the wait group that lets a shutdown wait for them
// -- belongs to this domain too, because it exists for nothing else.
package task

import (
	"context"
	"errors"
	"sync"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/gitclient"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/notifier"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	// ErrTaskNotFound answers a request for a task that is not there.
	ErrTaskNotFound = errors.New("deploy task not found")
	// ErrTaskNotCancelable answers a cancel of a task that has already
	// reached a terminal state.
	ErrTaskNotCancelable = errors.New("deploy task is not pending or running")
	// ErrProjectBusy answers a deploy for a project that already has a
	// task in flight.
	ErrProjectBusy = errors.New("project has a running deploy task")
	// ErrMissingRollback answers a rollback for a project with no rollback
	// command to run.
	ErrMissingRollback = errors.New("project rollback_cmd is empty")
	// ErrServiceShuttingDown answers a deploy asked for while the server is
	// on its way down.
	ErrServiceShuttingDown = errors.New("service is shutting down")
	// ErrRepoURLNotConfigured answers a ref list for a project that has no
	// repository URL configured to read from.
	ErrRepoURLNotConfigured = errors.New("project repo_url is not configured")
	// ErrInvalidRefType answers a ref list for an unsupported ref type.
	ErrInvalidRefType = errors.New("unsupported ref type")
)

// Reports is the report bookkeeping the deploy pipeline needs: it captures a
// report through a command stage, stores it, and hands out the share link a
// notification card links to.
//
// It is asked for through this port rather than imported, so the deploy
// pipeline does not depend on where a report is captured. A report is an
// artifact of a deploy and never a gate on it, so the capture never fails the
// stage and the port returns no error.
type Reports interface {
	RunReportCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name, command, reportType string) error
	EnsureReportShare(ctx context.Context, reportID uint64) (model.Report, string, error)
}

// TaskService holds the rules and the queries that decide what a deploy task
// is and what may be done with it. It is the one place that knows how a task
// is put together and run.
type TaskService struct {
	DB       *gorm.DB
	Config   *config.Config
	Runner   runner.CommandRunner
	Hub      *sse.Hub
	Notifier *notifier.Notifier
	Logger   *zap.Logger
	// Reports is the report bookkeeping the pipeline borrows.
	Reports Reports
	// GitClient lists a repository's branches/tags through the provider API.
	GitClient *gitclient.Client

	// cancelMu guards the two pieces of runtime state below. They are the
	// task domain's own ledger: which tasks are in flight, and whether the
	// server is going down.
	cancelMu     sync.Mutex
	cancels      map[uint64]context.CancelFunc
	shuttingDown bool
	// taskWG counts the tasks in flight, so a shutdown can wait for them.
	taskWG sync.WaitGroup
}

// New builds the application layer over a database, the configuration the
// deploy pipeline reads, the runner that runs a project's commands, the hub
// the deploy log goes to, the notifier the outbound webhook stage uses, the
// logger it reports through and the report bookkeeping it borrows.
//
// The report layer records its capture on a deploy stage, and the stage rows
// belong to this layer -- so the report layer borrows them from here. The
// borrow is set up after this layer exists, because this layer is the thing
// being borrowed.
func New(database *gorm.DB, cfg *config.Config, cmdRunner runner.CommandRunner, hub *sse.Hub, notify *notifier.Notifier, logger *zap.Logger, reports Reports) *TaskService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &TaskService{
		DB:        database,
		Config:    cfg,
		Runner:    cmdRunner,
		Hub:       hub,
		Notifier:  notify,
		Logger:    logger,
		Reports:   reports,
		GitClient: gitclient.New(cfg.GitProviders),
		cancels:   map[uint64]context.CancelFunc{},
	}
}
