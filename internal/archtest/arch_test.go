// Package archtest holds the checks that keep the module's layers apart.
//
// The rules this package enforces used to live only in people's heads: the
// HTTP layer reaches the database through an application layer, an
// application layer never imports the HTTP layer, and two application layers
// never import each other. Every one of those rules was broken at least
// once during the two rounds of the layer move, and nothing noticed.
//
// So they are written down here, in a form that fails the build. A rule
// that is only a convention decays: the next refactor reads the code, not
// the convention, and a handler that opens a database handle looks like a
// perfectly reasonable thing to write.
//
// This package is its own package on purpose. The rules are about the shape
// of the module, not about any one layer, so a check that lived inside
// internal/handler would be about the handler only -- and a layer added
// tomorrow would have no guardrail at all. Here, one place describes the
// whole shape.
//
// The checks read the sources rather than the runtime, for the same reason
// internal/handler's public-route check does: the runtime can tell you that
// a dependency exists, but not that it is the wrong kind of dependency. The
// source keeps the distinction.
//
// A check that cannot fail is worse than no check, because it is a promise
// that is not kept. So every rule here is written as a plain, mechanical
// predicate over the AST, and each one is checked against a deliberately
// broken tree before it is trusted.
//
// The package holds no production code: it exists to be tested, and its
// whole content is the checks.
package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The module's own import path. Every rule below is expressed in terms of
// the path under it, so the checks read as statements about the layers
// rather than as string matching against a hard-coded prefix.
const modulePath = "github.com/hellodeveye/postdare-go"

// The directories the checks read, relative to this package.
//
// The paths are relative to internal/archtest, so they start at the
// module's internal directory's parent.
const (
	// internalDir holds every package of the module that is not the entry
	// point.
	internalDir = "../../internal"
	// appDir holds the application layers.
	appDir = "../../internal/app"
	// handlerDir holds the HTTP layer.
	handlerDir = "../../internal/handler"
)

// SourceFile is one parsed Go file, with the position information the
// failure messages quote.
type SourceFile struct {
	// Path is the file's path as the checks refer to it.
	Path string
	// File is the parsed AST.
	File *ast.File
	// Fset carries the positions of the nodes in File.
	Fset *token.FileSet
}

// Position renders the "file:line" of a node, for a failure message.
func (s *SourceFile) Position(node ast.Node) string {
	return s.PositionOf(node.Pos())
}

// PositionOf renders the "file:line" of a position, for a failure message
// about something that is not a node -- a call's position, say.
func (s *SourceFile) PositionOf(pos token.Pos) string {
	position := s.Fset.Position(pos)
	return position.Filename + ":" + strconv.Itoa(position.Line)
}

// IsTestFile reports whether a file is a test file.
//
// The production-code rules skip test files: a test may build a handler
// with a database handle, may import the service layer to reuse a fixture,
// and may import two application layers to check that they do not talk to
// each other. The rules are about the code that ships.
func IsTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go")
}

// testingT is the part of *testing.T the helpers need. It is named rather
// than spelled out so that the helper signatures read as prose.
type testingT interface {
	Helper()
	Fatalf(format string, args ...interface{})
}

// ParseDir parses every Go file in a directory tree, skipping test files.
//
// The tree is walked rather than listed, because a package may be split
// over several files and a check that only read the first one would miss
// the violation in the second.
func ParseDir(t testingT, dir string) []SourceFile {
	t.Helper()
	return parseDir(t, dir, false)
}

// ParseDirIncludingTests parses every Go file in a directory tree, test
// files included.
func ParseDirIncludingTests(t testingT, dir string) []SourceFile {
	t.Helper()
	return parseDir(t, dir, true)
}

