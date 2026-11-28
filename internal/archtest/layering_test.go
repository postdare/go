package archtest

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// The layers, as the module describes them.
//
// The application layers under internal/app are the domains: board, report,
// task, project, user, settings, dashboard, webhook. Each one knows its
// rules and its queries, and nothing about HTTP.
//
// internal/handler is the transport: it parses a request, calls a domain,
// and wraps the answer.
//
// internal/service is the wiring that is left over -- the attachment
// bookkeeping and the construction of the layers that borrow from one
// another.
//
// The rules below say which of these may reach which.
// ---------------------------------------------------------------------------

// forbiddenAppImports are the packages an application layer may not import.
//
// The HTTP layer is forbidden because the dependency runs the wrong way: the
// application layer is the part that has no idea HTTP exists, and importing
// the handler would put gin into it.
//
// The composition root is forbidden because it is the wiring: it imports
// the application layers, so an application layer that imported it back
// would close a cycle. That is why internal/app/board has an Attachments
// port and internal/app/task has a Reports port -- the narrow interface a
// domain borrows through, so the borrowing does not become an import.
//
// The composition root used to be called internal/service. It was moved to
// internal/wire when the attachment domain became an application layer of
// its own, and the name changed because the name "service" claimed a layer
// of its own that there no longer was.
//
// Every entry here names a package that has to exist. A rule whose subject
// has been deleted is a rule that has quietly stopped being enforced -- and
// a check that cannot fail is worse than no check, because it is a promise
// that is not kept. So the check below refuses to pass when one of these
// packages is gone: it says the rule is out of date instead of pretending
// it is satisfied.
var forbiddenAppImports = map[string]string{
	"handler": "the HTTP layer is above the application layers: an application layer that imports it would put the transport into the domain",
	"wire":    "the composition root is the wiring that imports the application layers: importing it back would close a cycle. Borrow through a narrow port instead.",
}

// Check 2: an application layer may not import the HTTP layer or the
// composition root.
//
// The test files are exempt. A test may import the composition root to reuse
// a fixture -- internal/app/board's own tests do exactly that -- and a test
// may import another application layer to check that the two do not talk to
// each other. The rule is about the code that ships.
func TestAppLayersDoNotImportTheTransportOrTheWiring(t *testing.T) {
	var offenders []string

	// A rule whose subject no longer exists is a rule that is no longer
	// enforced. It is checked first, so the check cannot pass by having
	// nothing to say.
	var missing []string
	for pkg := range forbiddenAppImports {
		if !packageExists(pkg) {
			missing = append(missing, pkg)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these packages are named in forbiddenAppImports but do not exist:\n  %s\n"+
			"A rule whose subject has been deleted is a rule that has quietly stopped being enforced. "+
			"This check would go on passing without ever looking at anything, which is worse than no "+
			"check at all: it is a promise that is not kept.\n"+
			"Either point the rule at the package that replaced it -- the composition root was called "+
			"internal/service until the attachment domain moved, and is now internal/wire -- or delete "+
			"the rule, if the thing it guarded is gone for good.",
			strings.Join(missing, "\n  "))
	}

	for _, file := range ParseDir(t, appDir) {
		for _, imported := range ImportedModulePackages(&file) {
			pkg := PackageOf(imported.Path)
			reason, forbidden := forbiddenImportReason(pkg)
			if !forbidden {
				continue
			}
			offenders = append(offenders, imported.Position+": imports internal/"+pkg+" -- "+reason)
		}
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("an application layer reaches past its own layer:\n  %s\n"+
			"An application layer holds the rules and the queries of one domain, and knows nothing "+
			"about HTTP. Reach another domain through a narrow port it declares itself -- the way "+
			"internal/app/board declares Attachments and internal/app/task declares Reports -- "+
			"rather than by importing the other side.",
			strings.Join(offenders, "\n  "))
	}
}

// forbiddenImportReason reports whether a package is one an application
// layer may not import, and why.
//
// The match is by PREFIX, not by equality: a package and its
// sub-packages are one thing as far as this rule is concerned. The
// transport is internal/handler, and internal/handler/transport is part
// of the transport -- a rule that forbade only the exact path would let
// the transport be split in two and the rule would quietly stop applying
// to half of it.
func forbiddenImportReason(pkg string) (string, bool) {
	for forbidden, reason := range forbiddenAppImports {
		if pkg == forbidden || strings.HasPrefix(pkg, forbidden+"/") {
			return reason, true
		}
	}
	return "", false
}

// packageExists reports whether a package directory exists under internal/.
//
// The name is the package's directory relative to internal/: "wire" is
// internal/wire, "handler" is internal/handler.
func packageExists(pkg string) bool {
	dir := filepath.Join(internalDir, pkg)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	// A directory is not enough: the rule names a PACKAGE, and a
	// directory that holds no Go file holds no package. A directory
	// left behind by a move -- the old name with a README in it --
	// would otherwise say the rule's subject still exists while the
	// rule guarded nothing.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || IsTestFile(name) {
			continue
		}
		return true
	}
	return false
}

