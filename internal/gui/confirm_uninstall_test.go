package gui

import (
	"context"
	"testing"

	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
)

// uninstallConfirm opens the uninstall confirm for the selected row of panel,
// runs the dependency check it queues (none for a cask) and returns the model
// with the dialog, with the brew calls made.
func uninstallConfirm(t *testing.T, panel PanelID, mutType mutationType) (*Model, [][]string) {
	t.Helper()
	calls := &[][]string{}
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		return []byte(""), nil
	}
	m := New(brew.NewClient(r), testConfig())
	m.switchPanel(panel)
	p := m.panels[panel]
	p.loaded = true
	p.selected = 0
	switch panel {
	case PanelCasks:
		p.casks = []brew.Cask{{Name: "firefox"}}
		p.items = []string{"firefox"}
	case PanelFormulae:
		p.formulae = []brew.Formula{{Name: "wget"}}
		p.items = []string{"wget"}
	}

	nm, cmd := m.confirmUninstall(mutType)
	m = asModel(nm)
	if cmd != nil {
		msg, ok := cmd().(DepCheckMsg)
		if !ok {
			t.Fatalf("the confirm queued %T, want a DepCheckMsg", msg)
		}
		m = updateModel(m, msg)
	}
	return m, *calls
}

// openUninstallOn opens the uninstall confirm for the formula name, as x does on
// the Formulae panel, and returns the model it opened the dialog on. The check
// it queues is not run, so the dialog stays pending.
func openUninstallOn(m *Model, name string) *Model {
	m.activePanel = PanelFormulae
	p := m.panels[PanelFormulae]
	p.items = []string{name}
	p.formulae = []brew.Formula{{Name: name}}
	p.selected = 0
	nm, _ := m.confirmUninstall(mutUninstall)
	return asModel(nm)
}

// A cask has no dependents for brew uses to report, so its uninstall confirm
// does not ask brew (Q4). A formula's still does.
func TestCaskUninstallConfirmRecordsNoUsesCall(t *testing.T) {
	m, calls := uninstallConfirm(t, PanelCasks, mutUninstall)
	for _, c := range calls {
		if len(c) > 0 && c[0] == "uses" {
			t.Errorf("cask uninstall confirm asked brew for dependents: %v", c)
		}
	}
	if got := confirmOf(t, m).Detail(); got != "removes firefox" {
		t.Errorf("cask detail = %q, want %q", got, "removes firefox")
	}
}

func TestFormulaUninstallConfirmStillAsksForDependents(t *testing.T) {
	_, calls := uninstallConfirm(t, PanelFormulae, mutUninstall)
	for _, c := range calls {
		if len(c) > 0 && c[0] == "uses" {
			return
		}
	}
	t.Errorf("formula uninstall confirm made no uses call: %v", calls)
}
