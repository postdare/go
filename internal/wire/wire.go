// Package wire is the composition root of the backend: the one place that
// builds the application layers and wires the ones that borrow from one
// another.
//
// It is named for what it does and nothing else. The name "service" would
// claim a layer of its own, and there is none: every domain has an
// application layer of its own, and this package only hands them to each
// other.
//
// It exists because the layers cannot build each other. The deploy task layer
// and the report layer borrow from one another -- a report is captured as a
// deploy stage, and the deploy pipeline captures reports -- so they have to be
// built here, in one place that can see both sides, and then handed to each
// other. The board layer borrows the attachment bookkeeping, and the webhook
// layer borrows the deploy pipeline.
//
// It knows nothing about HTTP. The handler under internal/handler keeps the
// transport -- parse the request, call the layer, wrap the answer -- and takes
// the layers this package built.
package wire

import (
	"context"

	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/app/board"
	"github.com/hellodeveye/postdare-go/internal/app/dashboard"
	"github.com/hellodeveye/postdare-go/internal/app/project"
	"github.com/hellodeveye/postdare-go/internal/app/report"
	"github.com/hellodeveye/postdare-go/internal/app/settings"
	"github.com/hellodeveye/postdare-go/internal/app/task"
	"github.com/hellodeveye/postdare-go/internal/app/user"
	appwebhook "github.com/hellodeveye/postdare-go/internal/app/webhook"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/notifier"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Server holds the assembled server: the application layers, built and wired,
// and the pieces they share -- the database, the configuration, the event hub
// and the logger.
//
// It is the one place that knows how the layers are put together, so a caller
// -- the command line, or a test -- never has to assemble them by hand and get
// the wiring the wrong way round.
type Server struct {
	DB     *gorm.DB
	Config *config.Config
	Hub    *sse.Hub
	Logger *zap.Logger
	// Attachments is the application layer for the attachment domain: the
	// images an issue carries and the rules about what may be uploaded.
	Attachments *attachment.AttachmentService
	// Board is the application layer for the board, issue and comment domain.
	Board *board.BoardService
	// Dashboard is the application layer for the dashboard domain.
	Dashboard *dashboard.DashboardService
	// Project is the application layer for the project domain.
	Project *project.ProjectService
	// Reports is the application layer for the report domain.
	Reports *report.ReportService
	// Settings is the application layer for the settings domain.
	Settings *settings.SettingsService
	// Tasks is the application layer for the deploy task domain.
	Tasks *task.TaskService
	// User is the application layer for the user domain.
	User *user.UserService
	// Webhooks is the application layer for the webhook event domain.
	Webhooks *appwebhook.WebhookService
}

// New builds the server over a database, the configuration, the hub and the
// logger.
func New(database *gorm.DB, cfg *config.Config, hub *sse.Hub, logger *zap.Logger) *Server {
	if logger == nil {
		logger = zap.NewNop()
	}
	srv := &Server{
		DB:     database,
		Config: cfg,
		Hub:    hub,
		Logger: logger,
	}
	cmdRunner := &runner.LocalCommandRunner{
		LogDir:  cfg.Deploy.LogDir,
		Timeout: cfg.CommandTimeout(),
		Hub:     hub,
		Logger:  logger,
	}
	srv.Attachments = attachment.New(database, cfg, logger)
	// The task layer and the report layer borrow from one another: the report
	// layer records its capture on a deploy stage and asks the deploy what
	// commits it covers, and the deploy pipeline captures reports. They are
	// built in that order -- the task layer first, so the report layer has a
	// stage bookkeeper and a deploy to ask -- and then handed the report
	// layer to the task layer.
	srv.Tasks = task.New(database, cfg, cmdRunner, hub, notifier.New(logger), logger, nil)
	srv.Reports = report.New(database, cfg, cmdRunner, hub, srv.Tasks, srv.Tasks)
	srv.Tasks.Reports = srv.Reports
	// The board layer borrows the attachment bookkeeping through a port, and
	// the webhook layer borrows the deploy pipeline through a port. Neither
	// imports the layer it borrows.
	srv.Board = board.New(database, hub, logger, srv.Attachments)
	srv.Webhooks = appwebhook.New(database, logger, srv.Tasks)
	srv.Dashboard = dashboard.New(database)
	srv.Project = project.New(database)
	srv.Settings = settings.New(database, cfg)
	srv.User = user.New(database)
	return srv
}

// Shutdown stops the background work the server started and waits for it to
// finish.
//
// The deploy pipeline runs its tasks on goroutines of its own, and those
// goroutines write to the database and to the deploy log directory. A caller
// that tears the server down without stopping them first -- closing the
// database, removing the temporary directory -- leaves them running against
// a half-destroyed world: they query a closed database and write log files
// into a directory that is being deleted underneath them.
//
// The command line already stopped the tasks on its own before this method
// existed; this gives that step a name that a test can call too, so a test
// that started a deploy waits for it to finish before it takes the world
// apart.
//
// The context bounds the wait. It is the caller's job to decide how long a
// deploy may take to wind down.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.Tasks.Shutdown(ctx)
}
