package archtest

import (
	"go/ast"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Check 5: an error code is a name, not a string.
//
// The codes the server answers with are a contract with clients, scripts
// and runbooks. internal/apierr is where that set lives, and a handler
// names the code it means through a constant there.
//
// A code written as a string literal is a code with a second source: the
// table says one thing and the handler says another, and nothing notices
// until a client is answered with a code nobody looked up.
//
// scripts/error_codes_test.go already guards this, and it does it well --
// but it guards one directory. The check there walks ../internal, so a
// literal outside internal/ is invisible to it.
//
// The check below closes that gap: it walks the whole module, from the
// entry point down, and reports every code written as a literal. It is
// deliberately a superset of the existing check rather than a replacement,
// so the two cannot disagree about which codes exist.
// ---------------------------------------------------------------------------

// moduleRoot is the module's root directory, relative to this package.
//
// The check starts there and walks down, so it sees the entry point --
// main.go -- as well as everything under internal/. The entry point is
// where a new subcommand's handler would be written, and a code written
// there would be just as invisible to a client as one written anywhere
// else.
const moduleRoot = "../.."

// directoriesTheCodeCheckSkips are the directories that hold no code the
// server answers with.
var directoriesTheCodeCheckSkips = map[string]bool{
	// The front end and its dependencies.
	"web": true,
	// The generated documentation.
	"docs": true,
	// The scripts hold the generator and the test that guards the
	// generated table; neither answers a client.
	"scripts": true,
	// The apierr package holds the definitions, not the uses.
	"apierr": true,
}

// TestErrorCodesAreNamedNotWritten asserts that every error code the module
// answers with is named through internal/apierr.
//
// This is the module-wide version of the guard in
// scripts/error_codes_test.go. The guard there walks ../internal, so a
// literal in main.go -- the entry point, where the wiring of a new
// subcommand lives -- passes it. This check walks the whole module.
func TestErrorCodesAreNamedNotWritten(t *testing.T) {
	var literals []string
	var referenced = map[string]bool{}

	for _, file := range ParseDir(t, moduleRoot) {
		// The apierr package holds the definitions; the scripts hold the
		// generator, whose own text mentions the codes.
		if strings.Contains(file.Path, "/internal/apierr/") || strings.Contains(file.Path, "/scripts/") {
			continue
		}
		ast.Inspect(file.File, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if !isUtilErrorCall(&file, call) {
				return true
			}
			// util.Error(c, status, code, message, details)
			if len(call.Args) < 3 {
				return true
			}
			switch argument := call.Args[2].(type) {
			case *ast.BasicLit:
				if argument.Kind != token.STRING {
					return true
				}
				code, err := strconv.Unquote(argument.Value)
				if err != nil {
					return true
				}
				literals = append(literals, file.PositionOf(argument.Pos())+": "+code)
			case *ast.SelectorExpr:
				packageName, ok := argument.X.(*ast.Ident)
				if !ok || packageName.Name != "apierr" {
					return true
				}
				referenced[argument.Sel.Name] = true
			}
			return true
		})
	}

	if len(literals) > 0 {
		sort.Strings(literals)
		t.Fatalf("these error codes are written as string literals instead of referring to internal/apierr:\n  %s\n"+
			"Replace each with the matching apierr constant. The codes are a contract with clients, "+
			"scripts and runbooks, and a code that exists only as text in one place is a code nobody "+
			"can look up.",
			strings.Join(literals, "\n  "))
	}

	if len(referenced) == 0 {
		t.Fatal("no apierr constant was found by the scan; the check is broken")
	}
}