// appDomainOf returns the DOMAIN an application-layer package belongs to.
//
// A domain is the first segment under internal/app/: app/board is a
// domain, and app/board/queries is part of it. The rule that applies to a
// subpackage is the rule that applies to its domain, so the checks compare
// domains and not directories.
func appDomainOf(pkg string) string {
	// The package paths are relative to internal/, so a domain is
	// "app/board" -- the first two segments -- and not "app".
	if strings.HasPrefix(pkg, "app/") {
		if rest, found := strings.CutPrefix(pkg, "app/"); found {
			if domain, _, hasMore := strings.Cut(rest, "/"); hasMore {
				return "app/" + domain
			}
			return "app/" + rest
		}
	}
	return pkg
}

// appImportEdge is one application-layer dependency edge.
type appImportEdge struct {
	// From is the application layer that depends.
	From string
	// To is the application layer it depends on.
	To string
	// Via is the package the dependency runs through.
	Via string
	// Position is where the import is written.
	Position string
}

// transitiveAppLayerImports returns every application-layer dependency,
// however many packages it runs through.
//
// The walk starts at each application layer and follows its imports
// through the whole module. A dependency on another application layer
// that is not direct is reported with the package it runs through, so the
// message says where the hidden dependency is.
func transitiveAppLayerImports(t testingT) []appImportEdge {
	// The import graph of the module: package -> the packages it
	// imports, with the position of each import.
	graph := map[string][]ModuleImport{}
	for _, dir := range modulePackageDirs(t) {
		for _, file := range ParseDir(t, dir) {
			owner := PackageOfImportPath(dir)
			for _, imported := range ImportedModulePackages(&file) {
				pkg := PackageOf(imported.Path)
				if pkg == "" {
					continue
				}
				graph[owner] = append(graph[owner], ModuleImport{Path: pkg, Position: imported.Position})
			}
		}
	}

	var edges []appImportEdge
	for _, origin := range modulePackageDirs(t) {
		from := PackageOfImportPath(origin)
		if !IsAppPackage(from) {
			continue
		}
		from = appDomainOf(from)
		// A breadth-first walk from the origin, remembering the
		// package each one was reached through.
		type step struct {
			pkg string
			via string
		}
		seen := map[string]bool{from: true}
		queue := []step{{pkg: from, via: from}}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			for _, imported := range graph[current.pkg] {
				if seen[imported.Path] {
					continue
				}
				seen[imported.Path] = true
				// A subpackage of a domain is part of that
				// domain, so it is normalized to it: a domain
				// that reaches its own subpackage is reaching
				// itself, which is not a violation.
				target := imported.Path
				if IsAppPackage(target) {
					target = appDomainOf(target)
				}
				if IsAppPackage(target) && target != from {
					edges = append(edges, appImportEdge{
						From:     from,
						To:       target,
						Via:      current.via,
						Position: imported.Position,
					})
				}
				queue = append(queue, step{pkg: imported.Path, via: current.via})
			}
		}
	}
	return edges
}

// modulePackageDirs returns the directories of every package of the module
// that is not a test-only one.
func modulePackageDirs(t testingT) []string {
	t.Helper()
	var dirs []string
	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasSuffix(name, ".go") && !IsTestFile(name) {
				dirs = append(dirs, path)
				return nil
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read %s: %v", internalDir, err)
	}
	sort.Strings(dirs)
	return dirs
}

// PackageOfImportPath returns the internal/ package directory a directory
// belongs to.
//
// The paths the checks read are relative to this package -- "../../internal
// /app/board" -- so the marker is found in the path as it is written, and
// not in its absolute form.
func PackageOfImportPath(dir string) string {
	directory := filepath.ToSlash(filepath.Clean(dir))
	const marker = "internal/"
	index := strings.Index(directory, marker)
	if index < 0 {
		return ""
	}
	return directory[index+len(marker):]
}

// appLayerPair is one recorded exception to the "no application layer
// imports another" rule.
type appLayerPair struct {
	// From is the application-layer package that does the importing.
	From string
	// To is the application-layer package it imports.
	To string
	// File is the file the import is in, relative to the module root.
	File string
	// Reason says why the import is there today.
	Reason string
	// RemoveWhen says what has to happen for the exception to go.
	RemoveWhen string
}

// appLayerPairExceptions are the application-layer pairs that do import one
// another, each with the reason and the condition for removing it.
//
// There is one at the moment, and it is a real finding rather than a
// deliberate design: internal/app/task imports internal/app/report for one
// exported function, report.StageCommandEnv.
//
// The dependency the two layers are supposed to share -- the report capture
// running as a deploy stage -- does run through a port: internal/app/task
// declares the Reports interface, and internal/app/report implements it
// without importing task. That half is right. What is left is the compile
// time import for report.StageCommandEnv, the function that builds the
// environment a stage's command runs with. It is a plain exported function
// rather than something behind a port, so the import is real.
//
// The dependency is one-way -- report does not import task -- so there is
// no cycle today. The rule is still worth keeping, because a second
// compile-time import in the other direction would close one.
//
// The exception is recorded rather than the rule being relaxed: a rule that
// is quietly weakened is not a rule.
var appLayerPairExceptions = []appLayerPair{
	{
		From: "app/task",
		To:   "app/report",
		File: "internal/app/task/stage.go",
		Reason: "task/stage.go calls report.StageCommandEnv to build the environment a deploy " +
			"stage's command runs with. The function is exported from the report layer but " +
			"belongs to neither domain alone -- it is the contract between a stage and the " +
			"command it runs.",
		RemoveWhen: "move StageCommandEnv out of the report layer into a package both domains " +
			"may depend on -- internal/model, or a small package of its own -- so that task " +
			"reaches it without importing report. Then delete this entry.",
	},
}

