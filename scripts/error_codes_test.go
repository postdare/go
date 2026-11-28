// Package scripts holds the repository's generation scripts and the tests that
// guard what they generate.
//
// The error code table in the postdare-go-api skill is generated from
// internal/apierr, but "generated" only holds until someone edits the
// generated file by hand or adds a code without re-running the generator. So
// the table is checked here, from the same sources the generator reads.
//
// This lives outside internal/handler on purpose: that package already
// guards the skill's route table, and the guard for the error code table
// belongs next to the generator that writes it.
package scripts

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/apierr"
)

// The paths the check reads. They are relative to this package, which lives
// in scripts/ at the repository root.
const (
	endpointsDocPath = "../skills/postdare-go-api/references/endpoints.md"
	handlerDir       = "../internal"
)

// errorCodeRowPattern matches a row of the error code table: a code in
// backticks, an HTTP status, and a description.
var errorCodeRowPattern = regexp.MustCompile("^\\|\\s*`([A-Z_]+)`\\s*\\|\\s*([0-9/]+)\\s*\\|")

// httpStatusValues maps the http.Status constants a handler writes to their
// numbers, so the table's status column can be checked against the code.
var httpStatusValues = map[string]int{
	"StatusBadRequest":            400,
	"StatusUnauthorized":          401,
	"StatusForbidden":             403,
	"StatusNotFound":              404,
	"StatusMethodNotAllowed":      405,
	"StatusNotAcceptable":         406,
	"StatusConflict":              409,
	"StatusGone":                  410,
	"StatusRequestEntityTooLarge": 413,
	"StatusUnsupportedMediaType":  415,
	"StatusUnprocessableEntity":   422,
	"StatusTooManyRequests":       429,
	"StatusInternalServerError":   500,
	"StatusNotImplemented":        501,
	"StatusBadGateway":            502,
	"StatusServiceUnavailable":    503,
}

// TestSkillErrorCodeTableCoversEveryErrorCode asserts that the skill's error
// code table lists every code the server can answer with -- and nothing that
// it cannot.
//
// A code missing from the table is a code an integration author will not know
// to handle. A code in the table that the server never answers with is a
// promise the server does not keep. Both are drift, and both are silent: the
// document is prose, so nothing else notices.
func TestSkillErrorCodeTableCoversEveryErrorCode(t *testing.T) {
	documented := documentedErrorCodes(t)

	var missing []string
	for code := range apierr.All {
		if _, ok := documented[code]; !ok {
			missing = append(missing, code)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these error codes are defined in internal/apierr but missing from %s:\n  %s\n"+
			"Run: python3 scripts/gen-error-codes.py",
			endpointsDocPath, strings.Join(missing, "\n  "))
	}

	var extra []string
	for code := range documented {
		if !apierr.All[code] {
			extra = append(extra, code)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		t.Fatalf("these error codes are listed in %s but not defined in internal/apierr:\n  %s\n"+
			"Run: python3 scripts/gen-error-codes.py",
			endpointsDocPath, strings.Join(extra, "\n  "))
	}
}

// TestSkillErrorCodeTableMatchesTheHandlersStatuses asserts that the HTTP
// status in the table is the status the server actually answers with.
//
// The code list is one kind of drift; a wrong status is the worse kind,
// because a client branches on it. The statuses are read from the handlers
// the same way the generator reads them, so the two cannot disagree.
//
// A code answered with two different statuses keeps both, written "400/422",
// which is how the table shows a code whose meaning depends on where it was
// raised.
func TestSkillErrorCodeTableMatchesTheHandlersStatuses(t *testing.T) {
	documented := documentedErrorCodes(t)
	actual := handlerErrorStatuses(t)

	for code, status := range actual {
		listed, ok := documented[code]
		if !ok {
			// The coverage test above reports the missing code; this one
			// only checks the status of the codes that are listed.
			continue
		}
		if listed != status {
			t.Errorf("%s is answered with HTTP %s but %s lists %s", code, status, endpointsDocPath, listed)
		}
	}
}

// TestGeneratedErrorCodeTableIsCurrent fails when the table in the document is
// not what the generator would write.
//
// The other two tests check the table's content; this one checks that the
// table was generated at all -- that the generator's output and the file on
// disk are the same. Without it, a table could satisfy the content checks
// while the generator had been left to rot, or while someone had edited the
// generated table by hand.
//
// The generator is a Python script, so it is run as a subprocess. If Python is
// not installed the test is skipped rather than failed: the generator is a
// convenience, and the two content checks above are what actually keep the
// table honest.
func TestGeneratedErrorCodeTableIsCurrent(t *testing.T) {
	generator := filepath.Join("gen-error-codes.py")
	if _, err := os.Stat(generator); err != nil {
		t.Fatalf("the generator %s is missing: %v", generator, err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not available; the content checks still guard the table")
	}
	cmd := exec.Command(python, generator, "--check")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the generated error code table is stale:\n%s\n"+
			"Run: python3 scripts/gen-error-codes.py", out)
	}
}

