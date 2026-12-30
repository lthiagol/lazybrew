package gui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// dashTarget is what a click on the dashboard, or Enter on a Status row, opens: a
// tab of Status, or a panel, on row when row >= 0. row is an index in the panel's
// list.
type dashTarget struct {
	panel PanelID
	tab   int
	row   int
}

// panelTarget opens panel id with its selection unchanged.
func panelTarget(id PanelID) dashTarget {
	return dashTarget{panel: id, row: -1}
}

// statusTarget opens tab of the Status panel.
func statusTarget(tab int) dashTarget {
	return dashTarget{panel: PanelStatus, tab: tab, row: -1}
}

// dashboardDrawn is whether renderContent draws the Status dashboard: its tab, with
// no operation over the pane, and counts to draw, saved or live. A read on its way
// or a failed one draws something else.
func (m Model) dashboardDrawn() bool {
	if m.activePanel != PanelStatus || m.activeTab != statusDashboardTab || m.opCovers() {
		return false
	}
	p := m.panels[PanelStatus]
	return p.saved() || p.loaded && p.err == nil
}

// dashboardTargetAt is what the dashboard cell at column x, content row y opens. x
// and y count from the content's top left, scrolling included, and width and height
// are the content's, as renderContent draws it. The saved counts' line opens nothing.
func (m Model) dashboardTargetAt(x, y, width, height int) (dashTarget, bool) {
	if m.panels[PanelStatus].saved() {
		if y == 0 {
			return dashTarget{}, false
		}
		y--
		height = max(0, height-1)
		m = m.cardsModel()
	}
	for _, pc := range m.placeCards(width, height) {
		if x >= pc.x && x < pc.x+pc.w && y >= pc.y && y < pc.y+pc.h {
			return pc.target(x, y), true
		}
	}
	return dashTarget{}, false
}

// packagesTargets is what a click on each line of the Packages card opens. The
// label at the line's start names its panel: Formulae, Casks or Outdated. A line
// with no label, a wrapped value or the gauge, belongs to the line above, and the
// first line, when it has no label, to Formulae.
func packagesTargets(lines []string) []dashTarget {
	targets := make([]dashTarget, len(lines))
	cur := panelTarget(PanelFormulae)
	for i, line := range lines {
		plain := ansi.Strip(line)
		switch {
		case strings.HasPrefix(plain, "Formulae:"):
			cur = panelTarget(PanelFormulae)
		case strings.HasPrefix(plain, "Casks:"):
			cur = panelTarget(PanelCasks)
		case strings.HasPrefix(plain, "Outdated:"):
			cur = panelTarget(PanelOutdated)
		}
		targets[i] = cur
	}
	return targets
}

// statusRowTarget is what Enter opens on the selected Status sidebar row. The row
// is told by its label, its first field, so a count that is not known and left out
// of the rows changes nothing. Homebrew and Prefix open the Config tab.
func (m Model) statusRowTarget() (dashTarget, bool) {
	p := m.panels[PanelStatus]
	if p.selected < 0 || p.selected >= len(p.items) {
		return dashTarget{}, false
	}
	fields := strings.Fields(p.items[p.selected])
	if len(fields) == 0 {
		return dashTarget{}, false
	}
	switch fields[0] {
	case "Homebrew", "Prefix":
		return statusTarget(statusConfigTab), true
	case "Formulae":
		return panelTarget(PanelFormulae), true
	case "Casks":
		return panelTarget(PanelCasks), true
	case "Outdated":
		return panelTarget(PanelOutdated), true
	case "Taps":
		return panelTarget(PanelTaps), true
	case "Services":
		return panelTarget(PanelServices), true
	}
	return dashTarget{}, false
}

// openTarget opens what t names, and starts no write: a tab of Status is selected,
// a panel is switched to and its row selected. The rows index the panel's full list,
// so a query that narrows it is cleared first.
func (m Model) openTarget(t dashTarget) (tea.Model, tea.Cmd) {
	if t.panel == PanelStatus {
		return m.selectTab(t.tab)
	}
	cmd := m.switchPanel(t.panel)
	if t.row >= 0 {
		p := m.panels[t.panel]
		if p.query != "" {
			p.setQuery("")
			m.syncVisibleRows()
		}
		p.selectIndex(t.row)
	}
	c := tea.Batch(cmd, m.moveTabContent())
	return m, c
}
