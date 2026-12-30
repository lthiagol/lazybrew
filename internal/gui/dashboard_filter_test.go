package gui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
)

// TestDashboardCardsIgnoreAFilter: a filter on Outdated, Services or Taps changes
// no cell of the dashboard.
func TestDashboardCardsIgnoreAFilter(t *testing.T) {
	m := landedDashboard(t, 160, 45, 12)
	want := ansi.Strip(m.renderDashboard(100, 40))
	for id, query := range map[PanelID]string{PanelOutdated: "pkg03", PanelServices: "mysql", PanelTaps: "acme"} {
		m.panels[id].setQuery(query)
	}
	if n := len(m.panels[PanelServices].services); n != 1 {
		t.Fatalf("the filter left %d services, want 1", n)
	}
	if got := ansi.Strip(m.renderDashboard(100, 40)); got != want {
		t.Errorf("the dashboard changed under a filter:\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(want, "pkg05") || !strings.Contains(want, "redis") {
		t.Fatalf("the dashboard lists no rows:\n%s", want)
	}
}

// TestInstalledListUnknownAfterAFailedReadUnderAFilter: a query on a panel whose
// first read failed does not turn "unknown" into "nothing installed".
func TestInstalledListUnknownAfterAFailedReadUnderAFilter(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Err: errors.New("no brew")}))
	m.panels[PanelFormulae].setQuery("x")
	if list := m.installedList(depFormula); list != nil {
		t.Errorf("installed list = %v, want unknown (nil)", list)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"go"}, Formulae: []brew.Formula{{Name: "go"}}}))
	if len(m.installedList(depFormula)) != 1 {
		t.Error("the installed list did not land")
	}
}
