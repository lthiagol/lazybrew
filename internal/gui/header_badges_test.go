package gui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
)

// TestHeaderCountBadgesAgreeInTheirPlural: one formula or cask reads in the
// singular, none and two or more in the plural.
func TestHeaderCountBadgesAgreeInTheirPlural(t *testing.T) {
	cases := []struct {
		n               int
		formulae, casks string
	}{
		{0, "0 formulae", "0 casks"},
		{1, "1 formula", "1 cask"},
		{2, "2 formulae", "2 casks"},
	}
	for _, c := range cases {
		m := newTestModel()
		var formulae []brew.Formula
		var casks []brew.Cask
		for i := 0; i < c.n; i++ {
			formulae = append(formulae, brew.Formula{Name: fmt.Sprintf("f%d", i)})
			casks = append(casks, brew.Cask{Name: fmt.Sprintf("c%d", i)})
		}
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(formulae), Formulae: formulae}))
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: caskRowNames(casks), Casks: casks}))

		var badges []string
		for _, b := range m.headerBadges() {
			badges = append(badges, ansi.Strip(b))
		}
		if !slices.Contains(badges, c.formulae) || !slices.Contains(badges, c.casks) {
			t.Errorf("n=%d: badges %q, want %q and %q", c.n, badges, c.formulae, c.casks)
		}
	}
}
