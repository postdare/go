package report

import (
	"context"
	"errors"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// ReportResponse is a report as the API answers it: the report's own fields,
// plus the name of the project it belongs to and the fields of the deploy
// task that produced it.
//
// The order of the declarations is the order the fields appear on the wire:
// the response body is written from this struct, so moving a field here moves
// it in every answer the API gives.
type ReportResponse struct {
	ID             uint64              `json:"id"`
	Type           string              `json:"type"`
	ProjectID      uint64              `json:"project_id"`
	ProjectName    string              `json:"project_name"`
	TaskID         uint64              `json:"task_id"`
	TriggerType    string              `json:"trigger_type"`
	Branch         string              `json:"branch"`
	CommitID       string              `json:"commit_id"`
	BeforeCommitID string              `json:"before_commit_id"`
	DeployStatus   string              `json:"deploy_status"`
	Status         string              `json:"status"`
	Conclusion     string              `json:"conclusion"`
	Summary        string              `json:"summary"`
	Issues         []model.ReportIssue `json:"issues"`
	Markdown       string              `json:"markdown"`
	ErrorMessage   string              `json:"error_message,omitempty"`
	ShareEnabled   bool                `json:"share_enabled"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

// ListTaskReports returns the reports a deploy task produced, oldest first.
//
// A task that is not there answers ErrDeployTaskNotFound; a task with no
// reports answers an empty list, which is not an error: a deploy that captured
// nothing is a fact, not a failure.
func (s *ReportService) ListTaskReports(ctx context.Context, taskID uint64) ([]model.Report, error) {
	var count int64
	// A task that cannot be read is answered as a task that is not there.
	// The two answers were one answer before this moved here, and keeping them
	// one keeps the endpoint's contract the same.
	if err := s.DB.WithContext(ctx).Model(&model.DeployTask{}).Where("id = ?", taskID).Count(&count).Error; err != nil || count == 0 {
		return nil, ErrDeployTaskNotFound
	}
	var reports []model.Report
	if err := s.DB.WithContext(ctx).Where("task_id = ?", taskID).Order("id asc").Find(&reports).Error; err != nil {
		return nil, err
	}
	return reports, nil
}

// LoadReport reads one report. A report that is not there answers
// ErrReportNotFound.
func (s *ReportService) LoadReport(ctx context.Context, id uint64) (*model.Report, error) {
	var report model.Report
	if err := s.DB.WithContext(ctx).First(&report, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrReportNotFound
		}
		return nil, err
	}
	return &report, nil
}

// LoadSharedReport reads a report for a reader who holds its share token.
//
// All three conditions have to hold: the report exists, sharing is switched
// on, and the token's digest is the one stored. A report that is not shared is
// answered as not found, so a reader without the token cannot tell a shared
// report from one that was never shared.
func (s *ReportService) LoadSharedReport(ctx context.Context, id uint64, token string) (*model.Report, error) {
	var report model.Report
	err := s.DB.WithContext(ctx).
		Where("id = ? AND share_enabled = ? AND share_token_hash = ?", id, true, HashReportToken(token)).
		First(&report).Error
	if err != nil {
		return nil, ErrReportNotFound
	}
	return &report, nil
}

// ReportResponse assembles a report for the wire: the fields of the deploy
// task that produced it, and the name of the project it belongs to.
//
// A project that is gone does not fail the report: the name is left empty and
// the rest of the report is still served. A report outlives the project it
// was captured for often enough that refusing to show it would lose the
// finding.
func (s *ReportService) ReportResponse(ctx context.Context, report model.Report) (ReportResponse, error) {
	var task model.DeployTask
	if err := s.DB.WithContext(ctx).First(&task, report.TaskID).Error; err != nil {
		return ReportResponse{}, err
	}
	var project model.Project
	if err := s.DB.WithContext(ctx).Select("id", "name").First(&project, report.ProjectID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return ReportResponse{}, err
	}
	// Rows written before the capture path seeded the list hold JSON null. Serve
	// them as an empty array so a report that failed or was skipped still renders.
	issues := report.Issues
	if issues == nil {
		issues = []model.ReportIssue{}
	}
	return ReportResponse{
		ID: report.ID, Type: report.Type, ProjectID: report.ProjectID, ProjectName: project.Name,
		TaskID: report.TaskID, TriggerType: task.TriggerType, Branch: task.Branch,
		CommitID: report.CommitID, BeforeCommitID: report.BeforeCommitID, DeployStatus: task.Status,
		Status: report.Status, Conclusion: report.Conclusion, Summary: report.Summary,
		Issues: issues, Markdown: report.Markdown, ErrorMessage: report.ErrorMessage,
		ShareEnabled: report.ShareEnabled, CreatedAt: report.CreatedAt, UpdatedAt: report.UpdatedAt,
	}, nil
}