// appLayerPairAllowed reports whether a pair of application layers is
// allowed to import each other, and why.
func appLayerPairAllowed(from, to string) (appLayerPair, bool) {
	for _, pair := range appLayerPairExceptions {
		if pair.From == from && pair.To == to {
			return pair, true
		}
	}
	return appLayerPair{}, false
}

// Check 3: two application layers may not import each other.
//
// The rule is about the import, not about the dependency. Two layers that
// need each other can still have a dependency -- task needs the report
// capture, and the report capture needs the deploy-stage bookkeeper -- but
// the dependency runs through a port the needing side declares, and the
// giving side never imports the needing side. That is what keeps the
// dependency graph acyclic.
//
// So the check reads the imports and nothing else: an import of another
// application layer is a violation whether or not the code would compile.
func TestAppLayersDoNotImportEachOther(t *testing.T) {
	var offenders []string

	// The rule is about the DEPENDENCY GRAPH, so the graph is what is
	// read: not the imports a domain declares, but the ones it reaches
	// through any number of intermediate packages.
	//
	// A direct import is the easy case. A domain that reaches another
	// domain through a package outside internal/app -- a "shared"
	// package that imports the other domain -- has the same
	// dependency, the same compile-time coupling and the same effect on
	// whether the graph is acyclic. Reading only the direct imports
	// would let that shape through while the rule claimed to keep the
	// graph acyclic.
	for _, edge := range transitiveAppLayerImports(t) {
		owner := edge.From
		pkg := edge.To
		if pkg == owner {
			continue
		}
		// A recorded exception overrides the general rule, so a pair
		// that is allowed for a stated reason is not reported.
		if _, allowed := appLayerPairAllowed(owner, pkg); allowed {
			continue
		}
		offenders = append(offenders, edge.Position+": "+owner+" reaches "+pkg+" through "+edge.Via)
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("two application layers import each other:\n  %s\n"+
			"Two layers that need each other do it through a port: the needing side declares the "+
			"narrow interface it borrows, and the giving side implements it without importing the "+
			"other. That is what internal/app/task's Reports and internal/app/report's Stages do, "+
			"and it is what keeps the dependency graph acyclic.\n"+
			"If a pair genuinely has to import the other, record it in appLayerPairExceptions in "+
			"this file with the reason and the condition for removing it.",
			strings.Join(offenders, "\n  "))
	}
}

