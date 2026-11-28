package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/middleware"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"github.com/hellodeveye/postdare-go/internal/wire"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// The MCP token is accepted on every /api/v1 route, so "which writes may it
// perform" is a question about the whole API surface, not about whichever
// handler remembered to ask.
//
// This test answers that question without a whitelist. It reads the routes the
// router actually registered, works out which of them are writes, and asks the
// server -- with the MCP token -- whether each one is gated. A new endpoint
// added tomorrow is swept the day it lands, with no edit here.
//
// The three things it pins down:
//
//   - with mcp.allow_mutation_tools=false, every secured write answers
//     403 MCP_MUTATION_DISABLED, and nothing on disk changes;
//   - with the flag on but no confirmation, every secured write answers
//     422 CONFIRM_REQUIRED;
//   - with the flag on and a confirmation, the gate lets the request through --
//     whatever the handler then makes of it.
//
// The first two are the security property. The third is what keeps the gate
// from being a wall: the MCP token must still be able to do its job once the
// operator has switched it on.

const mcpGateSweepToken = "mcp-gate-sweep-token"

// pathParamPattern matches a gin path parameter such as ":issue_id".
var pathParamPattern = regexp.MustCompile(`:[A-Za-z_][A-Za-z0-9_]*`)

// writeMethods are the HTTP methods that change something. Everything else --
// GET and HEAD in practice -- is a read, and the MCP token may read.
var writeMethods = map[string]bool{
	http.MethodPost:   true,
	http.MethodPatch:  true,
	http.MethodPut:    true,
	http.MethodDelete: true,
}

// mcpGateFixture is a seeded server and the ids its routes point at.
type mcpGateFixture struct {
	db      *gorm.DB
	router  *gin.Engine
	project model.Project
	board   model.Board
	issue   model.Issue
	comment model.IssueComment
	task    model.DeployTask
	report  model.Report
}

// params maps a route parameter name to a seeded row, so a sweep reaches a
// resource that really exists. A sweep against ids that do not exist would
// prove nothing: the handler would answer 404 and the gate would never be
// reached.
func (f *mcpGateFixture) params() map[string]string {
	return map[string]string{
		"project_id":    fmt.Sprintf("%d", f.project.ID),
		"board_id":      fmt.Sprintf("%d", f.board.ID),
		"issue_id":      fmt.Sprintf("%d", f.issue.ID),
		"comment_id":    fmt.Sprintf("%d", f.comment.ID),
		"task_id":       fmt.Sprintf("%d", f.task.ID),
		"report_id":     fmt.Sprintf("%d", f.report.ID),
		"attachment_id": fmt.Sprintf("%d", 1),
	}
}

// concretePath replaces every parameter in a route pattern with a seeded id.
func (f *mcpGateFixture) concretePath(pattern string) string {
	ids := f.params()
	return pathParamPattern.ReplaceAllStringFunc(pattern, func(name string) string {
		if id, ok := ids[name]; ok {
			return id
		}
		return "1"
	})
}

