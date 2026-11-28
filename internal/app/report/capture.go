package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/runner"
	"gorm.io/gorm"
)

const maxReportOutputBytes int64 = 2 * 1024 * 1024

const (
	// A diff excerpt exists to make one finding checkable, not to carry the diff.
	// Neither limit ever rejects a review or a finding: an excerpt past the line
	// cap is cut, and one the report budget cannot hold is replaced by a note
	// saying so, because an excerpt that vanishes silently reads as a finding that
	// never had one.
	maxIssueDiffHunkLines  = 40
	maxReportDiffHunkBytes = 64 * 1024

	diffHunkTruncatedMarker = "... truncated"
	diffHunkOmittedMarker   = "... excerpt omitted: report excerpt budget reached"
)

type capturedReport struct {
	ReportType   string              `json:"report_type"`
	Status       string              `json:"status"`
	Conclusion   string              `json:"conclusion"`
	Summary      string              `json:"summary"`
	Issues       []model.ReportIssue `json:"issues"`
	Markdown     string              `json:"markdown"`
	ErrorMessage string              `json:"error_message"`
}

// RunReportCommandStage runs a command stage whose stdout is a structured report
// and records the result as a model.Report. reportType comes from the stage's
// capture_as value and is both the stored type and the contract the script's
// report_type field must match.
//
// It always reports success to its caller: a report is an artifact of the
// deploy, not a gate on it, so a failed capture is recorded on the Report row
// and left there. The error it returns is therefore always nil -- the capture
// outcome is on the report and on the deploy stage, not in the return value.
func (s *ReportService) RunReportCommandStage(ctx context.Context, project model.Project, task *model.DeployTask, name, command, reportType string) error {
	stage := s.Stages.StartStage(ctx, task, name)
	finish := func(status string, err error) {
		now := time.Now()
		stage.Status = status
		stage.FinishedAt = &now
		exit := 0
		if err != nil {
			exit = 1
			stage.ErrorMessage = err.Error()
		}
		stage.ExitCode = &exit
		_ = s.Stages.SaveStage(context.Background(), stage)
	}

	base, target, err := s.commitRange(*task)
	if err != nil {
		return err
	}
	report := model.Report{
		Type:           reportType,
		ProjectID:      project.ID,
		TaskID:         task.ID,
		CommitID:       target,
		BeforeCommitID: base,
		Status:         model.ReportFailed,
		// A failed or skipped capture never reaches normalizeReportIssues, so seed
		// the list here: a nil slice persists as JSON null and clients that expect
		// an array break on it.
		Issues: []model.ReportIssue{},
	}
	// fail records why the capture produced no report, on the Report row and in
	// the deploy log, then closes the stage.
	fail := func(err error) error {
		report.ErrorMessage = err.Error()
		_ = s.saveReport(context.Background(), &report)
		finish(model.StageFailed, err)
		runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "report capture failed: "+err.Error())
		return nil
	}

	if task.TriggerType == model.TriggerRollback {
		report.Status = model.ReportSkipped
		report.Conclusion = "skipped"
		report.Summary = "Report is skipped for rollback tasks."
		_ = s.saveReport(context.Background(), &report)
		finish(model.StageSkipped, nil)
		runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "report skipped for rollback task")
		return nil
	}
	if strings.TrimSpace(command) == "" {
		return fail(fmt.Errorf("report command is empty"))
	}
	if task.TriggerType == model.TriggerWebhook && (!validCommit(base) || !validCommit(target)) {
		return fail(fmt.Errorf("webhook report requires before and target commit ids"))
	}

	runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "report capture started")
	env, err := s.commandEnv(project, *task)
	if err != nil {
		return fail(err)
	}
	raw, err := s.Runner.RunCapture(ctx, task.ID, name, command, env, maxReportOutputBytes)
	if err != nil {
		return fail(err)
	}
	var captured capturedReport
	if err := json.Unmarshal(raw, &captured); err != nil {
		return fail(fmt.Errorf("report command returned invalid JSON: %w; output began %s", err, capturePreview(raw)))
	}
	// The preview matters as much here as on a parse failure: "report_type must be
	// \"ai_review\"" names the rule the output broke and nothing about the output,
	// which leaves an operator with no way to tell a script that sent the wrong
	// type from one that sent a fragment of a report.
	if err := validateCapturedReport(captured, reportType); err != nil {
		return fail(fmt.Errorf("%w; output began %s", err, capturePreview(raw)))
	}

	report.Status = normalizeReportStatus(captured.Status)
	report.Conclusion = strings.TrimSpace(captured.Conclusion)
	report.Summary = strings.TrimSpace(captured.Summary)
	report.Issues = normalizeReportIssues(captured.Issues)
	report.Markdown = captured.Markdown
	report.ErrorMessage = strings.TrimSpace(captured.ErrorMessage)
	if report.Status == model.ReportFailed && report.ErrorMessage == "" {
		report.ErrorMessage = "the report command reported a failure"
	}
	if err := s.saveReport(context.Background(), &report); err != nil {
		finish(model.StageFailed, err)
		return nil
	}
	switch report.Status {
	case model.ReportFailed:
		finish(model.StageFailed, fmt.Errorf("%s", report.ErrorMessage))
	case model.ReportSkipped:
		finish(model.StageSkipped, nil)
	default:
		finish(model.StageSuccess, nil)
	}
	runner.AppendLog(task.LogFile, s.Hub, task.ID, name, "report captured")
	return nil
}