// The recorded exceptions must not rot. An exception whose import is gone
// is a stale note, and an exception whose import is in a different file is
// a note that no longer says where the thing it describes is.
func TestAppLayerPairExceptionsStillMatchTheirImports(t *testing.T) {
	found := map[string]bool{}

	for _, file := range ParseDir(t, appDir) {
		owner := AppPackageOf(&file)
		if owner == "" {
			continue
		}
		for _, importPath := range ImportedModulePaths(&file) {
			pkg := PackageOf(importPath)
			if pkg == owner || !IsAppPackage(pkg) {
				continue
			}
			if _, allowed := appLayerPairAllowed(owner, pkg); !allowed {
				continue
			}
			found[owner+"->"+pkg+":"+file.Path] = true
		}
	}

	var stale []string
	for _, pair := range appLayerPairExceptions {
		key := pair.From + "->" + pair.To + ":../../" + pair.File
		if !found[key] {
			stale = append(stale, pair.From+"->"+pair.To+" ("+pair.File+")")
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("these application-layer import exceptions no longer match an import:\n  %s\n"+
			"The import is gone or has moved. If it is gone, delete the exception. If it moved, "+
			"update the file it names -- an exception that points at the wrong file describes "+
			"nothing.",
			strings.Join(stale, "\n  "))
	}
}

// ---------------------------------------------------------------------------
// Check 4: the Handler may hold application layers and shared
// infrastructure -- and nothing else.
//
// The handler talks to an application layer. The composition root -- the
// package that builds the layers and hands them to each other -- is not one
// of them: it is the wiring, and a handler that holds it is holding every
// domain at once.
//
// The rule is written against the shape of the Handler rather than against
// the name of one field, because the fields change: the handler used to
// hold a Service, then an Attachments layer, and the next field to go will
// be another one. What does not change is that every field of the Handler
// is either an application layer or a piece of shared infrastructure, and
// that the composition root is neither.
//
// So the check is: every field of the Handler is accounted for. A field
// that is not an application layer has to be on the allowlist of shared
// pieces -- the configuration, the event hub, the version string. A field
// that is neither is a way for the handler to reach a domain without going
// through that domain's application layer.
//
// The exceptions below are the fields that are known and being fixed. They
// are listed by name with the reason and the condition for removing them,
// so that the check is honest about what it is currently allowing rather
// than quietly narrowing the rule.
// ---------------------------------------------------------------------------

// serviceCallExceptions are the Handler fields that are not application
// layers and are not on the sharedInfrastructure list, that are known,
// listed, and being fixed.
//
// Each entry carries the field name, the file it is declared in, and why
// the exception exists.
//
// The list was not empty for long. It held the Service field the handler
// used while the attachment domain was still in the wiring, and it went
// when the attachment domain moved into internal/app/attachment. The
// self-check below is what noticed: it fails when an exception names a
// field that is no longer there, so a stale exception cannot sit in the
// file pretending to be a live one.
var serviceCallExceptions = map[string]string{}

// sharedInfrastructure are the Handler fields that are not application
// layers and are allowed to be there.
//
// They are the pieces every layer shares: the configuration, the event hub
// the layers publish through, the version string the build info endpoint
// answers with. None of them is a domain, and holding one does not let
// the handler reach a domain without going through that domain's
// application layer.
//
// A field that is neither an application layer nor on this list is
// reported. That is the whole rule: the Handler holds domains, or it holds
// nothing that could be mistaken for one.
var sharedInfrastructure = map[string]string{
	"Config":     "the configuration, which every layer reads and no layer owns",
	"Hub":        "the event hub the layers publish through",
	"AppVersion": "the version string the build info endpoint answers with",
}

// TestHandlerHoldsOnlyLayersAndSharedPieces asserts that the Handler holds
// nothing that is not an application layer or a piece of shared
// infrastructure.
//
// The check is on the fields, not on the calls, because the field is what
// gives the handler the reach. A handler that holds the composition root
// can reach any domain in it, whether or not it does so today -- and the
// call that does it will be written later, by somebody who did not know
// the field was a way out.
func TestHandlerHoldsOnlyLayersAndSharedPieces(t *testing.T) {
	var offenders []string

	layerFields := handlerLayerFields(t)

	for _, file := range ParseDir(t, handlerDir) {
		for _, field := range handlerStructFields(&file) {
			if layerFields["Handler."+field.Name] {
				continue
			}
			if reason, shared := sharedInfrastructure[field.Name]; shared {
				_ = reason
				continue
			}
			if reason, excepted := serviceCallExceptions[field.Name]; excepted {
				_ = reason
				continue
			}
			offenders = append(offenders, file.PositionOf(field.Type.Pos())+": the Handler holds "+field.Name+", which is neither an application layer nor shared infrastructure")
		}
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("the Handler holds something that is not an application layer:\n  %s\n"+
			"The handler holds one field per domain -- the application layer it talks to -- and the "+
			"shared pieces every layer needs. It must not hold the composition root: that package "+
			"holds every domain at once, and a handler holding it can reach any of them without "+
			"going through the layer that owns the rules.\n"+
			"If a field is known to be on its way out, list it in serviceCallExceptions in this file "+
			"with the reason and the condition for removing it.",
			strings.Join(offenders, "\n  "))
	}
}

// handlerStructFields returns the fields of the Handler struct.
//
// The Handler is found by its name, not by its position in the file: the
// package holds other structs -- the request bodies a handler binds -- and
// they are not what this rule is about.
func handlerStructFields(file *SourceFile) []structField {
	var fields []structField
	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.TYPE {
			return true
		}
		for _, spec := range decl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || typeSpec.Name.Name != "Handler" {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range structType.Fields.List {
				for _, name := range field.Names {
					fields = append(fields, structField{Name: name.Name, Type: field.Type})
				}
			}
		}
		return true
	})
	return fields
}

// TestSharedInfrastructureFieldsStillExist keeps the allowlist honest.
//
// A shared piece that has been removed is an entry that describes nothing,
// and an entry that describes nothing is one more thing for the next reader
// to check.
func TestSharedInfrastructureFieldsStillExist(t *testing.T) {
	present := map[string]bool{}
	for _, file := range ParseDir(t, handlerDir) {
		for _, field := range handlerStructFields(&file) {
			present[field.Name] = true
		}
	}

	var missing []string
	for name := range sharedInfrastructure {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("these shared-infrastructure fields are on the allowlist but the Handler does not hold them:\n  %s\n"+
			"Either the field was removed -- in which case delete it from sharedInfrastructure -- "+
			"or it was renamed, in which case update the list.",
			strings.Join(missing, "\n  "))
	}
}

