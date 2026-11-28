package archtest

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// The type information the checks read.
//
// A check that reads the SOURCE decides what a thing is by its name: a
// receiver written as "gorm.DB" is a database handle, and a receiver whose
// type is not written down is not. Both readings are wrong often enough to
// matter:
//
//   - a type written under another name -- an alias, a dot import, a named
//     type in another package -- is not "gorm.DB", so the handle is
//     invisible;
//   - a type written down is not enough to know which of the two things
//     that share a name it is: gin's router group and gorm's query builder
//     both answer to Group.
//
// So the checks read the TYPES. The Go standard library can do this
// offline: go/importer's "source" importer resolves a package from its
// sources, and the packages this module depends on are in the module
// cache. No network and no extra dependency are needed.
//
// The importer is expensive -- it type-checks the whole dependency graph
// once -- so it is built once and shared. The type information for one
// package is then read from it.

// TypeChecker holds the type information for one package.
type TypeChecker struct {
	// Info carries the object every identifier resolves to.
	Info *types.Info
	// Pkg is the type-checked package.
	Pkg *types.Package
	// Fset carries the positions.
	Fset *token.FileSet
}

// ObjectOf returns the object an identifier resolves to.
func (t *TypeChecker) ObjectOf(ident *ast.Ident) types.Object {
	if t == nil || t.Info == nil {
		return nil
	}
	return t.Info.Uses[ident]
}

// TypeOfExpr returns the type an expression has.
//
// The expression map is asked first, because it answers for every
// expression -- a call's result, a field access, a channel receive -- and
// not only for the identifiers. The object maps are the fallback for the
// identifiers the expression map does not carry.
func (t *TypeChecker) TypeOfExpr(expr ast.Expr) types.Type {
	if t == nil || t.Info == nil {
		return nil
	}
	if value, ok := t.Info.Types[expr]; ok && value.Type != nil {
		return value.Type
	}
	switch typed := expr.(type) {
	case *ast.Ident:
		if obj := t.Info.Uses[typed]; obj != nil {
			return obj.Type()
		}
		if obj := t.Info.Defs[typed]; obj != nil {
			return obj.Type()
		}
	case *ast.SelectorExpr:
		if obj := t.Info.Uses[typed.Sel]; obj != nil {
			return obj.Type()
		}
	case *ast.ParenExpr:
		return t.TypeOfExpr(typed.X)
	case *ast.UnaryExpr:
		return t.TypeOfExpr(typed.X)
	}
	return nil
}

// IsNamedType reports whether a type is a named type (a struct or an
// interface declared by name) whose package is the one given.
func IsNamedType(t types.Type, packagePath string) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	return obj.Pkg().Path() == packagePath
}

// IsTypeFromPackage reports whether a type is a named type from the given
// package, or a pointer to one.
//
// This is the question the database check asks: "is this thing a
// *gorm.DB?". It is asked of the TYPE, not of the source text, so an alias
// -- "type Handle = gorm.DB" -- and a dot import are both answered
// correctly, and a same-named type from another package is not confused
// for it.
func IsTypeFromPackage(t types.Type, packagePath string) bool {
	if t == nil {
		return false
	}
	if pointer, ok := t.(*types.Pointer); ok {
		t = pointer.Elem()
	}
	return IsNamedType(t, packagePath)
}

// The packages the checks ask about by path.
const (
	// GormPackagePath is the import path of the database library.
	GormPackagePath = "gorm.io/gorm"
)

// typeCheckerCache holds one type checker per package directory.
type typeCheckerCache struct {
	mu       sync.Mutex
	imp      types.Importer
	fset     *token.FileSet
	checkers map[string]*TypedPackage
	errs     map[string]error
}

var checkers = &typeCheckerCache{
	imp:      nil,
	fset:     token.NewFileSet(),
	checkers: map[string]*TypedPackage{},
	errs:     map[string]error{},
}

