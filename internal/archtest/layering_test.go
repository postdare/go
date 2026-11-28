package archtest

import (
	"go/ast"
	"go/token"
	"sort"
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
// The service layer is forbidden because it is the wiring: it imports the
// application layers, so an application layer that imported it back would
// close a cycle. That is why internal/app/board has an Attachments port and
// internal/app/task has a Reports port -- the narrow interface a domain
// borrows through, so the borrowing does not become an import.
var forbiddenAppImports = map[string]string{
	"handler": "the HTTP layer is above the application layers: an application layer that imports it would put the transport into the domain",
	"service": "the service layer is the wiring that imports the application layers: importing it back would close a cycle. Borrow through a narrow port instead.",
}

// Check 2: an application layer may not import the HTTP layer or the
// service layer.
//
// The test files are exempt. A test may import the service layer to reuse
// a fixture -- internal/app/board's own tests do exactly that -- and a test
// may import another application layer to check that the two do not talk to
// each other. The rule is about the code that ships.
func TestAppLayersDoNotImportTheTransportOrTheWiring(t *testing.T) {
	var offenders []string

	for _, file := range ParseDir(t, appDir) {
		for _, imported := range ImportedModulePackages(&file) {
			pkg := PackageOf(imported.Path)
			reason, forbidden := forbiddenAppImports[pkg]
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

	for _, file := range ParseDir(t, appDir) {
		owner := AppPackageOf(&file)
		if owner == "" {
			continue
		}
		for _, imported := range ImportedModulePackages(&file) {
			pkg := PackageOf(imported.Path)
			if pkg == owner || !IsAppPackage(pkg) {
				continue
			}
			// A recorded exception overrides the general rule, so a pair
			// that is allowed for a stated reason is not reported.
			if _, allowed := appLayerPairAllowed(owner, pkg); allowed {
				continue
			}
			offenders = append(offenders, imported.Position+": "+owner+" imports "+pkg)
		}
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
// Check 4: the HTTP layer may not call the service layer directly.
//
// The handler talks to an application layer. The service layer is the
// wiring, and the one place it is left is the attachment bookkeeping --
// which is being moved into its own application layer as this is written.
//
// The exceptions below are the calls that are known and being fixed. They
// are listed by file and line, with the reason and the condition for
// removing them, so that the check is honest about what it is currently
// allowing rather than quietly narrowing the rule.
// ---------------------------------------------------------------------------

// serviceCallExceptions are the calls from the HTTP layer into the service
// layer that are known, listed, and being fixed.
//
// Each entry carries the file, the line the call is on, and why the
// exception exists. When the attachment domain moves into
// internal/app/attachment, the handler will call that layer instead, these
// two entries go, and the check covers the whole HTTP layer with no
// exception at all.
var serviceCallExceptions = map[string]map[int]string{
	"attachments.go": {
		33: "the attachment domain has not been moved into an application layer yet. REMOVE THIS EXCEPTION when internal/app/attachment exists and the handler calls it instead of h.Service.SaveAttachment.",
		70: "the attachment domain has not been moved into an application layer yet. REMOVE THIS EXCEPTION when internal/app/attachment exists and the handler calls it instead of h.Service.OpenAttachment.",
	},
}

// TestHandlerDoesNotCallTheServiceLayer asserts that the HTTP layer reaches
// its domains through the application layers, not through the wiring.
//
// The call is found by the receiver, not by the method name: h.Service is a
// field of the handler, and calling anything on it is a call into the
// service layer. A call on h.Board or h.Tasks is a call into an application
// layer, which is exactly what this rule wants.
func TestHandlerDoesNotCallTheServiceLayer(t *testing.T) {
	var offenders []string

	for _, file := range ParseDir(t, handlerDir) {
		name := fileName(file.Path)
		exceptions := serviceCallExceptions[name]

		ast.Inspect(file.File, func(node ast.Node) bool {
			decl, ok := node.(*ast.FuncDecl)
			if !ok {
				return true
			}
			// The names that stand for the service layer inside this
			// function: the handler's own field, and any local variable
			// it was copied into.
			//
			// The copy matters. A handler that writes
			//
			//	svc := h.Service
			//	svc.SaveAttachment(...)
			//
			// is calling the service layer just as much as one that writes
			// h.Service.SaveAttachment(...), and a check that only knows
			// the second shape is a check with a hole in it.
			aliases := serviceLayerAliases(decl)

			ast.Inspect(decl.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				// The receiver is either the handler's own field --
				// h.Service.SaveAttachment -- or a local variable the
				// service layer was copied into -- svc.SaveAttachment.
				var through string
				switch receiver := selector.X.(type) {
				case *ast.SelectorExpr:
					outer, ok := receiver.X.(*ast.Ident)
					if !ok || receiver.Sel.Name != "Service" {
						return true
					}
					if !aliases[outer.Name+".Service"] {
						return true
					}
					through = outer.Name + ".Service"
				case *ast.Ident:
					if !aliases[receiver.Name] {
						return true
					}
					through = receiver.Name
				default:
					return true
				}
				line := file.Fset.Position(call.Pos()).Line
				if reason, excepted := exceptions[line]; excepted {
					_ = reason
					return true
				}
				offenders = append(offenders, file.PositionOf(call.Pos())+": the handler calls the service layer through "+through+"."+selector.Sel.Name)
				return true
			})
			return true
		})
	}

	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("the HTTP layer calls the service layer directly:\n  %s\n"+
			"The handler is the transport: it parses the request, calls an application layer, and "+
			"wraps the answer. The service layer is the wiring, and the domains it still holds are "+
			"on their way into application layers of their own.\n"+
			"If a call is known to be on its way out, list it in serviceCallExceptions in this file "+
			"with the line, the reason and the condition for removing it.",
			strings.Join(offenders, "\n  "))
	}
}

// serviceLayerAliases returns the names that stand for the service layer
// inside a function.
//
// The handler's receiver is one of them: h.Service is the field the
// wiring is reached through. A local variable it was copied into is
// another: the copy is the same object under another name, and a call
// through it is a call into the service layer.
//
// The copies are found by their right-hand side, so the name a copy is
// given does not matter -- only what it was copied from does.
//
// The result is the set of names a call may be made *through*. It is not
// the set of names that hold the service layer: h itself is in the first
// set but not in the second, because h.loadBoard is the handler's own
// method and not the wiring.
func serviceLayerAliases(decl *ast.FuncDecl) map[string]bool {
	aliases := map[string]bool{}

	// The handler's own field, h.Service.
	if decl.Recv != nil {
		for _, field := range decl.Recv.List {
			for _, name := range field.Names {
				aliases[name.Name+".Service"] = true
			}
		}
	}

	// Local variables copied from one of those.
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		statement, ok := node.(*ast.AssignStmt)
		if !ok || len(statement.Lhs) != 1 || len(statement.Rhs) != 1 {
			return true
		}
		left, ok := statement.Lhs[0].(*ast.Ident)
		if !ok {
			return true
		}
		right, ok := statement.Rhs[0].(*ast.SelectorExpr)
		if !ok || right.Sel.Name != "Service" {
			return true
		}
		outer, ok := right.X.(*ast.Ident)
		if !ok {
			return true
		}
		if aliases[outer.Name+".Service"] {
			aliases[left.Name] = true
		}
		return true
	})
	return aliases
}

// The exceptions above must not rot. An exception whose line no longer
// holds the call it was written for is either a line that moved or a
// violation that came back, and either way it has to be looked at.
func TestServiceCallExceptionsStillMatchTheirCalls(t *testing.T) {
	found := map[string]map[int]bool{}

	for _, file := range ParseDir(t, handlerDir) {
		name := fileName(file.Path)
		if _, listed := serviceCallExceptions[name]; !listed {
			continue
		}
		if found[name] == nil {
			found[name] = map[int]bool{}
		}
		ast.Inspect(file.File, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.SelectorExpr)
			if !ok || receiver.Sel.Name != "Service" {
				return true
			}
			outer, ok := receiver.X.(*ast.Ident)
			if !ok || outer.Name != "h" {
				return true
			}
			found[name][file.Fset.Position(call.Pos()).Line] = true
			return true
		})
	}

	var stale []string
	for name, lines := range serviceCallExceptions {
		for line := range lines {
			if !found[name][line] {
				stale = append(stale, name+":"+itoa(line))
			}
		}
	}
	for name, lines := range found {
		for line := range lines {
			if _, listed := serviceCallExceptions[name]; !listed {
				continue
			}
			if !lines[line] {
				continue
			}
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("these service-call exceptions no longer match a call:\n  %s\n"+
			"The line moved or the call was removed. Either move the exception to the line the call "+
			"is on now, or delete it -- a call that is gone is not an exception any more.",
			strings.Join(stale, "\n  "))
	}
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
	"gin.Context":    true,
	"gin.Engine":     true,
	"gin.RouterGroup": true,
	"bufio.Scanner":  true,
	"bufio.Reader":   true,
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

	for _, file := range ParseDir(t, handlerDir) {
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
					if !IsGormDBType(value.Type) {
						continue
					}
					offenders = append(offenders, file.Position(value.Type)+": a *gorm.DB is declared here")
				}
			case *ast.FuncDecl:
				offenders = append(offenders, gormDBParams(file, typed)...)
			}
		}
		// A struct field is where the handle used to live.
		for _, field := range structFields(file) {
			if IsGormDBType(field.Type) {
				offenders = append(offenders, file.Position(field.Type)+": "+field.Name+" holds a *gorm.DB")
			}
		}
		// A query-builder call on something that is not an HTTP type.
		offenders = append(offenders, queryBuilderCalls(file)...)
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
func queryBuilderCalls(file SourceFile) []string {
	var offenders []string

	ast.Inspect(file.File, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok {
			return true
		}
		// The names bound to a known HTTP type in this function.
		httpNames := IdentifiersOfType(decl, isKnownNonDatabaseType)
		// The names bound to a database handle in this function.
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

			// A receiver that is written with a type the HTTP layer owns
			// is fine, whatever the method is called.
			if isKnownNonDatabaseType(selector.X) {
				return true
			}
			// A receiver that is written with the database type is what
			// the rule forbids.
			if IsGormDBType(selector.X) {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a database handle")
				return true
			}

			receiver, isName := selector.X.(*ast.Ident)
			if !isName {
				// The receiver is a call or a field access: a value whose
				// type is not written here. It is reported, because that is
				// how a query builder arrives when the handle is reached
				// through a helper.
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+name+" is called on a value the handler obtained at runtime")
				return true
			}

			// A name bound to an HTTP type in this function is fine.
			if httpNames[receiver.Name] {
				return true
			}
			// A name bound to a database handle is what the rule forbids.
			if databaseNames[receiver.Name] {
				offenders = append(offenders, file.PositionOf(call.Pos())+": "+receiver.Name+"."+name+" is a database query")
				return true
			}
			// A name whose type is not written down: the check cannot tell
			// what it is. It is reported when the method is one only a
			// query builder has, and left alone when the name is one the
			// HTTP layer shares with something else.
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