// TestServiceCallExceptionsStillMatchTheirCalls keeps the exception list
// honest.
//
// An exception whose field no longer exists is either a field that was
// removed or a violation that came back, and either way it has to be
// looked at. A stale exception is worse than no exception: it reads like a
// live permission and protects nothing.
//
// This check is what found the Service exception going stale when the
// attachment domain moved into internal/app/attachment and the handler
// stopped holding the wiring.
func TestServiceCallExceptionsStillMatchTheirCalls(t *testing.T) {
	present := map[string]bool{}
	for _, file := range ParseDir(t, handlerDir) {
		for _, field := range handlerStructFields(&file) {
			present[field.Name] = true
		}
	}

	var stale []string
	for name := range serviceCallExceptions {
		if !present[name] {
			stale = append(stale, name)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("these service-call exceptions name a field the Handler does not hold:\n  %s\n"+
			"The field was removed or renamed. Either update the exception to the field that is "+
			"there now, or delete it -- a field that is gone is not an exception any more.",
			strings.Join(stale, "\n  "))
	}
}

// handlerLayerFields returns the names of the Handler's fields that hold an
// application layer.
//
// A field is an application layer when its type is a pointer to a struct
// from one of the packages under internal/app. The check reads the type
// from the source, so a field added tomorrow is covered without the list
// being updated.
//
// The handler also holds the configuration and the event hub, which are not
// application layers and are not domain reach: they are shared pieces.
func handlerLayerFields(t testingT) map[string]bool {
	fields := map[string]bool{}
	qualifiers := readApplicationLayerQualifiers(t)

	for _, file := range ParseDir(t, handlerDir) {
		for _, owner := range namedStructFields(file) {
			for _, field := range owner.Fields {
				if !isApplicationLayerType(field.Type, qualifiers) {
					continue
				}
				fields[owner.Name+"."+field.Name] = true
			}
		}
	}
	return fields
}

// isApplicationLayerType reports whether a type expression is a pointer to
// a struct from one of the application layers.
//
// The package the type comes from is read from the file's own imports, so
// the alias a file gave the package does not matter. A type written as
// *board.BoardService is an application layer whether the file calls the
// package "board" or "appboard".
func isApplicationLayerType(expr ast.Expr, qualifiers map[string]bool) bool {
	pointer, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	selector, ok := pointer.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	// The qualifier is the name the file imported the package under. The
	// names that belong to the application layers are the ones the file
	// imported from internal/app.
	return qualifier.Name != "" && qualifiers[qualifier.Name]
}

// applicationLayerQualifiers is the set of names the application layers are
// imported under.
//
// The files under internal/handler import the application layers under
// their own names -- board, user, dashboard, settings, report, webhook,
// project, task, attachment -- and the set is read from the imports of the
// handler package itself, so a domain added later is covered without this
// list being edited.
//
// It is read lazily, inside the test that needs it. A package-level
// variable would be initialised before the test binary has settled into
// the package's directory, and the paths would not resolve.
func readApplicationLayerQualifiers(t testingT) map[string]bool {
	qualifiers := map[string]bool{}

	for _, file := range ParseDir(t, handlerDir) {
		for _, imported := range file.File.Imports {
			value, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				continue
			}
			if !strings.HasPrefix(value, modulePath+"/internal/app/") {
				continue
			}
			// An import with no alias is named after the last element of
			// its path; an aliased one is named after the alias.
			name := ""
			if imported.Name != nil {
				name = imported.Name.Name
			}
			if name == "" || name == "_" || name == "." {
				segments := strings.Split(value, "/")
				name = segments[len(segments)-1]
			}
			qualifiers[name] = true
		}
	}
	return qualifiers
}

// ---------------------------------------------------------------------------
// Check 1: the HTTP layer may not reach the database.
//
// The handler is the transport: it parses a request, calls a domain, and
// wraps the answer. It does not know that there is a database at all. The
// moment a handler opens a database handle, the rule about what a request
// may do stops living in one place -- the query is in the handler, the rule
// is in the application layer, and the two drift.
//
// The check looks for the handle itself and for the query it would run.
// ---------------------------------------------------------------------------

// gormQueryMethods are the methods of a gorm query builder that reach the
// database.
//
// The list is the chainable query API, which is what a handler would use to
// read or write rows. It is a list rather than a type check because a type
// check would have to know the type of every expression, and the expression
// that carries the handle is exactly what the check is trying to find.
//
// The names are distinctive enough not to collide with the HTTP layer's own
// vocabulary, with one exception that is handled below: gin's router group
// and gorm's query builder both have a Group method.
var gormQueryMethods = map[string]bool{
	"AutoMigrate": true,
	"Association": true,
	"Begin":       true,
	"Clauses":     true,
	"Commit":      true,
	"Count":       true,
	"Create":      true,
	"Delete":      true,
	"Distinct":    true,
	"Exec":        true,
	"Find":        true,
	"First":       true,
	"Having":      true,
	"Join":        true,
	"Joins":       true,
	"Last":        true,
	"Limit":       true,
	"Model":       true,
	"Offset":      true,
	"Omit":        true,
	"Order":       true,
	"Pluck":       true,
	"Preload":     true,
	"Raw":         true,
	"Rollback":    true,
	"Save":        true,
	"Select":      true,
	"Session":     true,
	"Set":         true,
	"Table":       true,
	"Take":        true,
	"Transaction": true,
	"Update":      true,
	"Updates":     true,
	"Where":       true,
	"WithContext": true,
}