// setupMCPGateFixture builds a server whose MCP token is the only credential
// the sweep uses, with one row of every kind a write endpoint touches.
func setupMCPGateFixture(t *testing.T, allowMutations bool) *mcpGateFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(
		&model.Board{},
		&model.Issue{},
		&model.IssueComment{},
		&model.Attachment{},
		&model.User{},
		&model.Project{},
		&model.DeployTask{},
		&model.DeployTaskStage{},
		&model.Report{},
		&model.Setting{},
	); err != nil {
		t.Fatal(err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("human-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.User{Username: "human", PasswordHash: string(hash), Role: "admin"}).Error; err != nil {
		t.Fatal(err)
	}

	appDir := t.TempDir()
	project := model.Project{
		Name:        "demo",
		ProjectKey:  "demo",
		GitProvider: model.GitProviderGitee,
		Branch:      "main",
		AppDir:      appDir,
		RollbackCmd: "true",
	}
	if err := database.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	board := model.Board{Name: "Engineering", Key: "ENG", IssueSeq: 1}
	if err := database.Create(&board).Error; err != nil {
		t.Fatal(err)
	}
	issue := model.Issue{
		BoardID:  board.ID,
		Number:   1,
		Title:    "seeded",
		Status:   model.IssueBacklog,
		Priority: model.IssuePriorityNone,
		Position: "a",
	}
	if err := database.Create(&issue).Error; err != nil {
		t.Fatal(err)
	}
	authorID := uint64(1)
	comment := model.IssueComment{IssueID: issue.ID, AuthorID: &authorID, Body: "seeded comment"}
	if err := database.Create(&comment).Error; err != nil {
		t.Fatal(err)
	}
	// A terminal task: the project stays deletable, so "the delete did not
	// happen" is a statement about the gate rather than about a conflict.
	task := model.DeployTask{
		ProjectID:   project.ID,
		TriggerType: model.TriggerManual,
		GitProvider: model.GitProviderGitee,
		Branch:      "main",
		Status:      model.TaskSuccess,
	}
	if err := database.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	report := model.Report{
		Type:       model.ReportTypeAIReview,
		ProjectID:  project.ID,
		TaskID:     task.ID,
		Status:     model.ReportSuccess,
		Conclusion: "clean",
		Summary:    "seeded",
	}
	if err := database.Create(&report).Error; err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-jwt-secret"
	cfg.JWT.ExpireHours = 72
	cfg.DataDir = dataDir
	cfg.Deploy.LogDir = dataDir + "/logs"
	cfg.MCP.Enabled = true
	cfg.MCP.APIToken = mcpGateSweepToken
	cfg.MCP.AllowMutationTools = allowMutations

	hub := sse.NewHub()
	router := gin.New()
	server := wire.New(database, cfg, hub, zap.NewNop())
	RegisterRoutes(router, New(server, ""))

	// The teardown has to happen in this order, and the order is the whole
	// point.
	//
	// The sweep calls every write route, and two of them start a deploy: the
	// deploy task and the rollback task. Those run on goroutines of their
	// own, and the goroutine queries the database and writes the deploy log
	// file. So at the end of the test there is a goroutine still running
	// against the world the test is about to take apart.
	//
	// If the database is closed first, the goroutine's next query fails
	// against a closed database; if the temporary directory is removed first,
	// the goroutine's next log write lands in a directory that is being
	// deleted. Both are races against the teardown, and both are visible:
	// the log write turns into "TempDir RemoveAll cleanup: directory not
	// empty", which fails the test at a rate of about one run in fifty.
	//
	// So the tasks are stopped and waited for FIRST. The wait is the point:
	// "stopped" is not "finished", and the goroutine is only finished when
	// the wait group it registered with has come back empty.
	//
	// Cleanup functions run last-in-first-out, so the order wanted here --
	// stop the tasks, then close the database, then let t.TempDir remove the
	// directories -- is the order the registrations are made in reverse.
	// The database close is registered first so it runs second, and the
	// shutdown is registered last so it runs first.
	t.Cleanup(func() {
		if sqlDB, err := database.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Errorf("the deploy tasks did not stop: %v", err)
		}
	})

	return &mcpGateFixture{
		db:      database,
		router:  router,
		project: project,
		board:   board,
		issue:   issue,
		comment: comment,
		task:    task,
		report:  report,
	}
}

// gateExemptRoutes returns the routes the MCP write gate does not close.
//
// The list comes from the middleware itself, so the sweep and the gate can
// never disagree about what is exempt. That is also why the set is pinned by
// its own test: a gate that quietly exempted a third route would leave the
// sweep green, so TestMCPGateExemptsOnlyTheHarmlessAuthRoutes asserts the
// exact contents and the exact size.
//
// The exempt routes are not "writes the sweep skips". They are routes with
// their own asserted behaviour -- see TestTheExemptAuthRoutesAnswerAsTheyDid
// BeforeTheGate.
func gateExemptRoutes() map[string]string {
	return middleware.GateExemptRoutes()
}