// TestEveryErrorCodeIsAnApierrConstant asserts two things about the code
// every util.Error call answers with.
//
// First, that the code is named through internal/apierr -- that the third
// argument is a reference to a constant there, not a literal, not a
// variable, not a constant from somewhere else. This is the shape the
// literal check above also insists on, and it catches a code that arrives
// through a variable: a string held in a local, passed to util.Error.
//
// Second, that the constant it names is one internal/apierr actually
// defines. That part cannot fail on a constant that does not exist -- the
// compiler catches that first -- but it is asserted here so the guarantee
// is made by something in the module rather than by the compiler alone.
//
// The two directions together mean there is exactly one way to write an
// error code, and it is a reference into the table.
func TestEveryErrorCodeIsAnApierrConstant(t *testing.T) {
	defined := map[string]bool{}

	for _, file := range ParseDir(t, moduleRoot) {
		if !strings.HasSuffix(file.Path, "/internal/apierr/apierr.go") {
			continue
		}
		for _, decl := range file.File.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, name := range value.Names {
					defined[name.Name] = true
				}
			}
		}
	}
	if len(defined) == 0 {
		t.Fatal("no constants found in internal/apierr/apierr.go; the check is broken")
	}

	var notNamed []string
	var missing []string

	for _, file := range ParseDir(t, moduleRoot) {
		if strings.Contains(file.Path, "/internal/apierr/") || strings.Contains(file.Path, "/scripts/") {
			continue
		}
		ast.Inspect(file.File, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if !isUtilErrorCall(&file, call) {
				return true
			}
			if len(call.Args) < 3 {
				return true
			}
			argument, ok := call.Args[2].(*ast.SelectorExpr)
			if !ok {
				notNamed = append(notNamed, file.PositionOf(call.Args[2].Pos())+": the error code is not a reference to a constant")
				return true
			}
			packageName, ok := argument.X.(*ast.Ident)
			if !ok || packageName.Name != "apierr" {
				notNamed = append(notNamed, file.PositionOf(argument.Pos())+": the error code is not an apierr constant")
				return true
			}
			if !defined[argument.Sel.Name] {
				missing = append(missing, file.PositionOf(argument.Pos())+": apierr."+argument.Sel.Name)
			}
			return true
		})
	}

	if len(notNamed) > 0 {
		sort.Strings(notNamed)
		t.Fatalf("these error codes are not named through internal/apierr:\n  %s\n"+
			"An error code is a reference to a constant in internal/apierr, so the table and the "+
			"code that reaches the client cannot disagree. Name the code, do not pass it in.",
			strings.Join(notNamed, "\n  "))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these error codes are named but not defined in internal/apierr:\n  %s\n"+
			"Add them to internal/apierr/apierr.go.",
			strings.Join(missing, "\n  "))
	}
}

// isUtilErrorCall reports whether a call is a call to util.Error.
//
// The package is found by its PATH, not by the name the file happens to
// import it under: "util", "u" and "." are the same package, and a rule
// that only recognised the first of them was a rule about a spelling. A
// file that imports the package under another name and writes a code as
// a literal was invisible to the check.
//
// A dot import is not a selector at all -- the call is written "Error(c,
// ...)" -- so both shapes are looked at.
func isUtilErrorCall(file *SourceFile, call *ast.CallExpr) bool {
	// The file must import internal/util at all, under whatever name.
	localName := ""
	dotImported := false
	for _, spec := range file.File.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err != nil || value != modulePath+"/internal/util" {
			continue
		}
		if spec.Name == nil {
			segments := strings.Split(value, "/")
			localName = segments[len(segments)-1]
			continue
		}
		switch spec.Name.Name {
		case ".":
			dotImported = true
		case "_":
			// A blank import cannot be used.
		default:
			localName = spec.Name.Name
		}
	}
	if localName == "" && !dotImported {
		return false
	}

	switch function := call.Fun.(type) {
	case *ast.SelectorExpr:
		// util.Error(c, ...) -- the receiver is the package.
		if function.Sel.Name != "Error" {
			return false
		}
		receiver, ok := function.X.(*ast.Ident)
		if !ok {
			return false
		}
		return localName != "" && receiver.Name == localName
	case *ast.Ident:
		// Error(c, ...) -- a dot import put the name in the file's
		// scope.
		return dotImported && function.Name == "Error"
	}
	return false
}
