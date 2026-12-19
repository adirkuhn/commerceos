package main

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const modulePath = "github.com/adirkuhn/commerceos/"

// adminChecks are the checks inside a handler or use case that turn away
// anyone but an owner or admin (or only an owner, or only the platform's
// super admin), whatever rules they hold: tenant.IsTenantAdmin,
// tenant.IsTenantOwner, tenant.IsSuperAdmin, and a fixed role gate
// (middleware.RequireRole's closure) run from inside a handler. A new
// helper of the kind belongs here.
var adminChecks = map[string]bool{
	modulePath + "internal/tenant.IsTenantAdmin": true,
	modulePath + "internal/tenant.IsTenantOwner": true,
	superAdminCheck: true,
	modulePath + "infrastructure/middleware.RequireRole$1": true,
}

// superAdminCheck turns away everyone but the platform's super admin
// (#244); a route that reaches it is super-admin only.
const superAdminCheck = modulePath + "internal/tenant.IsSuperAdmin"

// superAdminPlumbing calls tenant.IsSuperAdmin without turning anyone
// away: tenant.WithTenant (every use case) and the repositories' tenant
// scope only lift row-level security for a super admin.
func superAdminPlumbing(caller *ssa.Function) bool {
	pkg := packageOf(caller)
	if pkg == nil {
		return false
	}
	path := pkg.Pkg.Path()
	return path == modulePath+"internal/tenant" || path == modulePath+"infrastructure/repositories"
}

// scan is the API's call graph, built once: loading and analysing the
// whole program takes a while.
var scan struct {
	once  sync.Once
	prog  *ssa.Program
	graph *callgraph.Graph
	named map[string]*ssa.Function   // runtime name -> function
	lits  map[string][]*ssa.Function // "file:line" -> function literals
	err   error
}

// callGraph is the call graph of package main (this API) and everything
// it imports, with interface and function-value calls resolved by the
// types that can flow there (VTA): a handler's call through its use-case
// interface reaches the use case the router wires in.
func callGraph(t *testing.T) {
	t.Helper()
	scan.once.Do(func() {
		pkgs, err := loadOwnPackages()
		if err != nil {
			scan.err = err
			return
		}
		// Libraries come in as types only: their code is not followed
		// (followed), so building it would only cost time (#244).
		prog, _ := ssautil.Packages(pkgs, ssa.InstantiateGenerics)
		prog.Build()
		fns := ssautil.AllFunctions(prog)
		scan.prog, scan.graph = prog, vta.CallGraph(fns, nil)
		scan.named, scan.lits = map[string]*ssa.Function{}, map[string][]*ssa.Function{}
		for f := range fns {
			if f.Pkg == nil && f.Origin() == nil {
				continue
			}
			if f.Parent() != nil {
				p := prog.Fset.Position(f.Pos())
				key := fmt.Sprintf("%s:%d", p.Filename, p.Line)
				scan.lits[key] = append(scan.lits[key], f)
				continue
			}
			if name := runtimeName(f); name != "" {
				scan.named[name] = f
			}
		}
	})
	require.NoError(t, scan.err)
}

// loadOwnPackages loads, from source, this API's own packages that
// package main imports at any depth; the libraries they use come from
// the build cache's export data, which is much quicker than
// type-checking every library from source.
func loadOwnPackages() ([]*packages.Package, error) {
	graph, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps}, ".")
	if err != nil {
		return nil, err
	}
	var own []string
	packages.Visit(graph, nil, func(p *packages.Package) {
		if strings.HasPrefix(p.PkgPath, modulePath) {
			own = append(own, p.PkgPath)
		}
	})
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, own...)
	if err != nil {
		return nil, err
	}
	if packages.PrintErrors(pkgs) > 0 {
		return nil, fmt.Errorf("the API's packages do not load")
	}
	return pkgs, nil
}

// runtimeName is f's name as runtime.FuncForPC gives it
// ("pkg.Func", "pkg.(*T).M", "pkg.T.M"); "" for a synthetic wrapper.
func runtimeName(f *ssa.Function) string {
	if f.Synthetic != "" || f.Pkg == nil {
		return ""
	}
	pkg := f.Pkg.Pkg.Path()
	recv := f.Signature.Recv()
	if recv == nil {
		return pkg + "." + f.Name()
	}
	typ := recv.Type().String() // "*pkg.T" or "pkg.T"
	if strings.HasPrefix(typ, "*") {
		return pkg + ".(*" + strings.TrimPrefix(typ[1:], pkg+".") + ")." + f.Name()
	}
	return pkg + "." + strings.TrimPrefix(typ, pkg+".") + "." + f.Name()
}

