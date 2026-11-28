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

	"github.com/hellodeveye/postdare-go/internal/apierr"
)

// Two rules about the shape of an answer, both of which were only ever held
// in someone's head.
//
// The first: a JSON answer carries the standard envelope -- {"data": ...,
// "request_id": ...} -- so a client can read one field the same way
// everywhere. util.OK, util.Created, util.Accepted and util.List write it.
// A handler that calls c.JSON directly writes whatever it likes, and the
// client has to special-case it.
//
// The second: every error code the server answers with is defined in
// internal/apierr. The codes are a contract with clients, scripts and
// runbooks, and a code that only exists as a string literal in one handler
// is a code nobody can look up.

// handlerDir is the directory this package's sources live in.
const handlerDir = "."

// directResponseAllowlist names the files allowed to write a JSON answer
// without the envelope, each with the reason.
//
// The envelope check reads the sources of this package, so it has to be
// explicit about what it permits -- an allowlist with a reason attached is
// the same discipline the public-route whitelist uses.
var directResponseAllowlist = map[string]string{
	"attachments.go": "GetAttachment serves the stored image bytes with c.Data, not JSON. The content type is the sniffed type of the file, so it is not a JSON envelope and must not be wrapped in one.",
	"mcp.go":         "The MCP endpoint answers with a JSON-RPC frame (c.Data with a raw JSON-RPC payload). The JSON-RPC specification defines that frame's shape, so it cannot carry the REST envelope.",
	"version.go":     "GET /api/v1/version is the one endpoint a client may call before it has a token, and its flat shape is an existing contract: a probe reads the top-level version field (curl /api/v1/version | jq -r .version). Wrapping it in the envelope would answer null to every such client, so the shape stays flat. It is the only endpoint in the API that answers flat.",
}

// envelopeCallers are the helpers that write the standard envelope. A handler
// that calls one of these is answering correctly.
var envelopeCallers = map[string]bool{
	"util.OK":        true,
	"util.Created":   true,
	"util.Accepted":  true,
	"util.List":      true,
	"util.NoContent": true,
	"util.Error":     true,
}

// TestHandlersUseTheResponseEnvelope asserts that no handler writes a JSON
// body directly, so every answer carries the request_id the client needs to
// quote in a bug report.
func TestHandlersUseTheResponseEnvelope(t *testing.T) {
	offenders := directResponseCallers(t)
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("these files write a response body directly instead of going through the util helpers:\n  %s\n"+
			"Use util.OK, util.Created, util.Accepted, util.List or util.Error so the answer carries "+
			"the request_id. If the response genuinely is not a JSON envelope, add it to "+
			"directResponseAllowlist in this file with the reason.",
			strings.Join(offenders, "\n  "))
	}
}

// directResponseCallers returns the handlers that call c.JSON, c.String or
// c.AbortWithStatusJSON directly.
func directResponseCallers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(handlerDir)
	if err != nil {
		t.Fatalf("read %s: %v", handlerDir, err)
	}
	var offenders []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if reason, allowed := directResponseAllowlist[name]; allowed {
			_ = reason
			continue
		}
		source, err := os.ReadFile(filepath.Join(handlerDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, source, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch {
			case recv.Name == "c" && (sel.Sel.Name == "JSON" || sel.Sel.Name == "String" || sel.Sel.Name == "AbortWithStatusJSON"):
				offenders = append(offenders, name)
			}
			return true
		})
	}
	return offenders
}

// TestEveryErrorCodeIsDefinedInApierr asserts that the codes the server
// answers with all come from the central table.
//
// This is the check that makes the table worth having. A new code written as
// a literal in a handler does not fail the build and does not fail any
// other test -- it just goes out to clients, undocumented and unlisted,
// until someone reads the source to find it. Here it fails.
//
// The check is a subset test, not an equality test: the table may hold a
// code that is not used yet, which is fine, but every code in use must be
// in it.
func TestEveryErrorCodeIsDefinedInApierr(t *testing.T) {
	used := usedErrorCodes(t)
	var missing []string
	for code := range used {
		if !apierr.All[code] {
			missing = append(missing, code)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these error codes are answered with but are not defined in internal/apierr:\n  %s\n"+
			"Add them to internal/apierr/apierr.go. An error code is a contract with clients, "+
			"scripts and runbooks, so it has to be written down somewhere.",
			strings.Join(missing, "\n  "))
	}
}

