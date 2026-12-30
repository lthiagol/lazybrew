package gui

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
)

var moreRow = regexp.MustCompile(`^│ … \d+ more`)

// cellText is n cells of the screen's row from column x.
func cellText(m *Model, x, row, n int) string {
	lines := strings.Split(plainView(m), "\n")
	if row >= len(lines) {
		return ""
	}
	return ansi.Cut(lines[row], x, x+n)
}

// TestDashboardSavedLinesOpenTheirOwnPanels: under the saved counts' line each
// Packages line still opens its own panel, not its neighbour's.
func TestDashboardSavedLinesOpenTheirOwnPanels(t *testing.T) {
	for text, want := range map[string]PanelID{"Formulae:": PanelFormulae, "Casks:": PanelCasks, "Outdated:": PanelOutdated} {
		m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
		m.cfg.GUI.Mouse = true
		if got := clickMain(t, m, text); got.activePanel != want {
			t.Errorf("a click on %q opened panel %v, want %v", text, got.activePanel, want)
		}
	}
}

// TestDashboardSideBordersKeepTheSelection: the side borders of a card beside a
// list row are the card's, not the row's.
func TestDashboardSideBordersKeepTheSelection(t *testing.T) {
	m := dashOpenModel(t, 160, 45, 12)
	_, y := mainCell(t, m, "pkg03")
	left, _ := mainCell(t, m, "╭─ Outdated ─")
	right := m.width - 3 // the pane's border and its padding are right of the card's border
	for _, x := range []int{left, right} {
		m := dashOpenModel(t, 160, 45, 12)
		m.panels[PanelOutdated].selectIndex(1)
		got := updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if got.activePanel != PanelOutdated || got.panels[PanelOutdated].selected != 1 {
			t.Errorf("a click on the border at column %d opened panel %v on row %d, want Outdated still on row 1", x, got.activePanel, got.panels[PanelOutdated].selected)
		}
	}
}

// TestDashboardClickLoadsAPanelNeverRead: a click on a card whose panel was never
// read opens it and runs its read.
func TestDashboardClickLoadsAPanelNeverRead(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 160, Height: 45})
	m.cfg.GUI.Mouse = true
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Summary: dashboardSummary(), Items: statusRows(dashboardSummary())}))
	x, y := mainCell(t, m, "─ Services ─")
	next, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	got := next.(Model)
	if got.activePanel != PanelServices || !got.panels[PanelServices].loading {
		t.Fatalf("the click opened panel %v, loading %v; want Services loading", got.activePanel, got.panels[PanelServices].loading)
	}
	read := false
	for _, msg := range drainCmds(cmd) {
		if d, ok := msg.(DataLoadedMsg); ok && d.PanelID == PanelServices {
			read = true
		}
	}
	if !read {
		t.Error("the click did not read the Services panel")
	}
}

// TestDashboardClickOutsideThePaneOpensNothing: at 80x24 the dashboard is taller than
// its pane; the pane's bottom border and the Log box are not the rows below the cut.
func TestDashboardClickOutsideThePaneOpensNothing(t *testing.T) {
	m := dashOpenModel(t, 80, 24, 40)
	l := m.screenLayout()
	for y := headerRows + l.mainH - 1; y < headerRows+l.bodyH; y++ {
		got := updateModel(dashOpenModel(t, 80, 24, 40), tea.MouseClickMsg{X: l.sideW + 10, Y: y, Button: tea.MouseLeft})
		if got.activePanel != PanelStatus || got.activeTab != statusDashboardTab {
			t.Errorf("a click on row %d, below the pane, opened panel %v tab %d", y, got.activePanel, got.activeTab)
		}
	}
}

// TestDashboardClickWithAScrollPastTheEnd: a stored scroll offset past the last row
// draws the end of the dashboard, and a click opens what is drawn there.
func TestDashboardClickWithAScrollPastTheEnd(t *testing.T) {
	m := dashOpenModel(t, 80, 24, 3)
	m.contentScroll[m.contentKey()] = m.contentLast() + 50
	if got := clickMain(t, m, "homebrew/core"); got.activePanel != PanelTaps || got.panels[PanelTaps].selectedName() != "homebrew/core" {
		t.Errorf("the click opened panel %v on %q, want Taps on homebrew/core", got.activePanel, got.panels[got.activePanel].selectedName())
	}
}

// TestDashboardSavedLayoutOpensWhatIsDrawn: the saved counts' line takes a row, and
// the cards are laid out from the saved counts, for a click as for the drawing.
func TestDashboardSavedLayoutOpensWhatIsDrawn(t *testing.T) {
	saved := func(w, h int) *Model {
		m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), w, h)
		m.cfg.GUI.Mouse = true
		return m
	}
	m := saved(120, 30)
	var items []string
	var services []brew.Service
	for i := range 10 {
		name := "svc" + string(rune('0'+i))
		items, services = append(items, name), append(services, brew.Service{Name: name, Status: brew.ServiceStarted})
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Items: items, Services: services}))
	var names []string
	for _, f := range outdatedFormulae(20) {
		names = append(names, f.Name)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: names, Formulae: outdatedFormulae(20)}))
	m.panels[PanelServices].selectIndex(9)
	left, _ := mainCell(t, m, "╭─ Services ─")
	x, y := -1, -1
	for row := range m.height {
		if text := cellText(m, left, row, 30); len(text) > 0 && moreRow.MatchString(text) {
			x, y = left+3, row
		}
	}
	if y < 0 {
		t.Fatalf("the Services card is not cut:\n%s", plainView(m))
	}
	got := updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if got.activePanel != PanelServices || got.panels[PanelServices].selected != 9 {
		t.Errorf("the more row opened panel %v on row %d, want Services still on row 9", got.activePanel, got.panels[PanelServices].selected)
	}

	m = saved(80, 24)
	if _, _, ok := mainCellOK(m, "╌"); !ok {
		m = scrollMain(m, 1)
	}
	if got := clickMain(t, m, "╌"); got.activePanel != PanelOutdated {
		t.Errorf("the gauge of the saved counts opened panel %v, want Outdated", got.activePanel)
	}
}

// TestDashboardLoadErrorOpensNothing: a failed Status read draws its error, not the
// cards, so a click there opens nothing.
func TestDashboardLoadErrorOpensNothing(t *testing.T) {
	m := dashOpenModel(t, 160, 45, 3)
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, Err: errors.New("brew is broken")}))
	if got := clickMain(t, m, "brew is broken"); got.activePanel != PanelStatus || got.activeTab != statusDashboardTab {
		t.Errorf("a click on the load error opened panel %v tab %d", got.activePanel, got.activeTab)
	}
}

// TestDashboardRowClearsTheFilterOfItsPanel: the cards list every row, so a click on
// one that a filter hides in its panel lifts the filter and lands on it.
func TestDashboardRowClearsTheFilterOfItsPanel(t *testing.T) {
	for id, c := range map[PanelID]struct{ query, row string }{
		PanelOutdated: {"pkg01", "pkg03"}, PanelServices: {"redis", "mysql"}, PanelTaps: {"acme", "homebrew/core"},
	} {
		m := dashOpenModel(t, 160, 45, 12)
		m.panels[id].setQuery(c.query)
		got := clickMain(t, m, c.row)
		if p := got.panels[id]; got.activePanel != id || p.query != "" || p.selectedName() != c.row {
			t.Errorf("a click on %q opened panel %v on %q with query %q", c.row, got.activePanel, p.selectedName(), p.query)
		}
	}
}
