package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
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
	"github.com/hellodeveye/postdare-go/internal/mcp"
	"github.com/hellodeveye/postdare-go/internal/middleware"
	"github.com/hellodeveye/postdare-go/internal/service"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"github.com/hellodeveye/postdare-go/internal/util"
	"gorm.io/gorm"
)

type Handler struct {
	Config  *config.Config
	Service *service.Service
	// Attachments is the application layer for the attachment domain: the
	// images an issue carries, the rules about what may be uploaded, and
	// where the bytes are kept, with no HTTP in them.
	Attachments *attachment.AttachmentService
	// Board is the application layer for the board, issue and comment domain:
	// the business rules and the queries, with no HTTP in them.
	Board *board.BoardService
	// User is the application layer for the user domain: the accounts, the
	// credentials they hold and the rules about changing them.
	User *user.UserService
	// Dashboard is the application layer for the dashboard domain: the counts
	// the front page shows, with no HTTP in them.
	Dashboard *dashboard.DashboardService
	// Settings is the application layer for the settings domain: the metadata
	// that may be stored, and the rule about which of it may be written, with
	// no HTTP in them.
	Settings *settings.SettingsService
	// Reports is the application layer for the report domain: the reports
	// themselves, the capture that writes them and the share links that let
	// a reader without access see one.
	Reports *report.ReportService
	// Webhooks is the application layer for the webhook event domain: the
	// rules that decide what an inbound push means, with no HTTP in them.
	Webhooks *appwebhook.WebhookService
	// Project is the application layer for the project domain: the rules that
	// decide what a project may look like, and the transaction that retires
	// one.
	Project *project.ProjectService
	// Tasks is the application layer for the deploy task domain: the queries
	// that read a task, the rules that decide what it may do next, and the
	// pipeline that runs one to its end.
	Tasks      *task.TaskService
	Hub        *sse.Hub
	AppVersion string
}

// New wires the HTTP layer over the application layers it needs.
//
// It is the one place that knows how the pieces fit together, so a caller --
// the server, or a test -- never has to assemble the board application layer
// by hand and get the attachments wired the wrong way round.
func New(database *gorm.DB, cfg *config.Config, svc *service.Service, hub *sse.Hub, appVersion string) *Handler {
	return &Handler{
		Config:      cfg,
		Service:     svc,
		Attachments: svc.Attachments,
		Board:       board.New(database, hub, svc.Logger, svc.Attachments),
		User:        user.New(database),
		Dashboard:   dashboard.New(database),
		Settings:    settings.New(database, cfg),
		Reports:     svc.Reports,
		Webhooks:    appwebhook.New(database, svc.Logger, svc.Tasks),
		Project:     project.New(database),
		Tasks:       svc.Tasks,
		Hub:         hub,
		AppVersion:  appVersion,
	}
}