// documentedErrorCodes reads the error code table out of the skill's
// reference and returns each code with the HTTP status listed beside it.
func documentedErrorCodes(t *testing.T) map[string]string {
	t.Helper()
	content, err := os.ReadFile(endpointsDocPath)
	if err != nil {
		t.Fatalf("read %s: %v", endpointsDocPath, err)
	}
	codes := map[string]string{}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		match := errorCodeRowPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		codes[match[1]] = match[2]
	}
	if len(codes) == 0 {
		t.Fatalf("no error codes found in %s; the scan is broken", endpointsDocPath)
	}
	return codes
}

// handlerErrorStatuses returns, for every code the server answers with, the
// HTTP status it is answered with.
//
// The scan reads the handlers' sources, because that is where the truth is:
// a code's status is decided by the call that raises it, not by a table
// somewhere else.
func handlerErrorStatuses(t *testing.T) map[string]string {
	t.Helper()
	statuses := map[string]map[int]bool{}
	collectHandlerErrorStatuses(t, handlerDir, statuses)

	out := map[string]string{}
	for code, set := range statuses {
		numbers := make([]int, 0, len(set))
		for number := range set {
			numbers = append(numbers, number)
		}
		sort.Ints(numbers)
		parts := make([]string, 0, len(numbers))
		for _, number := range numbers {
			parts = append(parts, strconv.Itoa(number))
		}
		out[code] = strings.Join(parts, "/")
	}
	if len(out) == 0 {
		t.Fatal("no error codes found in the handlers; the scan is broken")
	}
	return out
}

// collectHandlerErrorStatuses walks the module and records the status of
// every util.Error call whose code is an apierr constant reference.
//
// The code is a reference, not a literal: internal/apierr is the single
// source of the codes, so a handler names the code it means and the
// constant carries the value. The value is read back from the apierr
// package, so what is recorded is the code a client is answered with.
//
// A code written as a plain string literal is reported as an error by
// TestErrorCodesAreReferencesNotLiterals, so a stray literal cannot end up
// in this table's shadow and be checked against the wrong status.
func collectHandlerErrorStatuses(t *testing.T, dir string, statuses map[string]map[int]bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		if entry.IsDir() {
			// The apierr package holds the definitions, not the uses, and the
			// web directory is not Go at all.
			if name == "apierr" || name == "web" || name == "node_modules" || strings.HasPrefix(name, ".") {
				continue
			}
			collectHandlerErrorStatuses(t, path, statuses)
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
			status, ok := statusValue(call.Args[1])
			if !ok {
				return true
			}
			code, ok := apierrCodeValue(call.Args[2])
			if !ok {
				return true
			}
			if statuses[code] == nil {
				statuses[code] = map[int]bool{}
			}
			statuses[code][status] = true
			return true
		})
	}
}