// isGateExemptRoute reports whether the route is one the gate does not close.
func isGateExemptRoute(route routeSpec) bool {
	_, exempt := gateExemptRoutes()[route.method+" "+route.path]
	return exempt
}

// securedWriteRoutes returns every write route the router serves under
// /api/v1 that requires a bearer token.
//
// The route list comes from the running router, so it cannot drift from the
// routes that exist. Which of them are secured is decided by asking the server:
// a route on the secured group answers 401 without a token, and a route on the
// public group does not. That keeps the test from carrying a hand-maintained
// list of what is and is not public.
//
// The list is every secured write route, exempt ones included: the sweep
// needs to see the whole surface so it can assert that the exempt set is
// exactly the two routes it expects and no more.
//
// /mcp is not part of the REST surface: it is the MCP transport itself, mounted
// on its own group outside /api/v1, and its tool calls re-enter the REST API
// in process -- where this gate applies. So the sweep covers /api/v1 only.
func securedWriteRoutes(t *testing.T, fixture *mcpGateFixture) []routeSpec {
	t.Helper()
	var found []routeSpec
	for _, route := range fixture.router.Routes() {
		if !writeMethods[route.Method] {
			continue
		}
		if !strings.HasPrefix(route.Path, "/api/v1/") {
			continue
		}
		request := httptest.NewRequest(route.Method, route.Path, strings.NewReader(""))
		recorder := httptest.NewRecorder()
		fixture.router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			// Public: reachable without a token, so not part of the gated
			// surface. Login and the webhook callbacks live here.
			continue
		}
		found = append(found, routeSpec{method: route.Method, path: route.Path})
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].path == found[j].path {
			return found[i].method < found[j].method
		}
		return found[i].path < found[j].path
	})
	return found
}

// sweepRequest is one call in the sweep: the body to send and the content
// type it arrives as.
type sweepRequest struct {
	body        string
	contentType string
}

// sweepBodies gives each endpoint a body that reaches its handler.
//
// A generic JSON object is the default, so an endpoint added tomorrow is swept
// even though nothing here knows about it. The bodies that matter -- the
// destructive ones -- are spelled out, because "the gate refused it" and "the
// gate refused it and nothing was destroyed" are different claims and only the
// second one is worth making.
func sweepBodies(t *testing.T, fixture *mcpGateFixture) map[string]sweepRequest {
	t.Helper()
	upload := func() sweepRequest {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("file", "shot.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(onePixelPNG()); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return sweepRequest{body: buf.String(), contentType: writer.FormDataContentType()}
	}
	_ = fixture
	return map[string]sweepRequest{
		"POST /api/v1/projects":                    {body: `{"name":"from mcp","project_key":"from-mcp","app_dir":"/tmp/from-mcp"}`},
		"PATCH /api/v1/projects/:project_id":       {body: `{"name":"renamed by mcp"}`},
		"POST /api/v1/boards":                      {body: `{"name":"from mcp","key":"MCPB"}`},
		"PATCH /api/v1/boards/:board_id":           {body: `{"name":"renamed by mcp"}`},
		"POST /api/v1/issues/:issue_id/move":       {body: `{"status":"done"}`},
		"PATCH /api/v1/issues/:issue_id":           {body: `{"priority":"urgent"}`},
		"PATCH /api/v1/issue-comments/:comment_id": {body: `{"body":"rewritten by mcp"}`},
		"POST /api/v1/issues/:issue_id/comments":   {body: `{"body":"posted by mcp"}`},
		"POST /api/v1/boards/:board_id/issues":     {body: `{"title":"from mcp"}`},
		"POST /api/v1/attachments":                 upload(),
		"PATCH /api/v1/settings":                   {body: `{"theme":"dark"}`},
	}
}

// onePixelPNG is a valid one-pixel PNG, so the attachment endpoint really
// stores a file when it is allowed to.
func onePixelPNG() []byte {
	return []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}
}

