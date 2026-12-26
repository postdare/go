package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The API surface is split in two: five routes are deliberately reachable
// without a token, and everything else hangs off the "secured" group, which
// carries middleware.Auth and the password-readiness check.
//
// The split is only as good as the discipline behind it. Adding
// `api.GET("/xxx", ...)` to the api group makes a public endpoint out of
// nothing -- no compile error, no runtime error, no test failure. A caller
// with no token reads the endpoint. This test reads router.go the way a
// reviewer would, and refuses any public route that is not on the list below.

const routerSourcePath = "router.go"

type routeSpec struct {
	method string
	path   string
}

// publicRoutes is the complete set of routes reachable without a bearer
// token. Each entry carries the reason it is public, because "why is this
// one allowed to be open" is the question a future change has to answer.
var publicRoutes = map[routeSpec]string{
	{"GET", "/version"}:                       "Build info. A client asks before it has a token; it exposes the version and the Go runtime version and nothing else.",
	{"POST", "/auth/login"}:                   "This is how a caller obtains a token. It cannot require one.",
	{"POST", "/webhooks/gitee/:project_key"}:  "Inbound webhook callback. Gitee cannot present a session token; it is authenticated by its own X-Gitee-Token / X-Git-Osc-Token secret instead.",
	{"POST", "/webhooks/github/:project_key"}: "Inbound webhook callback. GitHub cannot present a session token; it is authenticated by an X-Hub-Signature-256 HMAC instead.",
	{"GET", "/public/reports/:report_id"}:     "Shared report page for a reader with no account. It is authenticated by the report's own share token in the X-Report-Token header, not by a bearer token.",
}

// securedRoutes must not be reachable without a token either. This list is
// checked for completeness only -- the AST scan below finds the secured
// group by reading the source, so a route added to the group does not have to
// be listed here to be covered.
//
// It is kept explicit because the failure this test guards against is
// "someone moved a route to the wrong group". If the secured group grows a
// route, the list grows with it, and a route that leaves the secured group
// without leaving this list is a red test rather than a silent public
// endpoint.
var securedRoutes = map[routeSpec]bool{
	{"GET", "/auth/me"}:                              true,
	{"POST", "/auth/logout"}:                         true,
	{"PUT", "/auth/password"}:                        true,
	{"GET", "/projects"}:                             true,
	{"POST", "/projects"}:                            true,
	{"GET", "/projects/:project_id"}:                 true,
	{"PATCH", "/projects/:project_id"}:               true,
	{"DELETE", "/projects/:project_id"}:              true,
	{"POST", "/projects/:project_id/deploy-tasks"}:   true,
	{"GET", "/projects/:project_id/branches"}:       true,
	{"POST", "/projects/:project_id/rollback-tasks"}: true,
	{"GET", "/projects/:project_id/app-logs"}:        true,
	{"GET", "/projects/:project_id/app-logs/stream"}: true,
	{"GET", "/deploy-tasks"}:                         true,
	{"GET", "/deploy-tasks/:task_id"}:                true,
	{"GET", "/deploy-tasks/:task_id/stages"}:         true,
	{"GET", "/deploy-tasks/:task_id/logs"}:           true,
	{"GET", "/deploy-tasks/:task_id/logs/stream"}:    true,
	{"POST", "/deploy-tasks/:task_id/cancel"}:        true,
	{"GET", "/deploy-tasks/:task_id/analysis"}:       true,
	{"GET", "/deploy-tasks/:task_id/reports"}:        true,
	{"GET", "/reports/:report_id"}:                   true,
	{"POST", "/reports/:report_id/share"}:            true,
	{"DELETE", "/reports/:report_id/share"}:          true,
	{"GET", "/boards"}:                               true,
	{"POST", "/boards"}:                              true,
	{"GET", "/boards/:board_id"}:                     true,
	{"PATCH", "/boards/:board_id"}:                   true,
	{"DELETE", "/boards/:board_id"}:                  true,
	{"GET", "/boards/:board_id/issues"}:              true,
	{"POST", "/boards/:board_id/issues"}:             true,
	{"GET", "/boards/:board_id/labels"}:              true,
	{"GET", "/boards/:board_id/stream"}:              true,
	{"GET", "/issues/meta"}:                          true,
	{"GET", "/issues/:issue_id"}:                     true,
	{"PATCH", "/issues/:issue_id"}:                   true,
	{"DELETE", "/issues/:issue_id"}:                  true,
	{"POST", "/issues/:issue_id/move"}:               true,
	{"GET", "/issues/:issue_id/comments"}:            true,
	{"POST", "/issues/:issue_id/comments"}:           true,
	{"PATCH", "/issue-comments/:comment_id"}:         true,
	{"DELETE", "/issue-comments/:comment_id"}:        true,
	{"GET", "/users"}:                                true,
	{"POST", "/attachments"}:                         true,
	{"GET", "/attachments/:attachment_id"}:           true,
	{"GET", "/webhook-events"}:                       true,
	{"GET", "/webhook-events/:event_id"}:             true,
	{"GET", "/dashboard/summary"}:                    true,
	{"GET", "/dashboard/recent-deploy-tasks"}:        true,
	{"GET", "/settings"}:                             true,
	{"PATCH", "/settings"}:                           true,
}