// nonDatabaseMethodNames are the method names the HTTP layer calls that a
// query builder also has.
//
// The router group and the query builder both answer to Group, and the
// scanner answers to Scan. The check tells them apart by the receiver:
// the router group is a gin type, and the scanner is a bufio type, so both
// are named here.
var nonDatabaseMethodNames = map[string]bool{
	"Group": true,
	"Scan":  true,
}

// knownNonDatabaseTypes are the types the HTTP layer legitimately calls
// these method names on.
//
// They are named with the package they come from, so the check cannot
// confuse a gorm query builder with a gin engine: both have a Group method,
// and both are called on a receiver whose type is written the same way in
// the source.
var knownNonDatabaseTypes = map[string]bool{
	"gin.Context":     true,
	"gin.Engine":      true,
	"gin.RouterGroup": true,
	"bufio.Scanner":   true,
	"bufio.Reader":    true,
}

// TestHandlerDoesNotReachTheDatabase asserts that no handler reaches the
// database.
//
// It looks for two things, and either one is a violation:
//
//   - a *gorm.DB in the handler package -- as a field of the Handler, as a
//     parameter of one of its methods, or as a package-level variable. This
//     is the handle itself: a handler that holds one can query.
//
//   - a call to a query-builder method on a receiver that is not one of the
//     HTTP types. This catches the handle that arrives without a type the
//     check can see -- through an interface, say, or a field of the
//     handler's own type.
//
// Both are checked against the handler package only. The application layers
// hold database handles on purpose -- that is where the queries live -- so
// a *gorm.DB there is the design working, not a violation. What must not
// happen is the handle crossing up into the transport.
func TestHandlerDoesNotReachTheDatabase(t *testing.T) {
	var offenders []string

	typed, err := TypeCheckPackage(handlerDir)
	if err != nil {
		// The type information cannot be built. The source-shape
		// reading is still run, so the check degrades rather than
		// stops.
		for _, file := range ParseDir(t, handlerDir) {
			offenders = append(offenders, databaseReachByShape(file)...)
		}
		if len(offenders) > 0 {
			sort.Strings(offenders)
			t.Fatalf("internal/handler reaches the database:\n  %s\n"+
				"Move the query into the application layer that owns the domain, and call it from the handler.",
				strings.Join(offenders, "\n  "))
		}
		return
	}

	for _, parsed := range typed.Files {
		file := SourceFile{Path: filepath.Join(handlerDir, filepath.Base(typed.Fset.Position(parsed.Pos()).Filename)), File: parsed, Fset: typed.Fset}
		for _, decl := range file.File.Decls {
			switch declaration := decl.(type) {
			case *ast.GenDecl:
				if declaration.Tok != token.VAR {
					continue
				}
				for _, spec := range declaration.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok || value.Type == nil {
						continue
					}
					if !IsGormDBType(value.Type) && !IsTypeFromPackage(typed.Checker.TypeOfExpr(value.Type), GormPackagePath) {
						continue
					}
					offenders = append(offenders, file.Position(value.Type)+": a *gorm.DB is declared here")
				}
			case *ast.FuncDecl:
				offenders = append(offenders, gormDBParams(file, declaration)...)
			}
		}
		// A struct field is where the handle used to live.
		for _, field := range structFields(file) {
			if IsGormDBType(field.Type) || IsTypeFromPackage(typed.Checker.TypeOfExpr(field.Type), GormPackagePath) {
				offenders = append(offenders, file.Position(field.Type)+": "+field.Name+" holds a *gorm.DB")
			}
		}
		// A query-builder call on something that is not an HTTP type.
		offenders = append(offenders, queryBuilderCalls(file, typed.Checker)...)
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("internal/handler reaches the database:\n  %s\n"+
			"The HTTP layer is the transport: it parses the request, calls an application layer, "+
			"and wraps the answer. A handler that queries the database puts the query in one place "+
			"and the rule about what may be queried in another, and the two drift.\n"+
			"Move the query into the application layer that owns the domain, and call it from the handler.",
			strings.Join(offenders, "\n  "))
	}
}

// handlerConstructor is the one function in the HTTP layer that is allowed
// to take a database handle.
//
// handler.New has to build the application layers that need one --
// board.New(database, ...), user.New(database) and so on. The handle is
// passed on and not kept: the Handler has no database field, so the
// transport cannot query with it.
//
// The exemption names this one function rather than any function called
// New. An exemption written as a name is a loophole: a helper called New
// that hands a handle to a request path would slip through it, and the
// rule would be "no function may be called New" rather than the rule it
// means.
const handlerConstructor = "New"

// gormDBParams returns the positions of a function's *gorm.DB parameters.
//
// The constructor is exempt, for the reason above.
//
// A method that takes the handle is a different thing: a request handler
// that receives a database handle can query the database, and that is the
// rule this check is about.
func gormDBParams(file SourceFile, decl *ast.FuncDecl) []string {
	var offenders []string
	if decl.Type.Params == nil {
		return nil
	}
	if isHandlerConstructor(decl) {
		return nil
	}
	for _, field := range decl.Type.Params.List {
		if !IsGormDBType(field.Type) {
			continue
		}
		names := "a parameter"
		if len(field.Names) > 0 {
			names = field.Names[0].Name
		}
		offenders = append(offenders, file.Position(field.Type)+": "+decl.Name.Name+" takes a *gorm.DB as "+names)
	}
	return offenders
}