// parseDir walks a directory tree and parses the Go files it finds.
func parseDir(t testingT, dir string, includeTests bool) []SourceFile {
	t.Helper()

	var files []SourceFile
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			// The front end's node_modules tree is not Go code of this
			// module, and the git directory holds no sources.
			if info.Name() == "node_modules" || info.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		name := info.Name()
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		if !includeTests && IsTestFile(name) {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, path, source, parser.ParseComments)
		if err != nil {
			return err
		}
		files = append(files, SourceFile{
			Path: filepath.ToSlash(path),
			File: parsed,
			Fset: fset,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return files
}

// ModuleImport is one import of a package of this module.
type ModuleImport struct {
	// Path is the imported package's import path.
	Path string
	// Position is where the import is written, for a failure message.
	Position string
}

// ImportedModulePackages returns the module-internal imports of a file.
//
// Only the module's own packages are of interest: an import of the
// standard library or of a third-party package cannot violate a rule about
// the module's own layering. A file's imports are read from its AST, so an
// import that is only mentioned in a comment is not counted, and a build
// tag that excludes a file does not hide it either.
func ImportedModulePackages(file *SourceFile) []ModuleImport {
	var imports []ModuleImport
	for _, spec := range file.File.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if !strings.HasPrefix(value, modulePath+"/") {
			continue
		}
		imports = append(imports, ModuleImport{
			Path:     value,
			Position: file.PositionOf(spec.Pos()),
		})
	}
	sort.Slice(imports, func(i, j int) bool {
		if imports[i].Path != imports[j].Path {
			return imports[i].Path < imports[j].Path
		}
		return imports[i].Position < imports[j].Position
	})
	return imports
}

// ImportedModulePaths returns the module-internal import paths of a file.
func ImportedModulePaths(file *SourceFile) []string {
	imports := ImportedModulePackages(file)
	paths := make([]string, 0, len(imports))
	for _, imported := range imports {
		paths = append(paths, imported.Path)
	}
	return paths
}

// PackageOf returns the module-internal package directory an import path
// belongs to, relative to internal/.
//
// For "github.com/hellodeveye/postdare-go/internal/app/board" it returns
// "app/board"; for "github.com/hellodeveye/postdare-go/internal/handler" it
// returns "handler". The empty string means the import is not under
// internal/ at all.
func PackageOf(importPath string) string {
	prefix := modulePath + "/internal/"
	if !strings.HasPrefix(importPath, prefix) {
		return ""
	}
	return strings.TrimPrefix(importPath, prefix)
}

// IsAppPackage reports whether a package directory is one of the
// application layers.
//
// The application layers are the packages under internal/app. A package
// deeper than that -- there are none today, but a sub-package of a domain
// would be one -- is part of its parent domain, and the rule that applies
// to it is the rule that applies to the domain.
func IsAppPackage(pkg string) bool {
	return pkg == "app" || strings.HasPrefix(pkg, "app/")
}

// AppPackageOf returns the application-layer package a file belongs to.
//
// A file under internal/app/board belongs to the "app/board" package. The
// file's own directory is used rather than its package clause, because a
// check about "which domain is this file in" is answered by where the file
// lives.
//
// A file in a SUBPACKAGE of a domain belongs to the DOMAIN, not to the
// subpackage: internal/app/board/queries is part of the board domain, and
// the rule that applies to it is the rule that applies to the board. That
// is what IsAppPackage's own comment promises, and a domain that imports
// its own subpackage is not a violation of "two domains import each
// other".
func AppPackageOf(file *SourceFile) string {
	return appPackageOfDir(filepath.Dir(file.Path))
}

// appPackageOfDir returns the application-layer package a directory belongs
// to, given the directory's path.
func appPackageOfDir(dir string) string {
	directory := filepath.ToSlash(filepath.Clean(dir))
	// The paths are relative to this package, so internal/app/board ends up
	// as "../internal/app/board".
	const marker = "internal/app/"
	index := strings.Index(directory, marker)
	if index < 0 {
		return ""
	}
	// The directory after the marker is the path under internal/app/:
	// "board", "board/queries", "task".
	rest := directory[index+len(marker):]
	// A subpackage of a domain is part of that domain: the first
	// segment is the domain, so internal/app/board/queries belongs to
	// app/board.
	if domain, _, found := strings.Cut(rest, "/"); found {
		return "app/" + domain
	}
	return "app/" + rest
}

// IsHandlerType reports whether a type expression is *handler.Handler.
//
// The HTTP layer is the one package that has a Handler, so the check reads
// the type by its package qualifier: "handler.Handler".
func IsHandlerType(expr ast.Expr) bool {
	pointer, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	selector, ok := pointer.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == "handler" && selector.Sel.Name == "Handler"
}

// IsGormDBType reports whether a type expression is *gorm.DB.
//
// The name gorm has to be the one the file imported: a type written as
// *gorm.DB in a file that imports gorm under another name is still a
// database handle, and the check below also looks for the import itself.
func IsGormDBType(expr ast.Expr) bool {
	pointer, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	selector, ok := pointer.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == "gorm" && selector.Sel.Name == "DB"
}

// IdentifiersOfType returns the names bound to a type in a function's
// scope.
//
// The names are the receiver, the parameters and the local variables whose
// declared type matches. It is how the checks that look for a call on a
// particular kind of value know which identifiers they are looking at
// without a full type checker.
func IdentifiersOfType(decl *ast.FuncDecl, matches func(ast.Expr) bool) map[string]bool {
	names := map[string]bool{}
	if decl.Recv != nil {
		for _, field := range decl.Recv.List {
			if !matches(field.Type) {
				continue
			}
			for _, name := range field.Names {
				names[name.Name] = true
			}
		}
	}
	if decl.Type.Params != nil {
		for _, field := range decl.Type.Params.List {
			if !matches(field.Type) {
				continue
			}
			for _, name := range field.Names {
				names[name.Name] = true
			}
		}
	}
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		statement, ok := node.(*ast.AssignStmt)
		if !ok || len(statement.Lhs) != 1 || len(statement.Rhs) != 1 {
			return true
		}
		left, ok := statement.Lhs[0].(*ast.Ident)
		if !ok {
			return true
		}
		if _, isCall := statement.Rhs[0].(*ast.CallExpr); isCall {
			// A short declaration whose right side is a call: the type is
			// inferred, so the check cannot see it from the syntax.
			return true
		}
		right, ok := statement.Rhs[0].(*ast.Ident)
		if ok && matches(right) {
			names[left.Name] = true
		}
		return true
	})
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		declaration, ok := node.(*ast.GenDecl)
		if !ok || declaration.Tok != token.VAR {
			return true
		}
		for _, spec := range declaration.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || value.Type == nil {
				continue
			}
			if !matches(value.Type) {
				continue
			}
			for _, name := range value.Names {
				names[name.Name] = true
			}
		}
		return true
	})
	return names
}
