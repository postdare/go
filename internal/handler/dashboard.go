package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hellodeveye/postdare-go/internal/apierr"
	appproject "github.com/hellodeveye/postdare-go/internal/app/project"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// DashboardSummary answers the counts the front page shows.
//
// The counts are read independently, and one that cannot be read leaves its
// number at zero rather than failing the page: the dashboard is a glance,
// and a glance that answers nothing is worse than one that answers less.
func (h *Handler) DashboardSummary(c *gin.Context) {
	summary := h.Dashboard.Summary(c.Request.Context())
	util.OK(c, gin.H{
		"project_total":       summary.ProjectTotal,
		"today_deploy_total":  summary.TodayDeployTotal,
		"today_success_total": summary.TodaySuccessTotal,
		"today_failed_total":  summary.TodayFailedTotal,
		"success_rate":        summary.SuccessRate,
		"recent_failed_tasks": appproject.MaskTasks(summary.RecentFailedTasks),
	})
}

// DashboardRecentDeployTasks answers the most recent deploy tasks.
//
// The tasks carry the project they belong to, masked: the project holds the
// webhook secret, and a list of recent deploys is not a reason to hand it
// out.
func (h *Handler) DashboardRecentDeployTasks(c *gin.Context) {
	limit := util.ParseLines(c.Query("limit"), 10, 50)
	tasks, err := h.Dashboard.RecentDeployTasks(c.Request.Context(), limit)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.RECENT_TASKS_FAILED, "Failed to load recent deploy tasks", nil)
		return
	}
	util.OK(c, appproject.MaskTasks(tasks))
}
