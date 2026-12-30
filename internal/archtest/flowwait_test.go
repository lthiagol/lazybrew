package archtest

import (
	"go/ast"
	"testing"
)

// docs/agents/testing.md: every flow wait runs up to flowWaitCeiling (10 s) and
// returns as soon as its text shows. A shorter hand-rolled WithDuration flakes
// under the race detector and load (LB-37).
func TestFlowWaitsUseTheCeiling(t *testing.T) {
	for _, f := range parseTree(t, "internal/gui/flows") {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "WithDuration" || len(call.Args) != 1 {
				return true
			}
			if id, ok := call.Args[0].(*ast.Ident); ok && id.Name == "flowWaitCeiling" {
				return true
			}
			t.Errorf("%s: teatest.WithDuration not flowWaitCeiling; use waitForScreen or flowWaitCeiling (testing.md)", f.pos(call))
			return true
		})
	}
}