// callSweep performs one request as the MCP actor.
func callSweep(t *testing.T, fixture *mcpGateFixture, method string, path string, body sweepRequest, confirm bool) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body.body))
	if body.contentType != "" {
		request.Header.Set("Content-Type", body.contentType)
	} else {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+mcpGateSweepToken)
	if confirm {
		// The confirmation travels in the query string so one mechanism works
		// for every body shape, including the multipart upload, whose body
		// cannot carry a JSON field.
		separator := "?"
		if strings.Contains(path, "?") {
			separator = "&"
		}
		request = httptest.NewRequest(method, path+separator+"confirm=true", strings.NewReader(body.body))
		if body.contentType != "" {
			request.Header.Set("Content-Type", body.contentType)
		} else {
			request.Header.Set("Content-Type", "application/json")
		}
		request.Header.Set("Authorization", "Bearer "+mcpGateSweepToken)
	}
	recorder := httptest.NewRecorder()
	fixture.router.ServeHTTP(recorder, request)
	return recorder
}

// counts is the state of the tables a write endpoint would touch.
type gateCounts struct {
	projects    int64
	boards      int64
	issues      int64
	comments    int64
	attachments int64
	tasks       int64
	reports     int64
	settings    int64
}

func snapshotCounts(t *testing.T, db *gorm.DB) gateCounts {
	t.Helper()
	var counts gateCounts
	for _, pair := range []struct {
		model interface{}
		count *int64
	}{
		{&model.Project{}, &counts.projects},
		{&model.Board{}, &counts.boards},
		{&model.Issue{}, &counts.issues},
		{&model.IssueComment{}, &counts.comments},
		{&model.Attachment{}, &counts.attachments},
		{&model.DeployTask{}, &counts.tasks},
		{&model.Report{}, &counts.reports},
		{&model.Setting{}, &counts.settings},
	} {
		if err := db.Model(pair.model).Count(pair.count).Error; err != nil {
			t.Fatal(err)
		}
	}
	return counts
}

// rowsSurvive asserts that the seeded rows are all still there and that no new
// row appeared anywhere.
//
// This is the part that matters for the destructive endpoints. A 403 is only
// meaningful if the thing that would have been destroyed is still standing:
// an endpoint that answers 403 after it has already deleted the row has
// refused nothing.
func rowsSurvive(t *testing.T, fixture *mcpGateFixture, before gateCounts) {
	t.Helper()
	after := snapshotCounts(t, fixture.db)
	if after != before {
		t.Fatalf("the database changed under a refused request:\n  before %+v\n  after  %+v", before, after)
	}
	var count int64
	if err := fixture.db.Model(&model.Project{}).Where("id = ?", fixture.project.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("the project was deleted by a refused request")
	}
	if err := fixture.db.Model(&model.Board{}).Where("id = ?", fixture.board.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("the board was deleted by a refused request")
	}
	if err := fixture.db.Model(&model.Issue{}).Where("id = ?", fixture.issue.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("the issue was deleted by a refused request")
	}
	if err := fixture.db.Model(&model.IssueComment{}).Where("id = ?", fixture.comment.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("the comment was deleted by a refused request")
	}
	if err := fixture.db.Model(&model.DeployTask{}).Where("id = ?", fixture.task.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("the deploy task was deleted by a refused request")
	}
	var report model.Report
	if err := fixture.db.First(&report, fixture.report.ID).Error; err != nil {
		t.Fatal(err)
	}
	if report.ShareEnabled {
		t.Fatalf("the report was published by a refused request")
	}
}

