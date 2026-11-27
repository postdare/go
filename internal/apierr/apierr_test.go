package apierr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strconv"
	"testing"
)

// The set of codes lives in two places in this package: the constants, which
// are what the handlers write, and All, which is what the guardrails check
// them against. Two places, one set -- so something has to make sure they
// stay the same set.
//
// The handler guardrail checks one direction: every code a handler answers
// with is in All. That direction cannot catch a constant that was never
// added to All. Such a constant is invisible to the guardrail, invisible to
// the skill's error code table, and invisible to the generator -- so it is
// a code that exists in the source and in nobody's list.
//
// The generator catches it only when python3 is around, and only because
// the generator reads the constants and the handlers rather than All. So
// the gap is real: without a test in this package, adding a constant and
// forgetting All passes every Go guardrail there is.
//
// This test is the missing direction: every constant is in All, and every
// key in All is a constant. Both ways, so neither list can drift.
func TestAllAndTheConstantsAreTheSameSet(t *testing.T) {
	constants := definedConstants(t)

	var notInAll []string
	for name := range constants {
		if _, ok := All[name]; !ok {
			notInAll = append(notInAll, name)
		}
	}
	if len(notInAll) > 0 {
		sort.Strings(notInAll)
		t.Fatalf("these error codes are defined as constants but are not in All:\n  %s\n"+
			"Add them to All. All is the list the guardrails check against, so a code "+
			"that is missing from it is a code that exists in the source and in nobody's list.",
			joinLines(notInAll))
	}

	var notConstants []string
	for name := range All {
		if !constants[name] {
			notConstants = append(notConstants, name)
		}
	}
	if len(notConstants) > 0 {
		sort.Strings(notConstants)
		t.Fatalf("these codes are in All but are not defined as constants:\n  %s\n"+
			"Remove them from All, or define the constant that was meant.",
			joinLines(notConstants))
	}
}

// definedConstants returns every constant this package defines, by name.
//
// The source is read rather than the package's own scope, because a test in
// the same package can see the constants but not which ones exist without
// naming them one by one -- and a list written by hand is exactly the thing
// that drifts.
func definedConstants(t *testing.T) map[string]bool {
	t.Helper()
	source, err := os.ReadFile("apierr.go")
	if err != nil {
		t.Fatalf("read apierr.go: %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "apierr.go", source, 0)
	if err != nil {
		t.Fatalf("parse apierr.go: %v", err)
	}
	found := map[string]bool{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, ident := range value.Names {
				found[ident.Name] = true
			}
		}
	}
	if len(found) == 0 {
		t.Fatal("no constants found in apierr.go")
	}
	return found
}

// joinLines renders a list of names for a failure message, one per line.
func joinLines(names []string) string {
	out := ""
	for i, name := range names {
		if i > 0 {
			out += "\n  "
		}
		out += name
	}
	return out
}

// The constants in All are the codes themselves, so a client can look one
// up by the name it was answered with.
//
// The values were checked for being their own names by a test in
// internal/handler; this one checks the same thing from inside the package
// that owns the table, so the invariant does not depend on a test in
// another package still existing.
func TestAllKeysAreSelfNamed(t *testing.T) {
	source, err := os.ReadFile("apierr.go")
	if err != nil {
		t.Fatalf("read apierr.go: %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "apierr.go", source, 0)
	if err != nil {
		t.Fatalf("parse apierr.go: %v", err)
	}
	values := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Values) != 1 {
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
			if len(value.Names) != 1 {
				continue
			}
			values[value.Names[0].Name] = text
		}
	}
	for name := range All {
		text, ok := values[name]
		if !ok {
			t.Errorf("%s is in All but is not a constant", name)
			continue
		}
		if text != name {
			t.Errorf("the constant %s has the value %q; a code's value must be its own name", name, text)
		}
	}
}
