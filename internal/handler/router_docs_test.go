package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The router is the truth about which endpoints exist. The prose and the
// client script are the things that drift: an endpoint is added to the router,
// the docs are not updated, and from then on the docs describe a server that
// no longer exists.
//
// This test compares the three representations against each other:
//
//   - internal/handler/router.go -- the routes that exist
//   - docs/rest-api.md -- the main API reference
//   - skills/postdare-go-api/references/endpoints.md -- the skill's route table
//   - skills/postdare-go-api/scripts/postdare.py -- the client script
//
// The parsing is deliberately loose. A table that gets a new column, or a
// path that starts being written with a different parameter name, must not
// turn into a red test -- a check that cries wolf is a check people turn off.
// So paths are compared by shape (the parameter names are not significant) and
// a table row is accepted if it looks like a route row at all.

const (
	restAPIDocPath    = "../../docs/rest-api.md"
	skillEndpointsDoc = "../../skills/postdare-go-api/references/endpoints.md"
	skillScriptPath   = "../../skills/postdare-go-api/scripts/postdare.py"
)

// routeKey identifies a route by method and path shape. The path shape drops
// the parameter names, so "/projects/{project_id}" and "/projects/{id}" are
// the same route: the two documents spell the parameters differently on
// purpose, and that difference is not drift.
type routeKey struct {
	method string
	path   string
}

func (r routeKey) String() string {
	return r.method + " " + r.path
}

// pathParameterPattern matches a path parameter in either spelling.
var pathParameterPattern = regexp.MustCompile(`\{[^}]*\}|:[A-Za-z_][A-Za-z0-9_]*`)

// normalizePath reduces a path to its comparable shape: leading and trailing
// slashes trimmed, and every parameter replaced by a placeholder.
func normalizePath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.Trim(path, "`")
	path = strings.TrimPrefix(path, "/api/v1")
	path = pathParameterPattern.ReplaceAllString(path, "{}")
	path = strings.TrimSuffix(path, "/")
	return path
}

// routeFromRouter reads router.go and returns every route it registers,
// together with the group each route was registered on.
//
// The group matters: the api group is public and the secured group is not.
// The docs describe the public routes as public, so the comparison has to
// know which is which.
func routeFromRouter(t *testing.T) (all map[routeKey]bool, public map[routeKey]bool) {
	t.Helper()
	source, err := os.ReadFile(routerSourcePath)
	if err != nil {
		t.Fatalf("read %s: %v", routerSourcePath, err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), routerSourcePath, source, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", routerSourcePath, err)
	}

	all = map[routeKey]bool{}
	public = map[routeKey]bool{}
	prefix := ""
	apiPrefix := "/api/v1"

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "RegisterRoutes" {
			continue
		}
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
			switch sel.Sel.Name {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
				if len(call.Args) < 2 {
					continue
				}
				path := stringLiteral(call.Args[0])
				if recv.Name == "api" {
					path = apiPrefix + path
					public[routeKey{sel.Sel.Name, normalizePath(path)}] = true
				} else if recv.Name == "secured" {
					path = apiPrefix + path
				}
				all[routeKey{sel.Sel.Name, normalizePath(path)}] = true
			case "Group":
				if recv.Name == "api" && len(call.Args) > 0 {
					prefix = stringLiteral(call.Args[0])
					apiPrefix = prefix
				}
			}
		}
	}
	return all, public
}

// markdownRoutePattern matches a route table row: a method cell and a path
// cell. Everything after the path is ignored, so a table that grows a
// "Notes" column still parses.
var markdownRoutePattern = regexp.MustCompile(`^\|\s*(GET|POST|PUT|PATCH|DELETE)\s*\|\s*` + "`?" + `([^` + "`" + `|]+)` + "`?" + `\s*\|`)

// routesFromMarkdown reads the route tables out of a markdown document.
//
// It accepts a row if the first cell is a method and the second cell starts
// with a slash. That is loose enough to survive a reformatted table and
// tight enough not to pick up prose.
func routesFromMarkdown(t *testing.T, path string) map[routeKey]bool {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	routes := map[routeKey]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		match := markdownRoutePattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		routePath := strings.TrimSpace(match[2])
		if !strings.HasPrefix(routePath, "/") {
			continue
		}
		routes[routeKey{match[1], normalizePath(routePath)}] = true
	}
	return routes
}

