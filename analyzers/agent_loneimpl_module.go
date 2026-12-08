package analyzers

import (
	"fmt"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// packageTree is the set of packages an interface's implementations are
// counted across: its module, or in GOPATH mode the src directory its import
// path sits under. A nil env runs the go command in the process environment,
// the one the driver loaded the module with.
type packageTree struct {
	root string
	env  []string
}

// treeLoads loads each package tree once per run. A pass sees only its own
// package and that package's dependencies, while an implementation usually
// sits in a package that imports the interface's, or in one the command line
// never named.
type treeLoads struct {
	trees map[string]func() ([]*packages.Package, error)
	mu    sync.Mutex
}

// treeOf returns the tree pass's package belongs to, and false when it cannot
// be placed, as for a package the command line names by its files. GOPATH mode
// is set in the load's environment because analysistest loads its GOPATH
// fixtures through a config, not the process environment.
func treeOf(pass *analysis.Pass) (packageTree, bool) {
	if pass.Module != nil && pass.Module.Dir != "" {
		return packageTree{root: pass.Module.Dir}, true
	}

	dir, found := packageDir(pass)
	if !found {
		return packageTree{}, false
	}

	src, found := strings.CutSuffix(dir, string(filepath.Separator)+filepath.FromSlash(pass.Pkg.Path()))
	if !found {
		return packageTree{}, false
	}

	env := append(os.Environ(), "GOPATH="+filepath.Dir(src), "GO111MODULE=off")

	return packageTree{root: src, env: env}, true
}

// packageDir returns the directory holding pass's files. It reads the
// unadjusted position, because a //line directive in a generated file would
// move Position to the source it names.
func packageDir(pass *analysis.Pass) (string, bool) {
	if len(pass.Files) == 0 {
		return "", false
	}

	return filepath.Dir(pass.Fset.PositionFor(pass.Files[0].Pos(), false).Filename), true
}

// loaded returns tree's packages, loading them on the first call for it.
func (loads *treeLoads) loaded(tree packageTree) ([]*packages.Package, error) {
	loads.mu.Lock()

	load, found := loads.trees[tree.root]
	if !found {
		load = sync.OnceValues(tree.load)
		loads.trees[tree.root] = load
	}

	loads.mu.Unlock()

	return load()
}

// load type-checks every package in the tree with its test files, under the
// build's GOOS, GOARCH, and tags. Syntax forces a check from source, because
// export data leaves out an unexported type no exported declaration reaches.
// ForTest tells the copy that a test build compiles from the plain one, since
// package IDs are opaque.
func (tree packageTree) load() ([]*packages.Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax |
			packages.NeedForTest,
		Dir:   tree.root,
		Env:   tree.env,
		Tests: true,
	}

	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("agentloneimpl: load the packages under %s: %w", tree.root, err)
	}

	return pkgs, nil
}

// implementedElsewhere reports whether a type declared in a package of tree
// other than path, test packages included, implements the interface name that
// path declares.
func (loads *treeLoads) implementedElsewhere(tree packageTree, path, name string) (bool, error) {
	pkgs, err := loads.loaded(tree)
	if err != nil {
		return false, err
	}

	views := interfaceViews{
		path:      path,
		name:      name,
		byPackage: map[*packages.Package]*packages.Package{},
		fallback:  fallbackCopy(pkgs, path, name),
	}

	return slices.ContainsFunc(pkgs, func(pkg *packages.Package) bool {
		if pkg.PkgPath == path {
			return false
		}

		iface, found := views.declaredFor(pkg)

		return found && slices.ContainsFunc(namedTypes(pkg.Types), func(typeName *types.TypeName) bool {
			return implementsByValueOrPointer(typeName.Type(), iface)
		})
	}), nil
}

// fallbackCopy returns the copy of the interface's package that a package
// importing neither copy is checked against: the plain build's, or the test
// build's when only a _test.go file declares the interface. A package that
// ./... leaves out, such as one under testdata, has neither, so only its
// importers count.
func fallbackCopy(pkgs []*packages.Package, path, name string) *packages.Package {
	var testCopy *packages.Package

	for _, pkg := range pkgs {
		switch {
		case pkg.PkgPath != path || pkg.Types.Scope().Lookup(name) == nil:
			continue
		case pkg.ForTest == "":
			return pkg
		default:
			testCopy = pkg
		}
	}

	return testCopy
}

// interfaceViews finds an interface as each loaded package sees it. A test
// build compiles the interface's package again, and a type in that build
// implements that copy, whose types are distinct from the plain build's.
type interfaceViews struct {
	byPackage map[*packages.Package]*packages.Package
	fallback  *packages.Package
	path      string
	name      string
}

// declaredFor returns the interface from the copy of its package that pkg's
// build imports, or from the fallback copy when pkg imports neither, since a
// type can implement an interface without naming its package.
func (views interfaceViews) declaredFor(pkg *packages.Package) (*types.Interface, bool) {
	declaring := views.imported(pkg)
	if declaring == nil {
		declaring = views.fallback
	}

	if declaring == nil {
		return nil, false
	}

	typeName, isType := declaring.Types.Scope().Lookup(views.name).(*types.TypeName)
	if !isType {
		return nil, false
	}

	iface, isIface := typeName.Type().Underlying().(*types.Interface)

	return iface, isIface
}

// imported returns the copy of the interface's package in pkg's imports, or
// nil. A build holds one copy of each package, so the first found is the one.
func (views interfaceViews) imported(pkg *packages.Package) *packages.Package {
	if pkg.PkgPath == views.path {
		return pkg
	}

	found, visited := views.byPackage[pkg]
	if visited {
		return found
	}

	for _, imp := range pkg.Imports {
		if found = views.imported(imp); found != nil {
			break
		}
	}

	views.byPackage[pkg] = found

	return found
}
