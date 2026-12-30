package gui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/gui/modal"
)

// dashOpenModel is the landed dashboard at w by h with mouse on: n outdated
// formulae, and the Status dashboard shown.
func dashOpenModel(t *testing.T, w, h, n int) *Model {
	t.Helper()
	m := landedDashboard(t, w, h, n)
	// Outdated's rows are its Items, as a real read sets them: a cursor moves over
	// Items only.
	var names []string
	for _, f := range outdatedFormulae(n) {
		names = append(names, f.Name)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: names, Formulae: outdatedFormulae(n)}))
	m.cfg.GUI.Mouse = true
	if m.activePanel != PanelStatus || m.activeTab != statusDashboardTab {
		t.Fatalf("the landed dashboard is not shown: panel %v tab %d", m.activePanel, m.activeTab)
	}
	return m
}

// mainCellOK finds text in the main pane of the screen, as the frame draws it: the
// column of its first cell and its row. The sidebar's copy of a text is not found.
func mainCellOK(m *Model, text string) (x, y int, ok bool) {
	return cellIn(plainView(m), sidebarWidth(m.cfg, m.width), text)
}

// cellIn is mainCellOK on a screen already drawn, whose sidebar is sw cells wide.
func cellIn(screen string, sw int, text string) (x, y int, ok bool) {
	for row, line := range strings.Split(screen, "\n") {
		for at := 0; at < len(line); {
			i := strings.Index(line[at:], text)
			if i < 0 {
				break
			}
			if col := ansi.StringWidth(line[:at+i]); col >= sw {
				return col, row, true
			}
			at += i + len(text)
		}
	}
	return 0, 0, false
}

// mainCell is mainCellOK, failing the test when the text is not on the screen.
func mainCell(t *testing.T, m *Model, text string) (int, int) {
	t.Helper()
	x, y, ok := mainCellOK(m, text)
	if !ok {
		t.Fatalf("%q is not in the main pane:\n%s", text, plainView(m))
	}
	return x, y
}

// clickMain is a left click on the first cell of text in the main pane.
func clickMain(t *testing.T, m *Model, text string) *Model {
	t.Helper()
	x, y := mainCell(t, m, text)
	return updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// scrollMain scrolls the main content down by notches wheel notches, three rows each.
// toEnd is the notches that scroll the main content to its end.
const toEnd = -1

func scrollMain(m *Model, notches int) *Model {
	if notches == toEnd {
		return sendSpecial(m, tea.KeyEnd)
	}
	sw := sidebarWidth(m.cfg, m.width)
	for i := 0; i < notches; i++ {
		m = updateModel(m, tea.MouseWheelMsg{X: sw + 2, Y: 5, Button: tea.MouseWheelDown})
	}
	return m
}

// TestDashboardRowOpensItsPanelOnThatRow: a click on any visible row of Outdated,
// Services or Taps opens its panel with that row selected, at each size and scroll.
// Services is drawn in its failed-first order, so its rows test the panel index.
func TestDashboardRowOpensItsPanelOnThatRow(t *testing.T) {
	type row struct {
		name  string
		panel PanelID
	}
	var rows []row
	for i := 0; i < 40; i++ {
		rows = append(rows, row{fmt.Sprintf("pkg%02d", i), PanelOutdated})
	}
	rows = append(rows,
		row{"redis", PanelServices}, row{"nginx", PanelServices}, row{"mysql", PanelServices},
		row{"acme/tools", PanelTaps}, row{"homebrew/core", PanelTaps}, row{"homebrew/cask", PanelTaps})
	for _, size := range []struct{ w, h int }{{160, 45}, {120, 30}, {80, 24}} {
		for _, notches := range []int{0, 1, 2, 3, toEnd} {
			visible := 0
			drawn := scrollMain(dashOpenModel(t, size.w, size.h, 40), notches)
			screen := plainView(drawn)
			for _, r := range rows {
				x, y, ok := cellIn(screen, sidebarWidth(drawn.cfg, drawn.width), r.name)
				if !ok {
					continue
				}
				// A click changes the panels, so each row gets its own model.
				m := scrollMain(dashOpenModel(t, size.w, size.h, 40), notches)
				visible++
				got := updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if got.activePanel != r.panel || got.panels[r.panel].selectedName() != r.name {
					t.Errorf("%dx%d after %d notches: a click on %q opened panel %v on %q, want %v on it",
						size.w, size.h, notches, r.name, got.activePanel, got.panels[r.panel].selectedName(), r.panel)
				}
				if n := len(got.tasks.Unfinished()); n != 0 {
					t.Errorf("a click on %q enqueued %d tasks", r.name, n)
				}
				if r.panel == PanelTaps && len(got.tabs) != len(panelTabs[PanelTaps]) {
					t.Errorf("%dx%d: a click on tap %q left the tab bar at %d tabs, want %d",
						size.w, size.h, r.name, len(got.tabs), len(panelTabs[PanelTaps]))
				}
			}
			if visible == 0 {
				t.Errorf("%dx%d after %d notches: no list row is on the screen", size.w, size.h, notches)
			}
		}
	}
}

// TestDashboardCardPartsOpenTheirPanels: the border of a card, the Packages lines
// and gauge, and a "… N more" row open the panel the card is about, and a card
// border or a line that names no row leaves the panel's selection where it was.
func TestDashboardCardPartsOpenTheirPanels(t *testing.T) {
	cases := []struct {
		name, text string
		panel      PanelID
		tab        int
	}{
		{"Homebrew border", "─ Homebrew ─", PanelStatus, statusConfigTab},
		{"Health border", "─ Health ─", PanelStatus, statusDoctorTab},
		{"Packages border", "─ Packages ─", PanelFormulae, 0},
		{"Packages Formulae line", "Formulae:", PanelFormulae, 0},
		{"Packages Casks line", "Casks:", PanelCasks, 0},
		{"Packages Outdated line", "Outdated:", PanelOutdated, 0},
		{"Packages gauge", "╌", PanelOutdated, 0},
		{"Outdated border", "─ Outdated ─", PanelOutdated, 0},
		{"Services border", "─ Services ─", PanelServices, 0},
		{"Taps border", "─ Taps ─", PanelTaps, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := dashOpenModel(t, 160, 45, 40)
			// A doctor run that answered: Health must open its tab without a run.
			m.doctorLast = &doctorRun{}
			m.panels[PanelOutdated].selectIndex(2)
			before := m.panels[c.panel].selected
			got := clickMain(t, m, c.text)
			if got.activePanel != c.panel {
				t.Fatalf("a click on %q opened panel %v, want %v", c.text, got.activePanel, c.panel)
			}
			if c.panel == PanelStatus {
				if got.activeTab != c.tab {
					t.Errorf("a click on %q opened tab %d, want %d", c.text, got.activeTab, c.tab)
				}
				return
			}
			if got.panels[c.panel].selected != before {
				t.Errorf("a click on %q moved the selection of %v from %d to %d", c.text, c.panel, before, got.panels[c.panel].selected)
			}
		})
	}
}

