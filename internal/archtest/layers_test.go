package archtest

import (
	"strconv"
	"strings"
	"testing"
)

// DESIGN.md "Layer rules" and the Charm v2 stack (gui.md), as import checks.
// Each rule: files under dir may not import a path with one of the prefixes.
var layerRules = []struct {
	dir    string
	banned []string
	why    string
}{
	{"internal/brew", []string{module + "/internal/gui", module + "/internal/config", module + "/internal/app", module + "/internal/logtail", module + "/internal/snapshot"},
		"internal/brew depends on nothing internal"},
	{"internal/config", []string{module + "/internal/"}, "internal/config depends on nothing internal"},
	{"internal/logtail", []string{module + "/internal/"}, "internal/logtail depends on nothing internal"},
	{"internal/snapshot", []string{module + "/internal/gui", module + "/internal/config", module + "/internal/app", module + "/internal/logtail", module + "/cmd"},
		"internal/snapshot depends on nothing internal but brew"},
	{"internal/gui", []string{module + "/internal/app", module + "/cmd"}, "gui never imports app or cmd"},
	{"cmd", []string{module + "/internal/gui"}, "cmd reaches the GUI only through internal/app"},
}

// Charm v1 module paths; the v2 stack lives at charm.land/*.
var charmV1 = []string{
	"github.com/charmbracelet/bubbletea",
	"github.com/charmbracelet/lipgloss",
	"github.com/charmbracelet/bubbles",
}

func TestImportLayers(t *testing.T) {
	for _, rule := range layerRules {
		for _, f := range parseTree(t, rule.dir) {
			if f.isTest() {
				continue
			}
			for _, imp := range f.ast.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				for _, b := range rule.banned {
					if strings.HasPrefix(path, b) {
						t.Errorf("%s: imports %s (%s)", f.pos(imp), path, rule.why)
					}
				}
			}
		}
	}
}

func TestCharmV2Only(t *testing.T) {
	for _, dir := range []string{"internal", "cmd"} {
		for _, f := range parseTree(t, dir) {
			for _, imp := range f.ast.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				for _, v1 := range charmV1 {
					if path == v1 || strings.HasPrefix(path, v1+"/") {
						t.Errorf("%s: imports %s; use charm.land/%s/v2", f.pos(imp), path, strings.TrimPrefix(v1, "github.com/charmbracelet/"))
					}
				}
			}
		}
	}
}
