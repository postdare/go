// Package dashboard is the application layer for the dashboard domain: the
// counts the front page shows and the list of recent deploy tasks it shows
// them from.
//
// It knows nothing about HTTP. The handler under internal/handler keeps the
// transport -- read the query, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
package dashboard

import (
	"context"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// DashboardService holds the queries that decide what the dashboard shows.
type DashboardService struct {
	DB *gorm.DB
}

// New builds the application layer over a database.
func New(database *gorm.DB) *DashboardService {
	return &DashboardService{DB: database}
}

// SummaryResponse is the dashboard's summary as the API answers it.
//
// The fields are written in the order encoding/json writes a map's keys in,
// which is dictionary order, because the answer used to be a map. A struct is
// written in declaration order instead, so the declaration order has to match
// that dictionary order for the response body to stay byte for byte what it
// was.
type SummaryResponse struct {
	ProjectTotal      int64              `json:"project_total"`
	RecentFailedTasks []model.DeployTask `json:"recent_failed_tasks"`
	SuccessRate       float64            `json:"success_rate"`
	TodayDeployTotal  int64              `json:"today_deploy_total"`
	TodayFailedTotal  int64              `json:"today_failed_total"`
	TodaySuccessTotal int64              `json:"today_success_total"`
}

// Summary counts the projects and the deploys of today.
//
// "Today" is the day that has started in UTC, not in the server's own time
// zone: time.Now().Truncate(24*time.Hour) cuts at the UTC midnight, because
// Truncate works from the zero time, which is UTC. A server in Shanghai and a
// server in Berlin therefore count the same deploys as "today", and a deploy
// that ran at 23:30 UTC counts for the same day on both.
//
// The counts are read independently, and a count that fails leaves its number
// at zero rather than failing the page: the dashboard is a glance, and a
// glance that answers nothing is worse than one that answers less. The
// errors are dropped here on purpose, which is what the API has always done.
func (s *DashboardService) Summary(ctx context.Context) SummaryResponse {
	var response SummaryResponse
	today := time.Now().Truncate(24 * time.Hour)
	s.DB.WithContext(ctx).Model(&model.Project{}).Count(&response.ProjectTotal)
	s.DB.WithContext(ctx).Model(&model.DeployTask{}).Where("created_at >= ?", today).Count(&response.TodayDeployTotal)
	s.DB.WithContext(ctx).Model(&model.DeployTask{}).Where("created_at >= ? AND status IN ?", today, []string{model.TaskSuccess, model.TaskRollbacked}).Count(&response.TodaySuccessTotal)
	s.DB.WithContext(ctx).Model(&model.DeployTask{}).Where("created_at >= ? AND status = ?", today, model.TaskFailed).Count(&response.TodayFailedTotal)
	s.DB.WithContext(ctx).Where("status = ?", model.TaskFailed).Order("created_at desc").Limit(5).Find(&response.RecentFailedTasks)
	if response.TodayDeployTotal > 0 {
		response.SuccessRate = float64(response.TodaySuccessTotal) / float64(response.TodayDeployTotal)
	}
	return response
}

// RecentDeployTasks returns the most recent deploy tasks, newest first.
//
// The project each task belongs to is loaded with it, because a task without
// its project is a row of ids that means nothing on a screen.
func (s *DashboardService) RecentDeployTasks(ctx context.Context, limit int) ([]model.DeployTask, error) {
	var tasks []model.DeployTask
	if err := s.DB.WithContext(ctx).Preload("Project").Order("created_at desc").Limit(limit).Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}