// TestDashboardEmptyListTextOpensItsPanel: the text a list card shows when it has no
// rows, here "No services", is the card's, so a click on it opens the panel.
func TestDashboardEmptyListTextOpensItsPanel(t *testing.T) {
	m := dashOpenModel(t, 160, 45, 3)
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices}))
	got := clickMain(t, m, "No services")
	if got.activePanel != PanelServices {
		t.Errorf("a click on the empty Services list opened panel %v, want Services", got.activePanel)
	}
}

// TestDashboardMoreRowOpensOutdatedUnchanged: at 80 columns a "… N more" row is the
// card's, and opens Outdated with its selection kept.
func TestDashboardMoreRowOpensOutdatedUnchanged(t *testing.T) {
	m := scrollMain(dashOpenModel(t, 80, 24, 40), toEnd)
	m.panels[PanelOutdated].selectIndex(2)
	got := clickMain(t, m, "more")
	if got.activePanel != PanelOutdated || got.panels[PanelOutdated].selected != 2 {
		t.Errorf("a click on the more row opened panel %v on row %d, want Outdated on row 2",
			got.activePanel, got.panels[PanelOutdated].selected)
	}
}

// TestDashboardHealthOpensDoctorWithoutARun: a click on Health with a doctor run
// that answered opens the Doctor tab and starts no run.
func TestDashboardHealthOpensDoctorWithoutARun(t *testing.T) {
	m := dashOpenModel(t, 160, 45, 3)
	// The run the fixture starts has answered: no run is pending.
	run := &doctorRun{}
	m.doctorLast, m.doctorPending = run, false
	got := clickMain(t, m, "─ Health ─")
	if got.activeTab != statusDoctorTab || got.activePanel != PanelStatus {
		t.Fatalf("a click on Health showed panel %v tab %d, want the Doctor tab", got.activePanel, got.activeTab)
	}
	if got.doctorPending || got.doctorLast != run {
		t.Errorf("a click on Health ran doctor: pending %v, last run kept %v", got.doctorPending, got.doctorLast == run)
	}
	if n := len(got.tasks.Unfinished()); n != 0 {
		t.Errorf("a click on Health enqueued %d tasks", n)
	}
}

// TestDashboardSavedCountsKeepTheirRows: with saved counts on screen the rows still
// open their panels, and the saved line opens nothing.
func TestDashboardSavedCountsKeepTheirRows(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m.cfg.GUI.Mouse = true
	if !m.panels[PanelStatus].saved() {
		t.Fatal("the dashboard does not show saved counts")
	}
	// The saved line says the read is under way while it runs, so it is found by
	// its first word.
	got := clickMain(t, m, "Updating")
	if got.activePanel != PanelStatus || got.activeTab != statusDashboardTab || got.panels[PanelOutdated].selected != 0 {
		t.Errorf("a click on the saved line changed the screen: panel %v tab %d", got.activePanel, got.activeTab)
	}
	got = clickMain(t, m, "wget")
	if got.activePanel != PanelOutdated || got.panels[PanelOutdated].selectedName() != "wget" {
		t.Errorf("a click on a saved row opened panel %v on %q, want Outdated on wget",
			got.activePanel, got.panels[PanelOutdated].selectedName())
	}
}