// routeGroup describes what the AST scan found for one gin group variable.
type routeGroup struct {
	// variable is the gin group identifier, e.g. "api" or "secured".
	variable string
	// prefix is the path prefix the group was created with, e.g. "/api/v1".
	prefix string
	// routes are the routes registered directly on the group.
	routes []routeSpec
	// middlewares are the middleware expressions passed to Use() on the group.
	middlewares []string
}

// parseRouterGroups reads router.go and reports, per group variable, the
// routes registered on it and the middleware it carries.
//
// It reads the source rather than the runtime gin engine on purpose. The
// runtime can tell you that a route exists, but not that it was registered on
// the *public* group instead of the secured one -- by then the difference is
// already invisible. The source keeps the distinction.
func parseRouterGroups(t *testing.T) map[string]routeGroup {
	t.Helper()
	source, err := os.ReadFile(routerSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", routerSourcePath, err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), routerSourcePath, source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", routerSourcePath, err)
	}

	groups := map[string]routeGroup{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "RegisterRoutes" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			stmt, ok := node.(*ast.AssignStmt)
			if !ok || len(stmt.Lhs) != 1 || len(stmt.Rhs) != 1 {
				return true
			}
			lhs, ok := stmt.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			group := groups[lhs.Name]
			group.variable = lhs.Name
			switch rhs := stmt.Rhs[0].(type) {
			case *ast.CallExpr:
				// api := r.Group("/api/v1")
				if len(rhs.Args) > 0 {
					group.prefix = stringLiteral(rhs.Args[0])
				}
			case *ast.BinaryExpr:
				// secured := api.Group("")
				group.prefix = exprString(rhs.X)
			}
			groups[lhs.Name] = group
			return true
		})

		// Route registrations and Use() calls are expressions inside the
		// function body; they are matched by their receiver name.
		for _, stmt := range fn.Body.List {
			exprStmt, ok := stmt.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := exprStmt.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok {
				continue
			}
			group := groups[recv.Name]
			group.variable = recv.Name
			switch sel.Sel.Name {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
				if len(call.Args) < 2 {
					continue
				}
				group.routes = append(group.routes, routeSpec{
					method: sel.Sel.Name,
					path:   stringLiteral(call.Args[0]),
				})
			case "Use":
				for _, arg := range call.Args {
					group.middlewares = append(group.middlewares, exprString(arg))
				}
			}
			groups[recv.Name] = group
		}
	}
	return groups
}

// stringLiteral returns the value of a string literal argument, or "".
func stringLiteral(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return value
}

// exprString renders an expression back to a readable form, so a middleware
// call can be asserted on by name.
func exprString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprString(e.X) + "." + e.Sel.Name
	case *ast.CallExpr:
		name := exprString(e.Fun)
		args := make([]string, 0, len(e.Args))
		for _, arg := range e.Args {
			args = append(args, exprString(arg))
		}
		return name + "(" + strings.Join(args, ", ") + ")"
	case *ast.BasicLit:
		return e.Value
	case *ast.UnaryExpr:
		return exprString(e.X)
	}
	return ""
}