// The gate is the boundary. With the switch off, the MCP token may read
// anything and write nothing -- and "write nothing" has to be true of the
// database, not just of the status code.
func TestMCPTokenCannotWriteAnySecuredEndpointWhileMutationsAreDisabled(t *testing.T) {
	fixture := setupMCPGateFixture(t, false)
	routes := securedWriteRoutes(t, fixture)
	if len(routes) < 20 {
		t.Fatalf("the sweep found only %d secured write routes; the router looks wrong", len(routes))
	}
	t.Logf("sweeping %d secured write routes", len(routes))

	bodies := sweepBodies(t, fixture)
	before := snapshotCounts(t, fixture.db)

	gated := 0
	for _, route := range routes {
		key := route.method + " " + route.path
		if isGateExemptRoute(route) {
			// The exempt routes are asserted on their own terms, in
			// TestTheExemptAuthRoutesAnswerAsTheyDidBeforeTheGate.
			continue
		}
		gated++
		body, known := bodies[key]
		if !known {
			// An endpoint nobody has written a body for is still swept, with a
			// generic one. The gate refuses on the method and the actor, not
			// on the payload.
			body = sweepRequest{body: `{}`}
		}
		recorder := callSweep(t, fixture, route.method, fixture.concretePath(route.path), body, false)
		if recorder.Code != http.StatusForbidden {
			t.Errorf("%s: got %d %s, want 403", key, recorder.Code, recorder.Body.String())
			continue
		}
		if !strings.Contains(recorder.Body.String(), apierr.MCP_MUTATION_DISABLED) {
			t.Errorf("%s: 403 without MCP_MUTATION_DISABLED: %s", key, recorder.Body.String())
		}
	}
	// The count is exact, not a floor. The sweep covers every secured write
	// route except the ones the gate itself exempts, so this number can only
	// move when a route is added or an exemption changes -- and either of
	// those has to be a deliberate change, not a side effect of a refactor.
	if want := len(routes) - len(gateExemptRoutes()); gated != want {
		t.Fatalf("gated %d of the %d secured write routes, want %d; every route except the %d exempt ones must be gated",
			gated, len(routes), want, len(gateExemptRoutes()))
	}

	rowsSurvive(t, fixture, before)
}

// The switch on its own is not permission: a call still has to say what it is
// about to do. Without the confirmation every write is refused the same way.
func TestMCPWriteNeedsConfirmationWhenMutationsAreEnabled(t *testing.T) {
	fixture := setupMCPGateFixture(t, true)
	routes := securedWriteRoutes(t, fixture)
	bodies := sweepBodies(t, fixture)
	before := snapshotCounts(t, fixture.db)

	gated := 0
	for _, route := range routes {
		key := route.method + " " + route.path
		if isGateExemptRoute(route) {
			continue
		}
		gated++
		body, known := bodies[key]
		if !known {
			body = sweepRequest{body: `{}`}
		}
		recorder := callSweep(t, fixture, route.method, fixture.concretePath(route.path), body, false)
		if recorder.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d %s, want 422", key, recorder.Code, recorder.Body.String())
			continue
		}
		if !strings.Contains(recorder.Body.String(), apierr.CONFIRM_REQUIRED) {
			t.Errorf("%s: 422 without CONFIRM_REQUIRED: %s", key, recorder.Body.String())
		}
	}
	// The count is exact, not a floor. The sweep covers every secured write
	// route except the ones the gate itself exempts, so this number can only
	// move when a route is added or an exemption changes -- and either of
	// those has to be a deliberate change, not a side effect of a refactor.
	if want := len(routes) - len(gateExemptRoutes()); gated != want {
		t.Fatalf("gated %d of the %d secured write routes, want %d; every route except the %d exempt ones must be gated",
			gated, len(routes), want, len(gateExemptRoutes()))
	}

	rowsSurvive(t, fixture, before)
}