// TestDashboardClickOpensNothingWhenItCannot: help open, a modal, an operation over
// the pane, gui.mouse off, and another Status tab each leave a click on a row with
// no change, and enqueue nothing.
func TestDashboardClickOpensNothingWhenItCannot(t *testing.T) {
	cases := []struct {
		name  string
		apply func(m *Model)
	}{
		{"help open", func(m *Model) { m.showHelp = true }},
		{"modal open", func(m *Model) {
			m.activeModal = modal.NewConfirmModal(modal.ActionDanger, "Uninstall bash", "Remove bash?")
		}},
		{"operation over the pane", func(m *Model) {
			m.opState = &Operation{Title: "install foo", Status: opRunning}
		}},
		{"gui.mouse off", func(m *Model) { m.cfg.GUI.Mouse = false }},
		{"another Status tab", func(m *Model) { m.activeTab = statusConfigTab }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := dashOpenModel(t, 160, 45, 40)
			x, y := mainCell(t, m, "pkg03")
			c.apply(m)
			got := updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if got.activePanel != PanelStatus || got.activeTab != m.activeTab || got.panels[PanelOutdated].selected != 0 {
				t.Errorf("a click changed the screen: panel %v tab %d outdated row %d", got.activePanel, got.activeTab, got.panels[PanelOutdated].selected)
			}
			if n := len(got.tasks.Unfinished()); n != 0 {
				t.Errorf("a click enqueued %d tasks", n)
			}
		})
	}
}

// TestStatusEnterOpensTheSelectedRow: Enter on each Status sidebar row opens what
// the row counts, found by its label. Taps' count is not known here, so its row is
// left out, and every other row still opens.
func TestStatusEnterOpensTheSelectedRow(t *testing.T) {
	want := map[string]dashTarget{
		"Homebrew": statusTarget(statusConfigTab),
		"Prefix":   statusTarget(statusConfigTab),
		"Formulae": panelTarget(PanelFormulae),
		"Casks":    panelTarget(PanelCasks),
		"Outdated": panelTarget(PanelOutdated),
		"Services": panelTarget(PanelServices),
		"Taps":     panelTarget(PanelTaps),
	}
	withoutTaps := func() *Model {
		m := dashOpenModel(t, 120, 40, 3)
		// A failed Taps read forgets its count, and the rows are drawn without it.
		m.status.forgetPanel(PanelTaps)
		m.panels[PanelStatus].items = statusRows(m.status)
		return m
	}
	rows := withoutTaps().panels[PanelStatus].items
	if len(rows) != len(want)-1 {
		t.Fatalf("the Status rows are %q, want the %d rows with a count known", rows, len(want)-1)
	}
	for i, row := range rows {
		label := strings.Fields(row)[0]
		target, ok := want[label]
		if !ok {
			t.Fatalf("the Status row %q has no target", label)
		}
		m := withoutTaps()
		m.panels[PanelStatus].selectIndex(i)
		got := sendSpecial(m, tea.KeyEnter)
		if got.activePanel != target.panel || (target.panel == PanelStatus && got.activeTab != target.tab) {
			t.Errorf("Enter on %q showed panel %v tab %d, want panel %v tab %d", label, got.activePanel, got.activeTab, target.panel, target.tab)
		}
		if n := len(got.tasks.Unfinished()); n != 0 {
			t.Errorf("Enter on %q enqueued %d tasks", label, n)
		}
	}
}

// TestStatusEnterOpensNothingWhenItCannot: Enter does nothing with help open or an
// operation over the pane, and a Status tab that is not the dashboard still opens
// the row.
func TestStatusEnterOpensNothingWhenItCannot(t *testing.T) {
	m := dashOpenModel(t, 120, 40, 3)
	m.panels[PanelStatus].selectIndex(0) // Homebrew: the Config tab
	m.showHelp = true
	got := sendSpecial(m, tea.KeyEnter)
	if got.activeTab != statusDashboardTab {
		t.Errorf("Enter with help open showed tab %d, want the dashboard", got.activeTab)
	}

	m = dashOpenModel(t, 120, 40, 3)
	m.panels[PanelStatus].selectIndex(0)
	m.opState = &Operation{Title: "install foo", Status: opRunning}
	got = sendSpecial(m, tea.KeyEnter)
	if got.activeTab != statusDashboardTab {
		t.Errorf("Enter with an operation over the pane showed tab %d, want the dashboard", got.activeTab)
	}

	m = dashOpenModel(t, 120, 40, 3)
	m.activeTab = statusVulnsTab
	m.panels[PanelStatus].selectIndex(2) // Formulae
	got = sendSpecial(m, tea.KeyEnter)
	if got.activePanel != PanelFormulae {
		t.Errorf("Enter on another Status tab showed panel %v, want Formulae", got.activePanel)
	}
}
