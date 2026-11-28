package task

import (
	"context"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/notifier"
	"github.com/hellodeveye/postdare-go/internal/runner"
)

// runOutboundWebhookStage sends the deploy's outcome to a chat channel.
//
// A notification card that links to the report needs the report's share link,
// so the stage asks the report layer for it. The link is only asked for when
// the card template is one that shows a link: a plain text message has
// nowhere to put it.
func (s *TaskService) runOutboundWebhookStage(ctx context.Context, project model.Project, task *model.DeployTask, name string, cfg model.OutboundWebhookStageConfig) (stageOutcome, error) {
	canceled, err := s.isCanceled(ctx, task.ID)
	if err != nil {
		return stageFailed, err
	}
	if canceled {
		return stageCanceled, nil
	}
	stage := s.startStage(ctx, task, name)
	webhookURL := strings.TrimSpace(cfg.URL)
	if webhookURL == "" {
		now := time.Now()
		stage.Status = model.StageSkipped
		stage.FinishedAt = &now
		_ = s.DB.WithContext(ctx).Save(&stage).Error
		runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "stage skipped: outbound webhook url is empty")
		return stageOK, nil
	}
	cfg.URL = webhookURL
	var report *model.Report
	reportURL := ""
	if cfg.Template == notifier.TemplateFeishuReportCard {
		var found model.Report
		if queryErr := s.DB.WithContext(ctx).Where("task_id = ? AND type = ?", task.ID, model.ReportTypeAIReview).First(&found).Error; queryErr == nil {
			report = &found
			// Ensure, never rotate: two notification stages on one task must link
			// to the same report, and the earlier card's button must keep working.
			if s.Reports != nil {
				if shared, url, shareErr := s.Reports.EnsureReportShare(ctx, found.ID); shareErr == nil {
					report = &shared
					reportURL = url
				}
			}
		}
	}
	err = s.Notifier.SendOutboundWebhookWithReport(project, *task, cfg, report, reportURL)
	now := time.Now()
	stage.FinishedAt = &now
	if err != nil {
		exit := 1
		stage.ExitCode = &exit
		stage.Status = model.StageFailed
		stage.ErrorMessage = err.Error()
		_ = s.DB.WithContext(ctx).Save(&stage).Error
		runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "outbound webhook failed: "+err.Error())
		return stageFailed, err
	}
	exit := 0
	stage.ExitCode = &exit
	stage.Status = model.StageSuccess
	_ = s.DB.WithContext(ctx).Save(&stage).Error
	runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "outbound webhook sent")
	return stageOK, nil
}
