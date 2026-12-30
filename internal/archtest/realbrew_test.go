package archtest

import (
	"go/ast"
	"strings"
	"testing"
)

// AGENTS.md hard rule 1: this machine runs a real Homebrew. Tests run on
// brewtest.NewMockRunner or a fake brew script (NewDefaultRunnerWithPath),
// never on brew.NewDefaultRunner(), except behind //go:build integration.
func TestTestsNeverUseTheRealRunner(t *testing.T) {
	for _, dir := range []string{"internal", "cmd"} {
		for _, f := range parseTree(t, dir) {
			if !f.isTest() || hasBuildTag(f.ast, "integration") {
				continue
			}
			ast.Inspect(f.ast, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					if fun.Name == "NewDefaultRunner" {
						t.Errorf("%s: NewDefaultRunner() in a test; use brewtest.NewMockRunner (AGENTS.md rule 1)", f.pos(call))
					}
				case *ast.SelectorExpr:
					if fun.Sel.Name == "NewDefaultRunner" {
						t.Errorf("%s: NewDefaultRunner() in a test; use brewtest.NewMockRunner (AGENTS.md rule 1)", f.pos(call))
					}
				}
				// app.New(Options{...}) without a Runner falls back to the real brew.
				if isAppNew(f, call) && len(call.Args) == 1 {
					if lit, ok := call.Args[0].(*ast.CompositeLit); ok && !hasKey(lit, "Runner") {
						t.Errorf("%s: app.New without Options.Runner builds over the real brew (AGENTS.md rule 1)", f.pos(call))
					}
				}
				return true
			})
		}
	}
}

func hasBuildTag(file *ast.File, tag string) bool {
	for _, cg := range file.Comments {
		if cg.Pos() > file.Package {
			break
		}
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:build") && strings.Contains(c.Text, tag) {
				return true
			}
		}
	}
	return false
}

func isAppNew(f goFile, call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == "New" && f.ast.Name.Name == "app"
	case *ast.SelectorExpr:
		id, ok := fun.X.(*ast.Ident)
		return ok && id.Name == "app" && fun.Sel.Name == "New"
	}
	return false
}

func hasKey(lit *ast.CompositeLit, key string) bool {
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
				return true
			}
		}
	}
	return false
}
