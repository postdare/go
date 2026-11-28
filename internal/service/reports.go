package service

import (
	"context"

	"github.com/hellodeveye/postdare-go/internal/app/report"
	"github.com/hellodeveye/postdare-go/internal/model"
)

// The report domain lives in internal/app/report. What is left here is the
// wiring the deploy pipeline needs: a report is captured as a deploy stage, so
// the stage runner hands the capture to the report layer and reads the outcome
// from there.

// runReportCommandStage runs a command stage whose stdout is a structured report
// and records the result as a model.Report.
//
// The capture itself -- parsing, validating, trimming the diff excerpts and
// storing the report -- belongs to the report application layer. The stage
// runner only decides which kind of stage this is and what the deploy does with
// the outcome.
//
// A report is an artifact of the deploy, not a gate on it, so a failed capture
// is recorded on the Report row and leaves the deploy outcome alone: the
// capture never fails the stage.
func (s *Service) runReportCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name, command, reportType string) (stageOutcome, error) {
	s.Reports.RunReportCommandStage(ctx, project, task, name, command, reportType)
	return stageOK, nil
}

// stageCommandEnv is injected into every command stage so scripts can locate
// the project checkout and the commit range the task is deploying.
func stageCommandEnv(project model.Project, task model.DeployTask) map[string]string {
	return report.StageCommandEnv(project, task)
}