// A route on the public group is a route anyone can call. The list is
// explicit, so adding one is a deliberate act with a reason attached.
func TestPublicRoutesAreExactlyTheWhitelistedOnes(t *testing.T) {
	groups := parseRouterGroups(t)
	public, ok := groups["api"]
	if !ok {
		t.Fatal("router.go no longer defines the api group")
	}
	if public.prefix != "/api/v1" {
		t.Fatalf("the api group is mounted at %q, expected /api/v1", public.prefix)
	}

	var unexpected []string
	for _, route := range public.routes {
		if _, ok := publicRoutes[route]; !ok {
			unexpected = append(unexpected, route.method+" "+route.path)
		}
	}
	if len(unexpected) > 0 {
		sort.Strings(unexpected)
		t.Fatalf("these routes are registered on the public api group and would be reachable without a token:\n  %s\n"+
			"Move them onto the secured group, or add them to publicRoutes in %s with the reason they must stay open.",
			strings.Join(unexpected, "\n  "), routerSourcePath)
	}

	// The other direction: a whitelisted route that no longer exists means the
	// list has rotted. Leaving it would let the next person re-add the route
	// without anyone noticing the whitelist had stopped meaning anything.
	var missing []string
	for route := range publicRoutes {
		found := false
		for _, registered := range public.routes {
			if registered == route {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, route.method+" "+route.path)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("publicRoutes lists routes that are no longer registered on the api group:\n  %s\nRemove them from the whitelist.",
			strings.Join(missing, "\n  "))
	}
}

// The secured group is only secure while it carries the middleware. Both
// Use() calls are asserted on the source, because a runtime probe would pass
// for the wrong reason: a route could 401 for want of a token while the
// group has no auth middleware at all.
func TestSecuredGroupCarriesAuthAndPasswordReady(t *testing.T) {
	groups := parseRouterGroups(t)
	secured, ok := groups["secured"]
	if !ok {
		t.Fatal("router.go no longer defines the secured group")
	}

	joined := strings.Join(secured.middlewares, "\n")
	if !strings.Contains(joined, "middleware.Auth(") {
		t.Fatalf("the secured group does not carry middleware.Auth; its Use() calls are:\n  %s",
			strings.Join(secured.middlewares, "\n  "))
	}
	if !strings.Contains(joined, "RequirePasswordReady") {
		t.Fatalf("the secured group does not carry h.RequirePasswordReady; its Use() calls are:\n  %s",
			strings.Join(secured.middlewares, "\n  "))
	}

	// Every route the secured group serves must also appear in the explicit
	// securedRoutes list, so a route that moves out of the group is caught
	// even when it lands on a group nobody watches.
	var missing []string
	for _, route := range secured.routes {
		if !securedRoutes[route] {
			missing = append(missing, route.method+" "+route.path)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("routes registered on the secured group that are not in securedRoutes:\n  %s\n"+
			"Add them to the list so the two stay in step.", strings.Join(missing, "\n  "))
	}
	var extra []string
	for route := range securedRoutes {
		found := false
		for _, registered := range secured.routes {
			if registered == route {
				found = true
				break
			}
		}
		if !found {
			extra = append(extra, route.method+" "+route.path)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Fatalf("securedRoutes lists routes that are no longer registered on the secured group:\n  %s",
			strings.Join(extra, "\n  "))
	}
}

// The /mcp endpoint is mounted outside the API prefix and takes the MCP
// token only. It is a separate group, so it needs its own assertion.
func TestMCPGroupCarriesAuth(t *testing.T) {
	source, err := os.ReadFile(routerSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", routerSourcePath, err)
	}
	text := string(source)
	if !strings.Contains(text, `r.Group("/mcp")`) {
		t.Fatal("the /mcp endpoint is no longer mounted on its own group")
	}
	if !strings.Contains(text, "endpoint.Use(middleware.Auth(h.Config))") {
		t.Fatal("the /mcp group no longer carries middleware.Auth")
	}
}

// The MCP endpoint is registered by a helper, not inline in RegisterRoutes.
// The helper still has to guard itself, so it is checked here rather than
// trusted.
func TestMCPEndpointRegistrationIsGuarded(t *testing.T) {
	source, err := os.ReadFile(routerSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", routerSourcePath, err)
	}
	text := string(source)
	if !strings.Contains(text, "if !h.Config.MCP.Enabled {") {
		t.Fatal("the /mcp endpoint is no longer gated on mcp.enabled")
	}
}

// The path the API is mounted under is a contract: the web client, the MCP
// server and the CLI script all build paths from it.
func TestAPIPrefixIsStable(t *testing.T) {
	groups := parseRouterGroups(t)
	api, ok := groups["api"]
	if !ok {
		t.Fatal("router.go no longer defines the api group")
	}
	if api.prefix != "/api/v1" {
		t.Fatalf("the api group is mounted at %q, expected /api/v1", api.prefix)
	}
	// The router source is read relative to the package directory; make sure
	// the path the test resolved is the file we think it is, so a moved file
	// fails loudly instead of silently finding nothing.
	if _, err := os.Stat(filepath.Join(".", routerSourcePath)); err != nil {
		t.Fatalf("router source not found at %s: %v", routerSourcePath, err)
	}
}