// saveReport stores a report, replacing the one a previous capture of the same
// task and type left behind.
//
// The share state is carried over: re-capturing a report must not break a
// link that was already handed out.
func (s *ReportService) saveReport(ctx context.Context, report *model.Report) error {
	var existing model.Report
	err := s.DB.WithContext(ctx).Where("task_id = ? AND type = ?", report.TaskID, report.Type).First(&existing).Error
	if err == nil {
		report.ID = existing.ID
		report.CreatedAt = existing.CreatedAt
		report.ShareEnabled = existing.ShareEnabled
		report.ShareSalt = existing.ShareSalt
		report.ShareTokenHash = existing.ShareTokenHash
		return s.DB.WithContext(ctx).Save(report).Error
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return s.DB.WithContext(ctx).Create(report).Error
}

// capturePreview quotes the head of a capture's stdout for an error message.
// Without it an operator sees only how the parser objected and not what the
// script actually printed, which is the part that says where to look.
func capturePreview(raw []byte) string {
	const maxPreviewRunes = 200
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "(no output)"
	}
	runes := []rune(text)
	if len(runes) > maxPreviewRunes {
		return strconv.Quote(string(runes[:maxPreviewRunes]) + "…")
	}
	return strconv.Quote(text)
}

func validateCapturedReport(report capturedReport, reportType string) error {
	if report.ReportType != reportType {
		return fmt.Errorf("report_type must be %q", reportType)
	}
	switch strings.ToLower(strings.TrimSpace(report.Status)) {
	case model.ReportSuccess, model.ReportFailed, model.ReportSkipped:
	default:
		return fmt.Errorf("report status must be success, failed or skipped")
	}
	if strings.TrimSpace(report.Conclusion) == "" {
		return fmt.Errorf("report conclusion is required")
	}
	for i, issue := range report.Issues {
		if strings.TrimSpace(issue.Title) == "" {
			return fmt.Errorf("report issue %d title is required", i)
		}
		if !model.IsSeverity(issue.Severity) {
			return fmt.Errorf("report issue %d severity is invalid", i)
		}
	}
	return nil
}

// commitRange is the range of commits the capture reports on.
//
// The deploy owns the rule -- the commit ids are columns of the deploy's own
// row -- so it is asked for through the port rather than computed here. A
// report layer with no deploy to ask cannot say what it covers, so it says
// so rather than guessing.
func (s *ReportService) commitRange(task model.DeployTask) (string, string, error) {
	if s.Deploy == nil {
		return "", "", fmt.Errorf("the report layer has no deploy to ask for the commit range")
	}
	base, target := s.Deploy.CommitRange(task)
	return base, target, nil
}

// commandEnv is the environment the capture's command runs with.
//
// It is the same environment the deploy runs its own command stages with, so
// a capture script and a deploy script see the same task. The deploy owns it,
// so it is asked for through the port.
func (s *ReportService) commandEnv(project model.Project, task model.DeployTask) (map[string]string, error) {
	if s.Deploy == nil {
		return nil, fmt.Errorf("the report layer has no deploy to ask for the command environment")
	}
	return s.Deploy.CommandEnv(project, task), nil
}

// validCommit rejects both an empty commit id and the all-zero sha that Git
// hosts send as the "before" commit when a branch is first created.
func validCommit(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && strings.Trim(value, "0") != ""
}

func normalizeReportStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case model.ReportFailed:
		return model.ReportFailed
	case model.ReportSkipped:
		return model.ReportSkipped
	default:
		return model.ReportSuccess
	}
}

func normalizeReportIssues(issues []model.ReportIssue) []model.ReportIssue {
	if issues == nil {
		return []model.ReportIssue{}
	}
	budget := maxReportDiffHunkBytes
	for i := range issues {
		issues[i].Severity = model.NormalizeSeverity(issues[i].Severity)
		issues[i].DiffHunk = trimDiffHunk(issues[i].DiffHunk, &budget)
	}
	return issues
}

// trimDiffHunk caps one excerpt at maxIssueDiffHunkLines and draws what remains
// from the report-wide budget. Both cuts are marked: a reader must be able to
// tell a shortened excerpt, and an omitted one, from a finding that simply came
// without evidence. Only an issue that carried no excerpt gets an empty string.
func trimDiffHunk(hunk string, budget *int) string {
	if strings.TrimSpace(hunk) == "" {
		return ""
	}
	lines := strings.Split(hunk, "\n")
	truncated := false
	if len(lines) > maxIssueDiffHunkLines {
		lines = lines[:maxIssueDiffHunkLines]
		truncated = true
	}
	trimmed := strings.Join(lines, "\n")
	if len(trimmed) > *budget {
		return diffHunkOmittedMarker
	}
	*budget -= len(trimmed)
	if truncated {
		trimmed += "\n" + diffHunkTruncatedMarker
	}
	return trimmed
}
