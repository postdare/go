package report

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

func TestReportCapturePersistsStructuredReport(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "app", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/1.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	payload := `{"report_type":"ai_review","status":"success","conclusion":"issues_found","summary":"one issue","issues":[{"severity":"high","title":"race","location":"main.go:10"}],"markdown":"# Review"}`
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "printf '%s' '"+payload+"'", model.ReportTypeAIReview); err != nil {
		t.Fatal(err)
	}
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.ReportSuccess || row.Conclusion != "issues_found" || len(row.Issues) != 1 || row.CommitID != "HEAD" {
		t.Fatalf("unexpected report: %+v", row)
	}
	logBytes, err := os.ReadFile(task.LogFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logBytes), "# Review") {
		t.Fatal("captured report stdout leaked into deploy log")
	}
}

func TestInvalidReportDoesNotFailDeployOutcome(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "invalid", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/2.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "printf not-json", model.ReportTypeAIReview); err != nil {
		t.Fatalf("report errors must not alter deploy outcome: %v", err)
	}
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.ReportFailed || !strings.Contains(row.ErrorMessage, "invalid JSON") {
		t.Fatalf("unexpected failed report: %+v", row)
	}
}

func TestRollbackReportIsSkipped(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "rollback-report", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerRollback, Status: model.TaskRollbacked, LogFile: svc.Config.Deploy.LogDir + "/3.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	_ = svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "exit 99", model.ReportTypeAIReview)
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.ReportSkipped {
		t.Fatalf("expected skipped, got %s", row.Status)
	}
}

func TestWebhookReportWithoutCommitRangeIsRecordedFailed(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "missing-commit", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerWebhook, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/4.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "exit 99", model.ReportTypeAIReview); err != nil {
		t.Fatal(err)
	}
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.ReportFailed || !strings.Contains(row.ErrorMessage, "commit") {
		t.Fatalf("unexpected report: %+v", row)
	}
}

// A report stage's capture_as value chooses the report type, and the capture
// script must declare the same type. The legacy "report" spelling still means
// an AI review so existing project configurations keep working.
func TestCaptureAsSelectsReportType(t *testing.T) {
	if got := model.NormalizeReportType("report"); got != model.ReportTypeAIReview {
		t.Fatalf("legacy capture_as must stay an AI review, got %q", got)
	}
	if got := model.NormalizeReportType(" AI_Review "); got != model.ReportTypeAIReview {
		t.Fatalf("capture_as should normalize to a report type, got %q", got)
	}
	if got := model.NormalizeReportType("perf_scan"); got != "" {
		t.Fatalf("unknown capture_as must be rejected, got %q", got)
	}

	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "capture-as", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/5.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	payload := `{"report_type":"perf_scan","status":"success","conclusion":"passed","issues":[],"markdown":""}`
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "printf '%s' '"+payload+"'", model.ReportTypeAIReview); err != nil {
		t.Fatal(err)
	}
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Type != model.ReportTypeAIReview {
		t.Fatalf("report must be stored under the stage's type, got %q", row.Type)
	}
	if row.Status != model.ReportFailed || !strings.Contains(row.ErrorMessage, "report_type") {
		t.Fatalf("a mismatched report_type must be rejected: %+v", row)
	}
	// Naming the rule without the output leaves nothing to look at: a script that
	// sent the wrong type and one that sent a fragment of a report read alike.
	if !strings.Contains(row.ErrorMessage, "perf_scan") {
		t.Fatalf("the error must quote the output it rejected: %q", row.ErrorMessage)
	}
}

// A notification link must survive being asked for again: a task with two
// outbound webhook stages would otherwise leave the first card's button dead.
func TestEnsureReportShareReusesLinkAndRotateInvalidatesIt(t *testing.T) {
	svc, _ := newTestReportService(t)
	svc.Config.JWT.Secret = "test-secret"
	svc.Config.Server.PublicURL = "https://postdare.example.com/"
	row := model.Report{Type: model.ReportTypeAIReview, ProjectID: 1, TaskID: 1, Status: model.ReportSuccess}
	if err := svc.DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	_, first, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "https://postdare.example.com/reports/1#token=") {
		t.Fatalf("unexpected share url %q", first)
	}
	_, second, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("ensure must reuse the live link:\n first=%s\nsecond=%s", first, second)
	}

	var stored model.Report
	if err := svc.DB.First(&stored, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	token := strings.SplitN(first, "#token=", 2)[1]
	if strings.Contains(stored.ShareSalt, token) || stored.ShareTokenHash != HashReportToken(token) {
		t.Fatal("the raw share token must not be stored, only its digest")
	}

	_, rotated, rotatedURL, err := svc.RotateReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rotated == token || rotatedURL == first {
		t.Fatal("rotate must invalidate the previous link")
	}
	_, afterRotate, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterRotate != rotatedURL {
		t.Fatal("ensure must hand out the link rotate just created")
	}
}