// TestApierrTableIsNotEmpty keeps the table from being emptied out by a
// careless edit. The subset check above would still pass with an empty
// table only if no handler answered with a code at all, which would mean
// something much more serious.
func TestApierrTableIsNotEmpty(t *testing.T) {
	if len(apierr.All) == 0 {
		t.Fatal("internal/apierr holds no error codes")
	}
}

// usedErrorCodes returns every error code passed to util.Error anywhere in
// the module.
func usedErrorCodes(t *testing.T) map[string]bool {
	t.Helper()
	used := map[string]bool{}
	collectErrorCodes(t, "../..", used)
	return used
}

// collectErrorCodes walks a directory tree and records the third argument of
// every util.Error call.
//
// The third argument is an apierr constant reference rather than a string
// literal: internal/apierr is the single source of the codes, so a handler
// names the code it means and the constant carries the value. The value is
// read back from the apierr package, so what is recorded here is the code a
// client is answered with.
//
// A string literal is still accepted, so a code that bypassed the table is
// still checked against it -- the guardrail must not go quiet exactly when
// something has drifted.
func collectErrorCodes(t *testing.T, dir string, used map[string]bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		if entry.IsDir() {
			// The apierr package holds the definitions, not the uses, and
			// the web directory is not Go at all.
			if name == "apierr" || name == "web" || name == "node_modules" || strings.HasPrefix(name, ".") {
				continue
			}
			collectErrorCodes(t, path, used)
			continue
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "util" || sel.Sel.Name != "Error" {
				return true
			}
			// util.Error(c, status, code, message, details)
			if len(call.Args) < 3 {
				return true
			}
			code, ok := errorCodeValue(call.Args[2])
			if !ok {
				return true
			}
			used[code] = true
			return true
		})
	}
}

// errorCodeValue reads the code a util.Error call answers with.
//
// It handles both forms the third argument can take: a string literal, and
// an apierr constant reference. For the reference the value is read from the
// apierr package, so the recorded code is the string the client sees.
func errorCodeValue(expr ast.Expr) (string, bool) {
	switch arg := expr.(type) {
	case *ast.BasicLit:
		if arg.Kind != token.STRING {
			return "", false
		}
		code, err := strconv.Unquote(arg.Value)
		if err != nil {
			return "", false
		}
		return code, true
	case *ast.SelectorExpr:
		pkg, ok := arg.X.(*ast.Ident)
		if !ok || pkg.Name != "apierr" {
			return "", false
		}
		return apierrConstantValue(arg.Sel.Name), true
	}
	return "", false
}

// apierrConstantValue reads the value of a constant in internal/apierr.
//
// The constants are self-named (a test in internal/apierr says so), so the
// value of a constant is its name. The value is read from the source
// anyway, so this stays correct if that rule ever changes.
func apierrConstantValue(name string) string {
	source, err := os.ReadFile(filepath.Join("..", "apierr", "apierr.go"))
	if err != nil {
		return name
	}
	file, err := parser.ParseFile(token.NewFileSet(), "apierr.go", source, 0)
	if err != nil {
		return name
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || len(value.Values) != 1 {
				continue
			}
			if value.Names[0].Name != name {
				continue
			}
			lit, ok := value.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return name
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				return name
			}
			return text
		}
	}
	return name
}

// The apierr table is the list of codes the server can answer with. It has
// to stay a set of distinct names, and the values have to be the names
// themselves: a client branches on the string in the response, so a constant
// whose value differed from its name would answer with something nobody
// looked up.
func TestApierrConstantsAreSelfNamed(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "apierr", "apierr.go"))
	if err != nil {
		t.Fatalf("read apierr: %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "apierr.go", source, 0)
	if err != nil {
		t.Fatalf("parse apierr: %v", err)
	}
	seen := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if len(spec.Names) != 1 || len(spec.Values) != 1 {
			return true
		}
		lit, ok := spec.Values[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		name := spec.Names[0].Name
		if name == "All" {
			return true
		}
		if value != name {
			t.Errorf("constant %s has the value %q; a code's value must be its own name", name, value)
		}
		if previous, exists := seen[value]; exists {
			t.Errorf("two constants answer with %q: %s and %s", value, previous, name)
		}
		seen[value] = name
		return true
	})
	if len(seen) == 0 {
		t.Fatal("no error code constants found in internal/apierr")
	}
}
