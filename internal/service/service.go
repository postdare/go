package service

import (
	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/app/report"
	"github.com/hellodeveye/postdare-go/internal/app/task"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/notifier"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Service holds the parts of the server that are not a domain of their own.
//
// Every domain now lives in its own application layer: the deploy tasks in
// internal/app/task, the reports in internal/app/report, the projects in
// internal/app/project, the board in internal/app/board, the attachments in
// internal/app/attachment. What is left here is the wiring that builds the
// layers that need one another.
//
// The attachment bookkeeping is asked for through a port by the board layer,
// so it does not live there: a port that named the board layer would make the
// attachment rules depend on the board's, and the attachments have nothing to
// do with boards.
type Service struct {
	DB     *gorm.DB
	Config *config.Config
	Runner runner.CommandRunner
	Hub    *sse.Hub
	Logger *zap.Logger
	// Attachments is the application layer for the attachment domain.
	Attachments *attachment.AttachmentService
	// Reports is the application layer for the report domain.
	Reports *report.ReportService
	// Tasks is the application layer for the deploy task domain.
	//
	// It is built here rather than in the HTTP layer because the report
	// layer and the task layer borrow from one another: a report is captured
	// as a deploy stage, and the deploy pipeline captures reports. The two
	// are wired together in one place -- here -- so neither has to know how
	// the other was built.
	Tasks *task.TaskService
}

// New builds the service over a database, the configuration, the hub and the
// logger.
func New(database *gorm.DB, cfg *config.Config, hub *sse.Hub, logger *zap.Logger) *Service {
	svc := &Service{
		DB:     database,
		Config: cfg,
		Runner: &runner.LocalCommandRunner{
			LogDir:  cfg.Deploy.LogDir,
			Timeout: cfg.CommandTimeout(),
			Hub:     hub,
			Logger:  logger,
		},
		Hub:    hub,
		Logger: logger,
	}
	svc.Attachments = attachment.New(database, cfg, logger)
	// The task layer and the report layer borrow from one another: the report
	// layer records its capture on a deploy stage, and the deploy pipeline
	// captures reports. They are built in that order -- the task layer
	// first, so the report layer has a stage bookkeeper -- and then handed
	// the report layer to the task layer.
	svc.Tasks = task.New(database, cfg, svc.Runner, hub, notifier.New(logger), logger, nil)
	svc.Reports = report.New(database, cfg, svc.Runner, hub, svc.Tasks)
	svc.Tasks.Reports = svc.Reports
	return svc
}