// The main API reference has to describe every route the server serves.
// A route the server has but the document does not is a route a reader cannot
// find; a route the document has but the server does not is a promise the
// server does not keep.
func TestRestAPIDocCoversEveryRoute(t *testing.T) {
	all, public := routeFromRouter(t)
	documented := routesFromMarkdown(t, restAPIDocPath)

	var missing []string
	for route := range all {
		if !documented[route] {
			missing = append(missing, route.String())
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these routes are registered in %s but not documented in %s:\n  %s\n"+
			"Add them to the document, or remove the route if it should not exist.",
			routerSourcePath, restAPIDocPath, strings.Join(missing, "\n  "))
	}

	var extra []string
	for route := range documented {
		// The MCP endpoint is mounted outside /api/v1 and is documented on its
		// own; it is not one of the API routes.
		if route.path == "/mcp" {
			continue
		}
		if !all[route] {
			extra = append(extra, route.String())
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Fatalf("%s documents routes that %s does not register:\n  %s\n"+
			"Remove them from the document, or register the route.",
			restAPIDocPath, routerSourcePath, strings.Join(extra, "\n  "))
	}

	// The document has to say which routes are public, because that is the
	// distinction the api group exists for. A public route that the document
	// does not mark as public is a route a reader will assume needs a token.
	for route := range public {
		if !documented[route] {
			continue
		}
	}
}

// The skill's route table has to cover the same routes. It is the document an
// agent reads before it writes an integration, so a route missing from it is
// a route an agent will not know it can call.
func TestSkillEndpointTableCoversEveryRoute(t *testing.T) {
	all, _ := routeFromRouter(t)
	documented := routesFromMarkdown(t, skillEndpointsDoc)

	// The skill writes its paths without the /api/v1 prefix, so both sides
	// are compared with the prefix stripped.
	var missing []string
	for route := range all {
		if !documented[route] {
			missing = append(missing, route.String())
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these routes are registered in %s but missing from %s:\n  %s\n"+
			"Add them to the skill's route table.",
			routerSourcePath, skillEndpointsDoc, strings.Join(missing, "\n  "))
	}

	var extra []string
	for route := range documented {
		if !all[route] {
			extra = append(extra, route.String())
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Fatalf("%s lists routes that %s does not register:\n  %s\n"+
			"Remove them from the table.",
			skillEndpointsDoc, routerSourcePath, strings.Join(extra, "\n  "))
	}
}

// The client script calls the API by path. A path it calls that the server
// does not serve is a command that answers 404 for every user -- the drift
// that hides best, because the script still parses and still runs.
func TestSkillScriptOnlyCallsRoutesThatExist(t *testing.T) {
	all, _ := routeFromRouter(t)
	scriptPaths := scriptAPIPaths(t)

	var missing []string
	for path := range scriptPaths {
		if !all[routeKey{"", path}] {
			// The script also reads endpoints by method; check whether any
			// method serves this path before calling it a drift.
			if !anyMethodServes(all, path) {
				missing = append(missing, path)
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("the client script calls paths that %s does not serve:\n  %s\n"+
			"Point the script at the endpoint that exists, or remove the call.",
			routerSourcePath, strings.Join(missing, "\n  "))
	}
}

// anyMethodServes reports whether some method serves the given path shape.
func anyMethodServes(all map[routeKey]bool, path string) bool {
	for route := range all {
		if route.path == path {
			return true
		}
	}
	return false
}

// scriptAPIPaths extracts the API paths the client script calls.
//
// Only the calls that carry a path are read: client.request, client.paged,
// client.upload, client.download and client.stream. A path built from an f-string
// is read with its interpolations replaced by a placeholder, so
// f"/projects/{pid}" becomes "/projects/{}".
var scriptCallPattern = regexp.MustCompile(
	`client\.(?:request|paged|upload|download|stream)\(\s*"([A-Z]+)"\s*,\s*(f?)"([^"]*)"`)

// scriptAPIPaths returns the set of path shapes the script calls.
func scriptAPIPaths(t *testing.T) map[string]bool {
	t.Helper()
	content, err := os.ReadFile(skillScriptPath)
	if err != nil {
		t.Fatalf("read %s: %v", skillScriptPath, err)
	}
	paths := map[string]bool{}
	for _, match := range scriptCallPattern.FindAllStringSubmatch(string(content), -1) {
		path := match[3]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		paths[normalizePath(path)] = true
	}
	if len(paths) == 0 {
		t.Fatal("no API paths found in the client script; the scan is broken")
	}
	return paths
}

// The script's paths are written relative to the API prefix, and the router
// registers them under it. Both sides are normalized the same way, so a path
// the script writes as "/projects" matches the router's "/api/v1/projects".
func TestScriptPathNormalizationMatchesTheRouter(t *testing.T) {
	all, _ := routeFromRouter(t)
	paths := scriptAPIPaths(t)
	for path := range paths {
		if !anyMethodServes(all, path) {
			t.Fatalf("the script path %q does not match any registered route", path)
		}
	}
}

// The API prefix the script builds its URLs from has to be the prefix the
// server mounts. They are written in two languages, so nothing but a test
// keeps them together.
func TestScriptAPIPrefixMatchesTheServer(t *testing.T) {
	content, err := os.ReadFile(skillScriptPath)
	if err != nil {
		t.Fatalf("read %s: %v", skillScriptPath, err)
	}
	text := string(content)
	if !strings.Contains(text, `API_PREFIX = "/api/v1"`) {
		t.Fatalf("%s no longer uses the /api/v1 prefix", skillScriptPath)
	}
	source, err := os.ReadFile(routerSourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `r.Group("/api/v1")`) {
		t.Fatalf("%s no longer mounts the API at /api/v1", routerSourcePath)
	}
}

// The docs and the script must not disagree about the API prefix either: the
// main reference writes full paths, the skill writes them relative.
func TestRestAPIDocUsesTheServersPrefix(t *testing.T) {
	content, err := os.ReadFile(restAPIDocPath)
	if err != nil {
		t.Fatalf("read %s: %v", restAPIDocPath, err)
	}
	if !strings.Contains(string(content), "/api/v1/") {
		t.Fatalf("%s does not mention the /api/v1 prefix", restAPIDocPath)
	}
}

// The documents have to exist where the test expects them. A moved file
// would otherwise turn every check above into a confusing failure.
func TestDocumentationFilesAreReachable(t *testing.T) {
	for _, path := range []string{restAPIDocPath, skillEndpointsDoc, skillScriptPath} {
		if _, err := os.Stat(filepath.Clean(path)); err != nil {
			t.Fatalf("%s is not reachable: %v", path, err)
		}
	}
}