// Re-capturing a report keeps its share link alive, so a link already delivered
// to a chat channel still resolves.
func TestSaveReportPreservesShareState(t *testing.T) {
	svc, _ := newTestReportService(t)
	svc.Config.JWT.Secret = "test-secret"
	row := model.Report{Type: model.ReportTypeAIReview, ProjectID: 1, TaskID: 7, Status: model.ReportSuccess}
	if err := svc.DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	_, url, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}

	recaptured := model.Report{Type: model.ReportTypeAIReview, ProjectID: 1, TaskID: 7, Status: model.ReportSuccess, Summary: "second run"}
	if err := svc.saveReport(context.Background(), &recaptured); err != nil {
		t.Fatal(err)
	}
	_, afterSave, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterSave != url {
		t.Fatalf("re-capture must not break the share link:\nbefore=%s\n after=%s", url, afterSave)
	}
}

// Rotating jwt.secret orphans the salts drawn under the old one. Ensure must
// notice the derived token no longer verifies and mint a working link instead of
// handing out one that resolves to nothing.
func TestEnsureReportShareRecoversFromSecretRotation(t *testing.T) {
	svc, _ := newTestReportService(t)
	svc.Config.JWT.Secret = "original-secret"
	row := model.Report{Type: model.ReportTypeAIReview, ProjectID: 1, TaskID: 3, Status: model.ReportSuccess}
	if err := svc.DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.EnsureReportShare(context.Background(), row.ID); err != nil {
		t.Fatal(err)
	}

	svc.Config.JWT.Secret = "rotated-secret"
	_, url, err := svc.EnsureReportShare(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.SplitN(url, "#token=", 2)[1]
	var stored model.Report
	if err := svc.DB.First(&stored, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ShareTokenHash != HashReportToken(token) {
		t.Fatal("ensure handed out a link the public endpoint would reject")
	}
}

// Diff excerpts are evidence for one finding, so they are capped per issue and
// across the report -- and trimming a review's evidence must never discard the
// review itself.
func TestDiffHunksAreCappedNotRejected(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("+line\n", maxIssueDiffHunkLines+20), "\n")
	issues := normalizeReportIssues([]model.ReportIssue{
		{Severity: "high", Title: "long", DiffHunk: long},
		{Severity: "low", Title: "short", DiffHunk: "@@ -1 +1 @@\n-a\n+b"},
		{Severity: "low", Title: "none"},
	})
	if len(issues) != 3 {
		t.Fatalf("issues must survive trimming, got %d", len(issues))
	}
	if lines := strings.Split(issues[0].DiffHunk, "\n"); len(lines) != maxIssueDiffHunkLines+1 {
		t.Fatalf("over-long hunk should be cut to the cap plus a marker, got %d lines", len(lines))
	}
	if !strings.HasSuffix(issues[0].DiffHunk, diffHunkTruncatedMarker) {
		t.Fatal("a cut excerpt must say it was cut")
	}
	if issues[1].DiffHunk != "@@ -1 +1 @@\n-a\n+b" {
		t.Fatalf("a hunk within the cap must be kept verbatim: %q", issues[1].DiffHunk)
	}
	if issues[2].DiffHunk != "" {
		t.Fatal("an issue without an excerpt must stay without one")
	}
}

func TestDiffHunkBudgetDropsLaterExcerpts(t *testing.T) {
	// Each excerpt is within the per-issue cap but together they overrun the
	// report budget, so the later ones lose their excerpt and keep their finding.
	wide := strings.TrimSuffix(strings.Repeat(strings.Repeat("x", 900)+"\n", 30), "\n")
	issues := make([]model.ReportIssue, 5)
	for i := range issues {
		issues[i] = model.ReportIssue{Severity: "high", Title: "issue", DiffHunk: wide}
	}
	normalized := normalizeReportIssues(issues)
	carried := 0
	for _, issue := range normalized {
		if issue.DiffHunk != diffHunkOmittedMarker {
			carried += len(issue.DiffHunk)
		}
	}
	if carried > maxReportDiffHunkBytes {
		t.Fatalf("excerpts must stay within the report budget, got %d bytes", carried)
	}
	if normalized[0].DiffHunk == "" || normalized[0].DiffHunk == diffHunkOmittedMarker {
		t.Fatal("the budget should be spent on the earliest issues")
	}
	last := normalized[len(normalized)-1].DiffHunk
	if last != diffHunkOmittedMarker {
		t.Fatalf("an excerpt past the budget must say it was omitted, got %q", last)
	}
	for _, issue := range normalized {
		if issue.Title != "issue" {
			t.Fatal("dropping an excerpt must not drop the finding")
		}
	}
}

// A failed or skipped capture never reaches normalizeReportIssues, and a nil
// slice persists as JSON null, which breaks any client that iterates the list.
func TestFailedReportStillHasAnIssueList(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "null-issues", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	for i, command := range []string{"printf not-json", "exit 7", ""} {
		task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/n.log"}
		if err := svc.DB.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		if err := svc.RunReportCommandStage(context.Background(), project, &task, "review", command, model.ReportTypeAIReview); err != nil {
			t.Fatal(err)
		}
		var stored model.Report
		if err := svc.DB.Where("task_id = ?", task.ID).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Issues == nil {
			t.Fatalf("case %d (%q): a stored report must carry a list, not null", i, command)
		}
	}
}

// An invalid-JSON failure must say what the script printed, not only how the
// parser objected: the output is the part that says where to look.
func TestInvalidJSONErrorShowsWhatTheScriptPrinted(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "preview", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/p.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "review",
		`printf '%s' '{"report_type":"ai_review"} and a trailing sentence'`, model.ReportTypeAIReview); err != nil {
		t.Fatal(err)
	}
	var stored model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored.ErrorMessage, "trailing sentence") {
		t.Fatalf("the error must quote the output it could not parse: %q", stored.ErrorMessage)
	}
}