// The gate is a gate, not a wall. Once the operator has switched mutations on
// and the call carries its confirmation, the request must reach the handler:
// the MCP token has to be able to do the work it exists to do.
//
// What the handler then answers is its own business. What matters is that the
// answer is not one of the gate's refusals.
func TestMCPWriteIsLetThroughWithConfirmation(t *testing.T) {
	fixture := setupMCPGateFixture(t, true)
	routes := securedWriteRoutes(t, fixture)
	bodies := sweepBodies(t, fixture)

	gated := 0
	for _, route := range routes {
		key := route.method + " " + route.path
		if isGateExemptRoute(route) {
			continue
		}
		gated++
		body, known := bodies[key]
		if !known {
			body = sweepRequest{body: `{}`}
		}
		recorder := callSweep(t, fixture, route.method, fixture.concretePath(route.path), body, true)
		bodyText := recorder.Body.String()
		if strings.Contains(bodyText, apierr.MCP_MUTATION_DISABLED) {
			t.Errorf("%s: the gate refused a confirmed call: %s", key, bodyText)
		}
		if strings.Contains(bodyText, apierr.CONFIRM_REQUIRED) {
			t.Errorf("%s: the gate asked for confirmation it was given: %s", key, bodyText)
		}
	}
	// The count is exact, not a floor. The sweep covers every secured write
	// route except the ones the gate itself exempts, so this number can only
	// move when a route is added or an exemption changes -- and either of
	// those has to be a deliberate change, not a side effect of a refactor.
	if want := len(routes) - len(gateExemptRoutes()); gated != want {
		t.Fatalf("gated %d of the %d secured write routes, want %d; every route except the %d exempt ones must be gated",
			gated, len(routes), want, len(gateExemptRoutes()))
	}
}

// The gate's exemptions are the one place where the sweep could quietly lose
// coverage: a route added to the exempt list stops being swept, and nothing
// else in this file would notice. So the exempt set is pinned here -- the
// exact routes and the exact number of them.
//
// Two routes are exempt, and both are in the answer below. A third exemption
// has to be written down here, with its reason, before it is allowed to
// exist.
func TestMCPGateExemptsOnlyTheHarmlessAuthRoutes(t *testing.T) {
	exempt := gateExemptRoutes()

	want := map[string]string{
		"POST /api/v1/auth/logout":  "No side effect",
		"PUT /api/v1/auth/password": "no user id",
	}

	if len(exempt) != len(want) {
		t.Fatalf("the gate exempts %d routes, want %d: %v", len(exempt), len(want), exempt)
	}
	for route, reasonFragment := range want {
		reason, ok := exempt[route]
		if !ok {
			t.Errorf("%s is not exempt; the gate closes it: %v", route, exempt)
			continue
		}
		if !strings.Contains(reason, reasonFragment) {
			t.Errorf("%s is exempt, but its reason does not mention %q: %s", route, reasonFragment, reason)
		}
	}
	for route := range exempt {
		if _, ok := want[route]; !ok {
			t.Errorf("%s is exempt but is not one of the two routes that may be; "+
				"either remove the exemption or add it to this test with its reason", route)
		}
	}
}