// handlerFunc is the function a route's handler runs: a method value
// ("-fm") is its method, a function literal is found by where it is.
func handlerFunc(h gin.HandlerFunc) (*ssa.Function, string) {
	pc := reflect.ValueOf(h).Pointer()
	rf := runtime.FuncForPC(pc)
	name := strings.TrimSuffix(rf.Name(), "-fm")
	if f, ok := scan.named[name]; ok {
		return f, name
	}
	file, line := rf.FileLine(rf.Entry())
	if fs := scan.lits[fmt.Sprintf("%s:%d", file, line)]; len(fs) == 1 {
		return fs[0], name
	}
	return nil, name
}

// reachesAdminCheck: the calls from f to an admin check, as the chain of
// functions on the way; nil when f reaches none. Only the API's own code
// is followed: the call graph sends a library's callbacks (sync.Once, gin's
// Next, ...) to every function any caller ever hands it.
func reachesAdminCheck(f *ssa.Function) []string {
	start := scan.graph.Nodes[f]
	if start == nil {
		return nil
	}
	from := map[*callgraph.Node]*callgraph.Node{start: nil}
	queue := []*callgraph.Node{start}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if n.Func != f && adminChecks[funcKey(n.Func)] {
			var path []string
			for ; n != nil; n = from[n] {
				path = append([]string{shortName(n.Func)}, path...)
			}
			return path
		}
		for _, e := range n.Out {
			if funcKey(e.Callee.Func) == superAdminCheck && superAdminPlumbing(n.Func) {
				continue
			}
			if _, seen := from[e.Callee]; !seen && followed(e.Callee.Func) {
				from[e.Callee] = n
				queue = append(queue, e.Callee)
			}
		}
	}
	return nil
}

// followed: the API's own code, an admin check, or a synthetic wrapper
// (a bound method value, ...) around one.
func followed(f *ssa.Function) bool {
	if f == nil {
		return false
	}
	if adminChecks[funcKey(f)] {
		return true
	}
	pkg := packageOf(f)
	if pkg == nil {
		return f.Synthetic != ""
	}
	return strings.HasPrefix(pkg.Pkg.Path(), modulePath)
}

func packageOf(f *ssa.Function) *ssa.Package {
	if f.Pkg != nil {
		return f.Pkg
	}
	if o := f.Origin(); o != nil {
		return o.Pkg
	}
	return nil
}

// funcKey: "pkg.Func", or "pkg.Outer$1" for a function literal.
func funcKey(f *ssa.Function) string {
	if f == nil || f.Pkg == nil {
		return ""
	}
	return f.Pkg.Pkg.Path() + "." + f.Name()
}

func shortName(f *ssa.Function) string {
	return strings.ReplaceAll(f.String(), modulePath, "")
}

// adminCheckedWrites is every write route whose handler -- or a use case
// it calls, at any depth -- reaches an admin check (adminChecks): a
// customer_user is turned away there whatever rules they hold. The value
// is the chain of calls that gets there. A route whose handler can't be
// found in the call graph fails the test: it would go unchecked.
func adminCheckedWrites(t *testing.T, e *gin.Engine) map[string][]string {
	t.Helper()
	callGraph(t)
	out := map[string][]string{}
	for key, chain := range routeChains(t, e) {
		method, _, _ := strings.Cut(key, " ")
		if !isWrite(method) {
			continue
		}
		f, name := handlerFunc(chain[len(chain)-1])
		if !assertFound(t, f != nil, "%s: its handler %s is not in the call graph, so no admin check in it can be seen", key, name) {
			continue
		}
		if path := reachesAdminCheck(f); path != nil {
			out[key] = path
		}
	}
	return out
}

func assertFound(t *testing.T, ok bool, msg string, args ...any) bool {
	t.Helper()
	if !ok {
		t.Errorf(msg, args...)
	}
	return ok
}

// ownerOnlyGated is every write only owners and admins can make: behind a
// fixed role gate in its chain (roleGatedWrites) or an admin check in its
// handler or use case (adminCheckedWrites).
func ownerOnlyGated(t *testing.T, e *gin.Engine) map[string]bool {
	t.Helper()
	out := roleGatedWrites(t, e)
	for key := range adminCheckedWrites(t, e) {
		out[key] = true
	}
	return out
}