func TestCapturePreviewIsBoundedAndReadable(t *testing.T) {
	if got := capturePreview([]byte("   \n  ")); got != "(no output)" {
		t.Fatalf("blank output should say so, got %s", got)
	}
	long := capturePreview([]byte(strings.Repeat("x", 500)))
	if len([]rune(long)) > 210 {
		t.Fatalf("preview must stay short, got %d runes", len([]rune(long)))
	}
	if !strings.HasSuffix(long, "…\"") {
		t.Fatalf("a cut preview must show it was cut: %s", long)
	}
}

// The report layer asks the deploy what commits it covers, rather than
// computing the range itself. The deploy owns the rule -- the commit ids are
// columns of the deploy's own row -- so a report that describes a range the
// deploy did not state is a report that describes the wrong thing.
func TestTheReportAsksTheDeployForTheCommitRange(t *testing.T) {
	svc, _ := newTestReportService(t)
	project := model.Project{Name: "app", ProjectKey: "asked", AppDir: t.TempDir(), GitProvider: model.GitProviderGitHub, Branch: "main"}
	if err := svc.DB.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	task := model.DeployTask{ProjectID: project.ID, TriggerType: model.TriggerManual, Status: model.TaskSuccess, LogFile: svc.Config.Deploy.LogDir + "/asked.log"}
	if err := svc.DB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	// The deploy the layer is wired to says something other than what the
	// layer would have computed on its own.
	svc.Deploy = askingDeploy{}
	payload := `{"report_type":"ai_review","status":"success","conclusion":"clean","summary":"ok","issues":[],"markdown":""}`
	if err := svc.RunReportCommandStage(context.Background(), project, &task, "ai_review", "printf '%s' '"+payload+"'", model.ReportTypeAIReview); err != nil {
		t.Fatal(err)
	}
	var row model.Report
	if err := svc.DB.Where("task_id = ?", task.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.CommitID != "asked-target" || row.BeforeCommitID != "asked-base" {
		t.Fatalf("expected the range the deploy stated, got %q..%q", row.BeforeCommitID, row.CommitID)
	}
}

// askingDeploy is a deploy that states a commit range of its own, so a test
// can tell the difference between the range the deploy stated and the one the
// report layer would have computed for itself.
type askingDeploy struct{}

func (askingDeploy) CommitRange(task model.DeployTask) (string, string) {
	return "asked-base", "asked-target"
}

func (askingDeploy) CommandEnv(project model.Project, task model.DeployTask) map[string]string {
	base, target := askingDeploy{}.CommitRange(task)
	return map[string]string{
		"POSTDARE_TASK_ID":          "1",
		"POSTDARE_TRIGGER_TYPE":     task.TriggerType,
		"POSTDARE_PROJECT_DIR":      project.AppDir,
		"POSTDARE_COMMIT_ID":        target,
		"POSTDARE_BEFORE_COMMIT_ID": base,
	}
}