func RegisterRoutes(r *gin.Engine, h *Handler) {
	api := r.Group("/api/v1")
	api.GET("/version", h.GetVersion)
	api.POST("/auth/login", h.Login)
	api.POST("/webhooks/gitee/:project_key", h.HandleGiteeWebhook)
	api.POST("/webhooks/github/:project_key", h.HandleGitHubWebhook)
	api.GET("/public/reports/:report_id", h.GetPublicReport)

	secured := api.Group("")
	secured.Use(middleware.Auth(h.Config))
	// The MCP token is accepted on every route below, so the gate that decides
	// which of them it may use has to sit here rather than in the handlers.
	// Every write route is gated by this one line, so a route added tomorrow
	// is gated the day it lands.
	secured.Use(middleware.MCPMutationGate(h.Config))
	secured.GET("/auth/me", h.Me)
	secured.POST("/auth/logout", h.Logout)
	secured.PUT("/auth/password", h.ChangePassword)

	secured.Use(h.RequirePasswordReady)

	secured.GET("/projects", h.ListProjects)
	secured.POST("/projects", h.CreateProject)
	secured.GET("/projects/:project_id", h.GetProject)
	secured.PATCH("/projects/:project_id", h.UpdateProject)
	secured.DELETE("/projects/:project_id", h.DeleteProject)
	secured.POST("/projects/:project_id/deploy-tasks", h.CreateProjectDeployTask)
	secured.POST("/projects/:project_id/rollback-tasks", h.CreateProjectRollbackTask)
	secured.GET("/projects/:project_id/app-logs", h.GetProjectAppLogs)
	secured.GET("/projects/:project_id/app-logs/stream", h.StreamProjectAppLogs)

	secured.GET("/deploy-tasks", h.ListDeployTasks)
	secured.GET("/deploy-tasks/:task_id", h.GetDeployTask)
	secured.GET("/deploy-tasks/:task_id/stages", h.GetDeployTaskStages)
	secured.GET("/deploy-tasks/:task_id/logs", h.GetDeployTaskLogs)
	secured.GET("/deploy-tasks/:task_id/logs/stream", h.StreamDeployTaskLogs)
	secured.POST("/deploy-tasks/:task_id/cancel", h.CancelDeployTask)
	secured.GET("/deploy-tasks/:task_id/analysis", h.AnalyzeDeployTask)
	secured.GET("/deploy-tasks/:task_id/reports", h.ListDeployTaskReports)
	secured.GET("/reports/:report_id", h.GetReport)
	secured.POST("/reports/:report_id/share", h.ShareReport)
	secured.DELETE("/reports/:report_id/share", h.RevokeReportShare)

	secured.GET("/boards", h.ListBoards)
	secured.POST("/boards", h.CreateBoard)
	secured.GET("/boards/:board_id", h.GetBoard)
	secured.PATCH("/boards/:board_id", h.UpdateBoard)
	secured.DELETE("/boards/:board_id", h.DeleteBoard)
	secured.GET("/boards/:board_id/issues", h.ListBoardIssues)
	secured.POST("/boards/:board_id/issues", h.CreateBoardIssue)
	secured.GET("/boards/:board_id/labels", h.ListBoardLabels)
	secured.GET("/boards/:board_id/stream", h.StreamBoard)
	secured.GET("/issues/meta", h.IssueMetadata)
	secured.GET("/issues/:issue_id", h.GetIssue)
	secured.PATCH("/issues/:issue_id", h.UpdateIssue)
	secured.DELETE("/issues/:issue_id", h.DeleteIssue)
	secured.POST("/issues/:issue_id/move", h.MoveIssue)
	secured.GET("/issues/:issue_id/comments", h.ListIssueComments)
	secured.POST("/issues/:issue_id/comments", h.CreateIssueComment)
	secured.PATCH("/issue-comments/:comment_id", h.UpdateIssueComment)
	secured.DELETE("/issue-comments/:comment_id", h.DeleteIssueComment)
	secured.GET("/users", h.ListBoardUsers)
	secured.POST("/attachments", h.UploadAttachment)
	secured.GET("/attachments/:attachment_id", h.GetAttachment)

	secured.GET("/webhook-events", h.ListWebhookEvents)
	secured.GET("/webhook-events/:event_id", h.GetWebhookEvent)

	secured.GET("/dashboard/summary", h.DashboardSummary)
	secured.GET("/dashboard/recent-deploy-tasks", h.DashboardRecentDeployTasks)

	secured.GET("/settings", h.GetSettings)
	secured.PATCH("/settings", h.PatchSettings)

	registerMCPEndpoint(r, h)
}

// registerMCPEndpoint mounts the MCP Streamable HTTP transport at /mcp, next
// to the REST API rather than under it: an MCP client is pointed at one URL,
// not at a versioned API path. The tools it serves loop back through this same
// engine in process, so they answer to the handlers, auth and mutation gates
// the REST API already enforces.
func registerMCPEndpoint(r *gin.Engine, h *Handler) {
	if !h.Config.MCP.Enabled {
		return
	}
	server := mcp.NewLocalServer(r, h.Config.MCP.APIToken)
	endpoint := r.Group("/mcp")
	endpoint.Use(middleware.Auth(h.Config))
	endpoint.POST("", h.MCPEndpoint(server))
	endpoint.GET("", MCPMethodNotAllowed)
	endpoint.DELETE("", MCPMethodNotAllowed)
}

func parseUintParam(c *gin.Context, name string) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_ID, "Invalid id", gin.H{"param": name})
		return 0, false
	}
	return id, true
}