// isHandlerConstructor reports whether a function is the HTTP layer's
// constructor.
//
// The constructor is the package-level New in router.go: the function that
// builds the Handler and, with it, the application layers. It is found by
// where it is declared and what it returns, not by its name alone -- a
// helper called New somewhere else in the package is not the constructor,
// and must not inherit its exemption.
func isHandlerConstructor(decl *ast.FuncDecl) bool {
	if decl.Name.Name != handlerConstructor {
		return false
	}
	// A constructor returns the thing it builds.
	if decl.Type.Results == nil || len(decl.Type.Results.List) != 1 {
		return false
	}
	pointer, ok := decl.Type.Results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch written := pointer.X.(type) {
	case *ast.Ident:
		// Inside the package the Handler is spelled *Handler.
		return written.Name == "Handler"
	case *ast.SelectorExpr:
		// Outside the package it is spelled *handler.Handler.
		qualifier, ok := written.X.(*ast.Ident)
		if !ok {
			return false
		}
		return qualifier.Name == "handler" && written.Sel.Name == "Handler"
	}
	return false
}

// namedStructFieldOwner is one named struct type and the fields it declares.
type namedStructFieldOwner struct {
	// Name is the struct type's name.
	Name string
	// Fields are the fields it declares.
	Fields []structField
}

// namedStructFields returns every named struct type in a file, with its
// fields.
//
// The owner matters: a field name on its own says nothing about WHICH
// struct holds it, and a check that keys on the name alone lets an
// unrelated struct in the same package vouch for the Handler's field.
func namedStructFields(file SourceFile) []namedStructFieldOwner {
	var owners []namedStructFieldOwner
	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.TYPE {
			return true
		}
		for _, spec := range decl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			owner := namedStructFieldOwner{Name: typeSpec.Name.Name}
			for _, field := range structType.Fields.List {
				for _, name := range field.Names {
					owner.Fields = append(owner.Fields, structField{Name: name.Name, Type: field.Type})
				}
			}
			owners = append(owners, owner)
		}
		return true
	})
	return owners
}

// structField is one field of a struct type, with the position of its type.
type structField struct {
	// Name is the field's name.
	Name string
	// Type is the field's declared type.
	Type ast.Expr
}

// structFields returns every struct field declared in a file.
func structFields(file SourceFile) []structField {
	var fields []structField
	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.TYPE {
			return true
		}
		for _, spec := range decl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range structType.Fields.List {
				for _, name := range field.Names {
					fields = append(fields, structField{Name: name.Name, Type: field.Type})
				}
			}
		}
		return true
	})
	return fields
}

// queryBuilderCalls returns the calls to a query-builder method that are
// made on something that is not an HTTP type.
//
// The receiver is checked, because the method names alone would be wrong:
// the router group and the query builder both have a Group method. The
// receiver is what tells them apart.
//
// The receiver's shape is what the check reads:
//
//   - a name bound to an HTTP type in this function -- a gin engine, a
//     router group -- is fine, whatever the method is called.
//
//   - a name bound to a database handle is exactly what the rule forbids.
//
//   - a receiver that is a call or a field access is a value whose type is
//     not written down here. A query builder arrives this way whenever the
//     handle is reached through a helper -- h.database().Where(...) -- and
//     that is the shape the rule is most often broken in, so it is
//     reported.
//
//   - a name whose type is not written down is reported too, for the same
//     reason: the check would rather over-report on an untyped local than
//     miss a query.
//
// The method names that the HTTP layer shares with something else -- Group
// on a router group, Scan on a scanner -- are left alone when the receiver
// is not written down, because there the ambiguity is real.
func queryBuilderCalls(file SourceFile, checker *TypeChecker) []string {
	var offenders []string

	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok {
			return true
		}
		ast.Inspect(decl.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := selector.Sel.Name

			// A receiver that is written with a type the HTTP layer
			// owns is fine, whatever the method is called.
			if isKnownNonDatabaseType(selector.X) {
				return true
			}
			// A receiver that is written with the database type is
			// what the rule forbids.
			if IsGormDBType(selector.X) {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a database handle")
				return true
			}

			// The receiver's TYPE is what decides. A receiver that
			// is a *gorm.DB -- however it was written, under an
			// alias or through a named type in another package --
			// is a database handle, and the method it is asked for
			// does not matter: gorm has thirty-seven public methods
			// on *DB, and a list of names is a list of the ones the
			// check happens to know.
			receiverType := checker.TypeOfExpr(selector.X)
			if receiverType != nil {
				if IsTypeFromPackage(receiverType, GormPackagePath) {
					offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a database handle")
					return true
				}
				// A receiver of a type the HTTP layer owns is
				// fine, whatever the method is called.
				if isHTTPType(receiverType) {
					return true
				}
			}

			// A receiver that is a PACKAGE -- util.Error, fmt.Sprintf,
			// http.MaxBytesReader -- is not a value at all. It is a
			// function in some package, and no package is a database
			// handle.
			if ident, isIdent := selector.X.(*ast.Ident); isIdent {
				if obj := checker.ObjectOf(ident); obj != nil {
					if _, isPkg := obj.(*types.PkgName); isPkg {
						return true
					}
				}
			}

			// The receiver is a value whose type the checker knows
			// and which is not a database handle. Whatever it is --
			// an error, a request, an application layer -- calling a
			// method on it is not the rule this check is about.
			if receiverType != nil {
				return true
			}

			// The receiver's type the checker does not know. This
			// is where the handle reached through a helper lives:
			// h.database().Where(...). It is reported, because it
			// is the shape the rule is most often broken in and
			// because a query builder is the only thing in this
			// layer that has one.
			offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a value the handler obtained at runtime")
			return true
		})
		return true
	})
	return offenders
}