// exportDataImporter returns an importer that reads the export data the
// Go toolchain has already written.
//
// The importer is the "gc" one -- it reads the compiled form of a package
// -- and it is given a lookup that resolves an import path to the export
// file `go list -export` names. That is what makes the type information
// available with NOTHING set up by hand: no GOPATH assembly, no source
// tree, no network, no extra dependency.
//
// The source importer could do the same job, but it needs the SOURCES of
// every dependency, which a module build does not lay out in a place it
// can find: the module cache is keyed by version, and the source importer
// looks in $GOPATH/src. Assembling that layout is possible -- mapping the
// module cache onto it with symlinks -- but it is a step somebody has to
// remember, and a check that quietly degrades when the step is missing is
// a check that quietly stops working.
//
// The export data is read from the build cache the toolchain already
// uses, so the cost is the compile the module would do anyway.
func exportDataImporter(fset *token.FileSet, dir string) (types.Importer, error) {
	output, err := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}} {{.Export}}", dir).Output()
	if err != nil {
		return nil, fmt.Errorf("go list -export: %w", err)
	}
	exports := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] == "" {
			continue
		}
		exports[fields[0]] = fields[1]
	}
	if len(exports) == 0 {
		return nil, fmt.Errorf("no export data for %s", dir)
	}
	lookup := func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	}
	return importer.ForCompiler(fset, "gc", lookup), nil
}

// TypedPackage is a package with its type information.
type TypedPackage struct {
	// Checker carries the type information.
	Checker *TypeChecker
	// Files are the parsed files, with the AST the type information
	// was built from.
	Files []*ast.File
	// Fset carries the positions.
	Fset *token.FileSet
}

// TypeCheckPackage returns the type information for the package in a
// directory, together with the parsed files it was built from.
//
// The files MUST be the ones the check walks: the type information is
// keyed by the identity of the AST nodes, so a file parsed a second time
// is a different set of nodes and the type information does not apply to
// it.
//
// It returns an error when the package cannot be type-checked -- which
// happens when a dependency cannot be resolved from the sources. The
// callers treat that as "the type is not known", and fall back to the
// source-shape reading, so a missing type information degrades the check
// rather than breaking the build.
func TypeCheckPackage(dir string) (*TypedPackage, error) {
	checkers.mu.Lock()
	defer checkers.mu.Unlock()

	if typed, ok := checkers.checkers[dir]; ok {
		return typed, checkers.errs[dir]
	}
	if err, ok := checkers.errs[dir]; ok {
		return nil, err
	}

	if checkers.imp == nil {
		// The importer is built once and shared: it reads the export
		// data of the whole dependency graph.
		imp, err := exportDataImporter(checkers.fset, dir)
		if err != nil {
			checkers.errs[dir] = err
			return nil, err
		}
		checkers.imp = imp
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		checkers.errs[dir] = err
		return nil, err
	}
	var files []*ast.File
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		parsed, err := parser.ParseFile(checkers.fset, path, nil, parser.ParseComments)
		if err != nil {
			checkers.errs[dir] = err
			return nil, err
		}
		files = append(files, parsed)
	}
	if len(files) == 0 {
		err := os.ErrNotExist
		checkers.errs[dir] = err
		return nil, err
	}

	info := &types.Info{
		Uses: map[*ast.Ident]types.Object{},
		Defs: map[*ast.Ident]types.Object{},
		// Types carries the type of every expression, not only of
		// the identifiers: a call's result, a field access, the
		// value of a <- channel receive. It is what lets the
		// checks know the type of a receiver that is not a plain
		// name.
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{
		Importer: checkers.imp,
		// A type error in one file must not stop the whole check: the
		// information for the other files is still good.
		Error: func(error) {},
	}
	pkg, err := conf.Check(filepath.Base(dir), checkers.fset, files, info)
	if err != nil {
		checkers.errs[dir] = err
		return nil, err
	}

	checker := &TypeChecker{Info: info, Pkg: pkg, Fset: checkers.fset}
	typed := &TypedPackage{Checker: checker, Files: files, Fset: checkers.fset}
	checkers.checkers[dir] = typed
	return typed, nil
}