// The exempt routes answer what they answered before the gate existed.
//
// The point of exempting them is that the gate was wrong about them, not
// that the gate may be lenient about them. So the answer is the base
// answer, and these are the two shapes:
//
//   - POST /auth/logout answers 200 {"ok": true}. It has no side effect:
//     the JWT is stateless and the server keeps no session to revoke.
//
//   - PUT /auth/password answers 401 UNAUTHORIZED. The MCP actor has no
//     user id, so the handler refuses. Gating it would have changed the
//     error code of an existing route -- 401 UNAUTHORIZED to 403
//     MCP_MUTATION_DISABLED -- without protecting anything, because the
//     answer is the same either way.
//
// The error code is part of the route's contract, so it is asserted here.
func TestTheExemptAuthRoutesAnswerAsTheyDidBeforeTheGate(t *testing.T) {
	fixture := setupMCPGateFixture(t, false)

	recorder := callSweep(t, fixture, http.MethodPost, "/api/v1/auth/logout", sweepRequest{}, false)
	if recorder.Code != http.StatusOK {
		t.Fatalf("logout: got %d %s, want 200", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), apierr.MCP_MUTATION_DISABLED) {
		t.Fatalf("logout: the gate refused a call with no side effect: %s", recorder.Body.String())
	}

	recorder = callSweep(t, fixture, http.MethodPut, "/api/v1/auth/password",
		sweepRequest{body: `{"old_password":"old","new_password":"new-password"}`}, false)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("password: got %d %s, want 401", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), apierr.UNAUTHORIZED) {
		t.Fatalf("password: 401 without UNAUTHORIZED: %s", recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), apierr.MCP_MUTATION_DISABLED) {
		t.Fatalf("password: the gate refused a route that answers 401 anyway: %s", recorder.Body.String())
	}
}

// The confirmation in the request body is the shape the MCP tools use, so it
// has to keep working: the tools send {"confirm": true} inside the JSON.
func TestMCPConfirmationInTheJSONBodyStillWorks(t *testing.T) {
	fixture := setupMCPGateFixture(t, true)

	recorder := callSweep(t, fixture, http.MethodPost, fmt.Sprintf("/api/v1/boards/%d/issues", fixture.board.ID),
		sweepRequest{body: `{"title":"confirmed","confirm":true}`}, false)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("confirmed create: got %d %s", recorder.Code, recorder.Body.String())
	}
	var created struct {
		Data struct {
			ID uint64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.ID == 0 {
		t.Fatalf("no issue id in %s", recorder.Body.String())
	}
}

// The upload is multipart, so its body cannot carry a JSON field. The
// confirmation travels beside it, and without it the upload is refused -- but
// the file must not be stored either way.
func TestMCPAttachmentUploadNeedsConfirmationAndStoresNothingWhenRefused(t *testing.T) {
	fixture := setupMCPGateFixture(t, false)
	body := sweepBodies(t, fixture)["POST /api/v1/attachments"]

	recorder := callSweep(t, fixture, http.MethodPost, "/api/v1/attachments", body, false)
	if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), apierr.MCP_MUTATION_DISABLED) {
		t.Fatalf("upload: got %d %s", recorder.Code, recorder.Body.String())
	}
	var count int64
	if err := fixture.db.Model(&model.Attachment{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("the upload was stored despite the gate: %d attachments", count)
	}

	fixture = setupMCPGateFixture(t, true)
	recorder = callSweep(t, fixture, http.MethodPost, "/api/v1/attachments", body, false)
	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), apierr.CONFIRM_REQUIRED) {
		t.Fatalf("unconfirmed upload: got %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = callSweep(t, fixture, http.MethodPost, "/api/v1/attachments", body, true)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("confirmed upload: got %d %s", recorder.Code, recorder.Body.String())
	}
}

