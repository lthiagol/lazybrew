package gui

import (
	"strings"
	"testing"

	"lazybrew/internal/brew"
)

// unfinishedIDs is the IDs of the batch's tasks, the running one first, then the
// queued ones in order.
func unfinishedIDs(m Model) string {
	var ids []string
	for _, t := range m.tasks.Unfinished() {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, " ")
}

// TestBatchFormulaAndCaskOfOneNameUpgradeOnlyTheChosenOne: a formula and a cask
// that share a name are two batch packages. Selecting one upgrades that one, of
// its kind.
func TestBatchFormulaAndCaskOfOneNameUpgradeOnlyTheChosenOne(t *testing.T) {
	cases := []struct {
		name   string
		key    batchKey
		writes string
	}{
		{"cask only", batchKey{name: "dup", cask: true}, "upgrade --cask dup"},
		{"formula only", batchKey{name: "dup"}, "upgrade dup"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &searchUninstallRunner{installed: map[string]bool{}}
			m := outdatedFormulaModel(r, brew.Formula{Name: "dup"})
			p := m.panels[PanelOutdated]
			p.casks = []brew.Cask{{Name: "dup"}}
			p.items = []string{"dup  1.0", "dup  2.0"}
			m.batch.selected[tc.key] = true

			nm, cmd := m.batchUpgrade()
			rm := nm.(Model)
			if ts, ok := firstTaskStarted(execCmds(cmd)); !ok || ts.ID != "batch-upgrade:1:dup" {
				t.Fatalf("batch task = %+v (started %v), want batch-upgrade:1:dup", ts, ok)
			}
			if rm.batchCount != 1 {
				t.Fatalf("batchCount = %d, want 1: only the chosen package is upgraded", rm.batchCount)
			}
			if comp, ok := rm.tasks.RunNext()().(TaskCompletedMsg); !ok || comp.Err != nil {
				t.Fatalf("expected a clean completion, got %+v", comp)
			}
			wantWrites(t, r, tc.writes)
		})
	}
}

// TestBatchUpgradeRunsSelectedInListOrder: tasks are enqueued in the Outdated
// list's order (formulae, then casks), whatever order the packages were selected
// in.
func TestBatchUpgradeRunsSelectedInListOrder(t *testing.T) {
	m := newTestModel()
	m = sendKey(m, "4")
	p := m.panels[PanelOutdated]
	p.items = []string{"charlie  1.0", "alpha  2.0", "bravo  3.0"}
	p.formulae = []brew.Formula{{Name: "charlie"}, {Name: "alpha"}}
	p.casks = []brew.Cask{{Name: "bravo"}}
	m.batch.selected[outdatedBatchKey(t, p, 2)] = true
	m.batch.selected[outdatedBatchKey(t, p, 1)] = true
	m.batch.selected[outdatedBatchKey(t, p, 0)] = true

	nm, cmd := m.batchUpgrade()
	rm := nm.(Model)
	execCmds(cmd)
	want := "batch-upgrade:1:charlie batch-upgrade:1:alpha batch-upgrade:1:bravo"
	if got := unfinishedIDs(rm); got != want {
		t.Fatalf("batch task order = %q, want %q", got, want)
	}
}

// TestBatchUpgradeTapFormulaByFullName: a tap formula is selected and upgraded by
// its full name, so brew does not resolve it to the core formula of the same name.
func TestBatchUpgradeTapFormulaByFullName(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFormulaModel(r, brew.Formula{Name: "jq", FullName: "acme/tools/jq"})
	m.batch.selected[outdatedBatchKey(t, m.panels[PanelOutdated], 0)] = true

	nm, cmd := m.batchUpgrade()
	rm := nm.(Model)
	if ts, ok := firstTaskStarted(execCmds(cmd)); !ok || ts.ID != "batch-upgrade:1:acme/tools/jq" {
		t.Fatalf("batch task = %+v (started %v), want batch-upgrade:1:acme/tools/jq", ts, ok)
	}
	if comp, ok := rm.tasks.RunNext()().(TaskCompletedMsg); !ok || comp.Err != nil {
		t.Fatalf("expected a clean completion, got %+v", comp)
	}
	wantWrites(t, r, "upgrade acme/tools/jq")
}

// TestSelectAllOutdatedTogglesEveryRow: a adds every shown package when not all
// are selected, and clears them when all are.
func TestSelectAllOutdatedTogglesEveryRow(t *testing.T) {
	m := newTestModel()
	m = sendKey(m, "4")
	p := m.panels[PanelOutdated]
	p.items = []string{"foo  1.0", "bar  2.0"}
	p.formulae = []brew.Formula{{Name: "foo"}, {Name: "bar"}}
	m.batch.selected[outdatedBatchKey(t, p, 0)] = true

	m = sendKey(m, "a")
	if len(m.batch.selected) != 2 || !m.batch.selected[batchKey{name: "foo"}] || !m.batch.selected[batchKey{name: "bar"}] {
		t.Fatalf("a with one row selected must select every row, got %v", m.batch.selected)
	}
	m = sendKey(m, "a")
	if len(m.batch.selected) != 0 {
		t.Fatalf("a with every row selected must deselect them, got %v", m.batch.selected)
	}
}

// TestBatchUpgradeKeepsSelectionAcrossRowReorder: the selection names packages,
// not rows, so a reorder of the panel after selecting still upgrades the
// selected package and no other.
func TestBatchUpgradeKeepsSelectionAcrossRowReorder(t *testing.T) {
	r := &searchUninstallRunner{installed: map[string]bool{}}
	m := outdatedFormulaModel(r, brew.Formula{Name: "foo"})
	p := m.panels[PanelOutdated]
	p.formulae = []brew.Formula{{Name: "foo"}, {Name: "bar"}}
	p.items = []string{"foo  1.0", "bar  2.0"}
	m.batch.selected[outdatedBatchKey(t, p, 1)] = true

	p.formulae = []brew.Formula{{Name: "bar"}, {Name: "foo"}}
	p.items = []string{"bar  2.0", "foo  1.0"}

	nm, cmd := m.batchUpgrade()
	rm := nm.(Model)
	execCmds(cmd)
	if got := unfinishedIDs(rm); got != "batch-upgrade:1:bar" {
		t.Fatalf("batch task = %q, want batch-upgrade:1:bar", got)
	}
}