// apierrCodeValue reads the code a util.Error call answers with.
//
// The third argument is an apierr constant reference; the value is read
// from the apierr package, so the code recorded here is the string the
// client is answered with.
func apierrCodeValue(expr ast.Expr) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "apierr" {
		return "", false
	}
	name := sel.Sel.Name
	value, ok := apierrValues[name]
	if !ok {
		return "", false
	}
	return value, true
}

// apierrValues maps every constant name in internal/apierr to its value.
//
// It is read from the package's own source rather than hard-coded here, so
// the table and the constants cannot disagree.
var apierrValues = readApierrValues()

// readApierrValues parses internal/apierr/apierr.go for its constants.
func readApierrValues() map[string]string {
	source, err := os.ReadFile(filepath.Join("..", "internal", "apierr", "apierr.go"))
	if err != nil {
		// The value is used at test time, not at init time, so a failure here
		// is reported by the tests that need it rather than by a panic.
		return map[string]string{}
	}
	file, err := parser.ParseFile(token.NewFileSet(), "apierr.go", source, 0)
	if err != nil {
		return map[string]string{}
	}
	values := map[string]string{}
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
			lit, ok := value.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				continue
			}
			values[value.Names[0].Name] = text
		}
	}
	return values
}

// TestErrorCodesAreReferencesNotLiterals asserts that every error code the
// server answers with is named through the apierr table.
//
// A code written as a string literal is a code with a second source: the
// table in internal/apierr says one thing and the handler says another, and
// nothing notices until a client is answered with a code nobody looked up.
// This is what makes the table the single source rather than a list that
// happens to agree with the handlers today.
//
// It also asserts the other direction: every apierr constant is actually
// used somewhere. A constant nobody references is a code the table promises
// the server can answer with but does not, and the generator would fail on
// it -- so it is caught here, at the source, with a message that says which
// constant is dead.
func TestErrorCodesAreReferencesNotLiterals(t *testing.T) {
	used := map[string]bool{}
	literals := []string{}
	referenced := map[string]bool{}

	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			path := filepath.Join(dir, name)
			if entry.IsDir() {
				if name == "apierr" || name == "web" || name == "node_modules" || strings.HasPrefix(name, ".") {
					continue
				}
				walk(path)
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
				if len(call.Args) < 3 {
					return true
				}
				switch arg := call.Args[2].(type) {
				case *ast.BasicLit:
					if arg.Kind != token.STRING {
						return true
					}
					code, err := strconv.Unquote(arg.Value)
					if err != nil {
						return true
					}
					literals = append(literals, path+": "+code)
				case *ast.SelectorExpr:
					inner, ok := arg.X.(*ast.Ident)
					if !ok || inner.Name != "apierr" {
						return true
					}
					referenced[arg.Sel.Name] = true
					if value, ok := apierrValues[arg.Sel.Name]; ok {
						used[value] = true
					}
				}
				return true
			})
		}
	}
	walk(handlerDir)

	if len(literals) > 0 {
		sort.Strings(literals)
		t.Fatalf("these error codes are written as string literals instead of referring to internal/apierr:\n  %s\n"+
			"Replace each with the matching apierr constant. The codes are a contract with clients, "+
			"and a code that exists only as text in one handler is a code nobody can look up.",
			strings.Join(literals, "\n  "))
	}

	var unused []string
	for name := range apierrValues {
		if !referenced[name] {
			unused = append(unused, name)
		}
	}
	if len(unused) > 0 {
		sort.Strings(unused)
		t.Fatalf("these apierr constants are never used by any handler:\n  %s\n"+
			"A constant nobody references is a code the table promises the server can answer with "+
			"but does not. Use it, or remove it from internal/apierr.",
			strings.Join(unused, "\n  "))
	}
}

// statusValue reads an HTTP status from a handler's call: either the
// http.Status constants or a plain integer.
func statusValue(expr ast.Expr) (int, bool) {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "http" {
			if value, ok := httpStatusValues[sel.Sel.Name]; ok {
				return value, true
			}
		}
		return 0, false
	}
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	value, err := strconv.Atoi(lit.Value)
	if err != nil {
		return 0, false
	}
	return value, true
}