// The gate is about the token's actor, not about the endpoint. A signed-in
// person writes the same routes with no confirmation and no objection.
func TestJWTUserIsNotAffectedByTheMCPMutationGate(t *testing.T) {
	fixture := setupMCPGateFixture(t, true)

	login := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"human","password":"human-password"}`))
	login.Header.Set("Content-Type", "application/json")
	loginResponse := httptest.NewRecorder()
	fixture.router.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login: got %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	var session struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}

	for _, route := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/boards", `{"name":"Human Board","key":"HUM"}`},
		{http.MethodPatch, fmt.Sprintf("/api/v1/issues/%d", fixture.issue.ID), `{"priority":"urgent"}`},
		{http.MethodPatch, "/api/v1/settings", `{"theme":"dark"}`},
	} {
		request := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+session.Data.Token)
		recorder := httptest.NewRecorder()
		fixture.router.ServeHTTP(recorder, request)
		if strings.Contains(recorder.Body.String(), apierr.MCP_MUTATION_DISABLED) ||
			strings.Contains(recorder.Body.String(), apierr.CONFIRM_REQUIRED) {
			t.Errorf("%s %s: the gate answered a signed-in user: %s", route.method, route.path, recorder.Body.String())
		}
	}
}

// closeNotifyRecorder is a ResponseRecorder that also tells gin when the
// client has gone away. gin needs that to hold an SSE connection open, and
// the plain recorder does not implement it.
//
// It also reports when the stream opened. gin's Stream asks the writer for
// its CloseNotify channel before it writes anything, and the stream handler
// sets the event-stream headers before it calls Stream -- so that call is
// the point where the headers are already on the recorder.
//
// That makes it a safe signal to wait on, and it is a signal rather than a
// poll: the recorder's header map has no lock of its own, so reading it
// from the test's goroutine while the handler is writing it is a data race.
// The header is read here instead, in the handler's own goroutine, and the
// content type is published through the channel -- a channel receive orders
// the write ahead of the read, so the test can look at it safely.
type closeNotifyRecorder struct {
	*httptest.ResponseRecorder
	closed      chan bool
	streamOpen  chan struct{}
	openOnce    sync.Once
	contentType string
}

func newCloseNotifyRecorder() *closeNotifyRecorder {
	return &closeNotifyRecorder{
		ResponseRecorder: httptest.NewRecorder(),
		closed:           make(chan bool),
		streamOpen:       make(chan struct{}),
	}
}

func (r *closeNotifyRecorder) CloseNotify() <-chan bool {
	r.openOnce.Do(func() {
		// Read in the handler's goroutine, where the header was written.
		r.contentType = r.ResponseRecorder.Header().Get("Content-Type")
		close(r.streamOpen)
	})
	return r.closed
}

// The stream endpoints take the token in the query string, because
// EventSource cannot set a header. That path is a read, and reads are not
// gated -- so the gate must not have broken the way a browser subscribes.
//
// A refused subscription would answer 403 before the stream opens, which is
// what this checks for.
func TestSSEStreamWithMCPTokenInTheQueryStringStillOpens(t *testing.T) {
	fixture := setupMCPGateFixture(t, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request := httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/boards/%d/stream?access_token=%s", fixture.board.ID, mcpGateSweepToken), nil).
		WithContext(ctx)
	recorder := newCloseNotifyRecorder()

	// The handler subscribes and then holds the connection open on the hub,
	// so the request is served on a goroutine and released when the test is
	// done with it.
	done := make(chan struct{})
	go func() {
		fixture.router.ServeHTTP(recorder, request)
		close(done)
	}()

	// Wait for the stream to open on the recorder's own signal. Polling the
	// header instead would read the recorder's header map while the handler
	// is writing it, which is a data race.
	deadline := time.After(5 * time.Second)
	select {
	case <-recorder.streamOpen:
	case <-done:
		// The handler is finished, so the recorder can be read safely here.
		if recorder.Code == http.StatusForbidden {
			t.Fatalf("the gate refused a read: %d %s", recorder.Code, recorder.Body.String())
		}
		t.Fatalf("the stream handler returned instead of holding the connection open: %d %s",
			recorder.Code, recorder.Body.String())
	case <-deadline:
		// The handler is still writing to the recorder, so let it finish
		// before reading anything back out of it.
		cancel()
		<-done
		t.Fatalf("the stream never opened: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.contentType; got != "text/event-stream" {
		t.Fatalf("the stream answered with %q, want text/event-stream", got)
	}

	// Let the handler finish rather than leaking a goroutine past the test.
	// The recorder is only read after this, because the handler is writing
	// to it until it returns.
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream handler did not return after the request was cancelled")
	}

	if recorder.Code == http.StatusForbidden {
		t.Fatalf("the gate refused a read: %d %s", recorder.Code, recorder.Body.String())
	}
}
