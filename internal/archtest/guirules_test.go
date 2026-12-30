package archtest

import (
	"go/ast"
	"testing"
)

// docs/agents/gui.md rule 1 (DESIGN D19-2): no program.Send in production code.
func TestNoProgramSend(t *testing.T) {
	for _, f := range parseTree(t, "internal") {
		if f.isTest() {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Send" {
				t.Errorf("%s: .Send( call; return a tea.Cmd that yields a message (gui.md rule 1)", f.pos(call))
			}
			return true
		})
	}
}

// docs/agents/gui.md rule 6: Update returns the Model by value, and Go does not
// order the read of m against a call in the same return statement. Hoist the
// call: `cmd := m.f(); return m, cmd`.
func TestNoReturnReceiverWithItsOwnCall(t *testing.T) {
	for _, f := range parseTree(t, "internal/gui") {
		if f.isTest() {
			continue
		}
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			recv, _ := recvName(fn)
			if recv == "" || recv == "_" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return false // a closure's return is not the method's
				}
				ret, ok := n.(*ast.ReturnStmt)
				if !ok || len(ret.Results) < 2 {
					return true
				}
				returnsRecv := false
				for _, r := range ret.Results {
					if star, ok := r.(*ast.StarExpr); ok {
						r = star.X
					}
					if id, ok := r.(*ast.Ident); ok && id.Name == recv {
						returnsRecv = true
					}
				}
				if !returnsRecv {
					return true
				}
				for _, r := range ret.Results {
					call, ok := r.(*ast.CallExpr)
					if !ok {
						continue
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == recv {
							t.Errorf("%s: `return %s, %s.%s(...)`; hoist the call before the return (gui.md rule 6)",
								f.pos(ret), recv, recv, sel.Sel.Name)
						}
					}
				}
				return true
			})
		}
	}
}

// docs/agents/gui.md rule 3: no raw goroutines in handlers. A Model method may
// start a goroutine only inside a closure it returns (a tea.Cmd or a task's Run).
func TestNoGoStatementInModelMethods(t *testing.T) {
	for _, f := range parseTree(t, "internal/gui") {
		if f.isTest() {
			continue
		}
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, typ := recvName(fn); typ != "Model" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return false
				}
				if g, ok := n.(*ast.GoStmt); ok {
					t.Errorf("%s: go statement in Model.%s; return a tea.Cmd or use a streamTask (gui.md rule 3)",
						f.pos(g), fn.Name.Name)
				}
				return true
			})
		}
	}
}

// docs/agents/gui.md rule 2: a brew write is a task started with m.enqueue or
// m.tryEnqueue (task_build.go), not m.tasks.Enqueue. The batch upgrade enqueues
// many tasks and starts only the first, so it calls the manager itself.
var enqueueAllowed = map[string]bool{
	"internal/gui/task_build.go":     true, // enqueue / tryEnqueue
	"internal/gui/tasks_packages.go": true, // batch upgrade
}

func TestTasksEnqueueOnlyInHelpers(t *testing.T) {
	for _, f := range parseTree(t, "internal/gui") {
		if f.isTest() || enqueueAllowed[f.rel] {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Enqueue" {
				return true
			}
			if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "tasks" {
				t.Errorf("%s: m.tasks.Enqueue; start the task with m.enqueue(t) (gui.md rule 2)", f.pos(call))
			}
			return true
		})
	}
}