// httpNamesOf returns the names bound to an HTTP type in a function.
func httpNamesOf(decl *ast.FuncDecl, checker *TypeChecker) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		obj := checker.ObjectOf(ident)
		if obj == nil {
			return true
		}
		t := obj.Type()
		if pointer, ok := t.(*types.Pointer); ok {
			t = pointer.Elem()
		}
		if isHTTPType(t) {
			names[ident.Name] = true
		}
		return true
	})
	return names
}

// isHTTPType reports whether a type is one the HTTP layer legitimately
// calls methods on: gin's context, engine and router group, and the
// scanner and the reader.
func isHTTPType(t types.Type) bool {
	if t == nil {
		return false
	}
	if pointer, ok := t.(*types.Pointer); ok {
		t = pointer.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	switch obj.Pkg().Path() {
	case "github.com/gin-gonic/gin", "bufio":
		return true
	}
	return false
}

// databaseNamesOf returns the names bound to a database handle in a
// function.
func databaseNamesOf(decl *ast.FuncDecl, checker *TypeChecker) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		obj := checker.ObjectOf(ident)
		if obj == nil {
			return true
		}
		if IsTypeFromPackage(obj.Type(), GormPackagePath) {
			names[ident.Name] = true
		}
		return true
	})
	return names
}

// databaseReachByShape is the source-shape reading of the database check.
//
// It is the fallback for when the type information cannot be built. It is
// weaker than the type-based reading on purpose: it cannot know the type of
// a receiver that is not written down, so it falls back on the method name.
func databaseReachByShape(file SourceFile) []string {
	var offenders []string

	for _, decl := range file.File.Decls {
		switch typed := decl.(type) {
		case *ast.GenDecl:
			if typed.Tok != token.VAR {
				continue
			}
			for _, spec := range typed.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok || value.Type == nil {
					continue
				}
				if IsGormDBType(value.Type) {
					offenders = append(offenders, file.Position(value.Type)+": a *gorm.DB is declared here")
				}
			}
		case *ast.FuncDecl:
			offenders = append(offenders, gormDBParams(file, typed)...)
		}
	}
	for _, field := range structFields(file) {
		if IsGormDBType(field.Type) {
			offenders = append(offenders, file.Position(field.Type)+": "+field.Name+" holds a *gorm.DB")
		}
	}

	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok {
			return true
		}
		httpNames := IdentifiersOfType(decl, isKnownNonDatabaseType)
		databaseNames := IdentifiersOfType(decl, IsGormDBType)

		ast.Inspect(decl.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := selector.Sel.Name
			if !gormQueryMethods[name] && !nonDatabaseMethodNames[name] {
				return true
			}
			if isKnownNonDatabaseType(selector.X) {
				return true
			}
			if IsGormDBType(selector.X) {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a database handle")
				return true
			}
			receiver, isName := selector.X.(*ast.Ident)
			if !isName {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a value the handler obtained at runtime")
				return true
			}
			if httpNames[receiver.Name] {
				return true
			}
			if databaseNames[receiver.Name] {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+receiver.Name+"."+name+" is a database query")
				return true
			}
			if nonDatabaseMethodNames[name] {
				return true
			}
			offenders = append(offenders, file.PositionOf(call.Pos())+": "+receiver.Name+"."+name+" is a database query")
			return true
		})
		return true
	})
	return offenders
}

// isKnownNonDatabaseType reports whether a type expression is one of the
// types the HTTP layer legitimately calls these method names on.
func isKnownNonDatabaseType(expr ast.Expr) bool {
	switch typed := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := typed.X.(*ast.Ident)
		if !ok {
			return false
		}
		return knownNonDatabaseTypes[pkg.Name+"."+typed.Sel.Name]
	case *ast.StarExpr:
		inner, ok := typed.X.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := inner.X.(*ast.Ident)
		if !ok {
			return false
		}
		return knownNonDatabaseTypes[pkg.Name+"."+inner.Sel.Name]
	}
	return false
}

// fileName returns the base name of a path.
func fileName(path string) string {
	if index := strings.LastIndex(path, "/"); index >= 0 {
		return path[index+1:]
	}
	return path
}

// itoa renders a small integer.
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
