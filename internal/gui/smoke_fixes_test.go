package gui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
)

// smokeBox is the rows of the sidebar box whose title has name in it.
func smokeBox(m *Model, name string) string {
	var box []string
	for _, line := range strings.Split(ansi.Strip(m.renderSidebar()), "\n") {
		if strings.HasPrefix(line, "╭") {
			box = nil
		}
		box = append(box, line)
		if strings.HasPrefix(line, "╰") && strings.Contains(box[0], name) {
			return strings.Join(box, "\n")
		}
	}
	return ""
}

// landOutdated lands n outdated formulae the way a read does.
func landOutdated(m *Model, n int) *Model {
	var items []string
	for _, f := range outdatedFormulae(n) {
		items = append(items, f.Name)
	}
	return updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelOutdated, Items: items, Formulae: outdatedFormulae(n)}))
}

// TestListFillsItsBoxAfterItGrows: a short screen scrolls a two-row list to its
// cursor; a taller one, and a list that got shorter, show the rows above again.
func TestListFillsItsBoxAfterItGrows(t *testing.T) {
	m := landOutdated(updateModel(newTestModel(), tea.WindowSizeMsg{Width: 120, Height: 45}), 2)
	m.panels[PanelOutdated].selectIndex(1)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	if box := smokeBox(m, "Outdated"); strings.Contains(box, "pkg00") || !strings.Contains(box, "pkg01") {
		t.Fatalf("one row should show the cursor's:\n%s", box)
	}
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 45})
	if box := smokeBox(m, "Outdated"); !strings.Contains(box, "pkg00") || !strings.Contains(box, "pkg01") {
		t.Errorf("the box has room for both rows:\n%s", box)
	}

	p := &panelData{items: make([]string, 9), visibleRows: 3, selected: 8, offset: 6}
	p.items = p.items[:4]
	p.normalize()
	if p.offset != 1 || p.selected != 3 {
		t.Errorf("a list cut to 4 rows in a box of 3 has offset %d and cursor %d, want 1 and 3", p.offset, p.selected)
	}
}

// TestGrownListShowsRowsAbove: the first rows of a long list come back when its box
// grows, and the cursor stays in the window at every height.
func TestGrownListShowsRowsAbove(t *testing.T) {
	m := landOutdated(updateModel(newTestModel(), tea.WindowSizeMsg{Width: 120, Height: 24}), 60)
	p := m.panels[PanelOutdated]
	p.selectIndex(1)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 45})
	if box := smokeBox(m, "Outdated"); !strings.Contains(box, "pkg00") {
		t.Errorf("the first row is hidden with room to show it:\n%s", box)
	}
	for _, sel := range []int{0, 1, 30, 59} {
		p.selectIndex(sel)
		for _, h := range []int{24, 60, 33, 45, 24, 50} {
			m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: h})
			if box := smokeBox(m, "Outdated"); !strings.Contains(box, fmt.Sprintf("pkg%02d", sel)) {
				t.Errorf("height %d: the cursor's row %d is out of the window:\n%s", h, sel, box)
			}
		}
	}
}

// TestReloadKeepsTheMainPane: a panel read again keeps its content; one never read
// says it is updating.
func TestReloadKeepsTheMainPane(t *testing.T) {
	m := landOutdated(landedDashboard(t, 120, 40, 0), 2)
	for _, c := range []struct {
		id   PanelID
		want string
	}{{PanelStatus, "─ Health ─"}, {PanelOutdated, "pkg00"}} {
		m.activePanel, m.panels[c.id].loading = c.id, true
		if got := ansi.Strip(m.renderContent(76, 30)); !strings.Contains(got, c.want) {
			t.Errorf("panel %d read again lost its content:\n%s", c.id, got)
		}
	}
	m.panels[PanelOutdated].loaded = false
	if got := ansi.Strip(m.renderContent(76, 30)); !strings.Contains(got, "Updating") || strings.Contains(got, "pkg00") {
		t.Errorf("a panel never read should say it is updating:\n%s", got)
	}
}

// TestBrewUpdateLeavesThePanels: while brew update runs the panels stay, the header
// says how to stop it, and Esc clears a filter before it stops the update. Another
// operation still covers the main area.
func TestBrewUpdateLeavesThePanels(t *testing.T) {
	m := landedDashboard(t, 120, 40, 0)
	m = updateModel(m, TaskStartedMsg{ID: "brew-update", Title: "brew update"})
	out := screenText(m)
	if !strings.Contains(out, "─ Health ─") || strings.Contains(out, "Running 0s") {
		t.Errorf("brew update covers the dashboard:\n%s", out)
	}
	if head := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(head, "brew update · Esc to cancel") {
		t.Errorf("the header does not name the update and its key: %q", head)
	}
	if text := m.copyText(); !strings.Contains(text, "─ Health ─") {
		t.Errorf("y copies the update, not what is shown:\n%s", text)
	}

	m.activePanel = PanelFormulae
	m.panels[PanelFormulae].query = "x"
	m = sendSpecial(m, tea.KeyEsc)
	if m.opState.Cancelling || m.panels[PanelFormulae].query != "" {
		t.Error("the first Esc should clear the filter and leave the update running")
	}
	if m = sendSpecial(m, tea.KeyEsc); !m.opState.Cancelling {
		t.Error("with nothing open, Esc should stop the update")
	}

	m = updateModel(m, TaskStartedMsg{ID: "install", Title: "Install foo"})
	if out := screenText(m); !strings.Contains(out, "Running 0s") || strings.Contains(strings.SplitN(out, "\n", 2)[0], "Esc to cancel") {
		t.Errorf("an install should cover the main area and say there how to stop it:\n%s", out)
	}
}

// TestCaskCaveatsTab: the tab shows brew's caveats, or says there are none.
func TestCaskCaveatsTab(t *testing.T) {
	m := newTestModel()
	m.activePanel, m.activeTab = PanelCasks, caskCaveatsTab
	p := m.panels[PanelCasks]
	p.loaded, p.items = true, []string{"foo"}
	p.casks = []brew.Cask{{Name: "foo", Description: "A tool", Artifacts: []string{"Foo.app"}}}
	if got := ansi.Strip(m.renderContent(80, 20)); !strings.HasPrefix(got, "No caveats") || strings.Contains(got, "A tool") || !strings.Contains(got, "Foo.app") {
		t.Errorf("a cask with none: %q", got)
	}
	p.casks[0].Caveats = "Add it to your PATH"
	if got := ansi.Strip(m.renderContent(80, 20)); !strings.HasPrefix(got, "Add it to your PATH") || strings.Contains(got, "No caveats") {
		t.Errorf("a cask with caveats: %q", got)
	}
}

// TestSavedRowsKeepTheirLineDuringAnUpdate: old rows on screen while brew update
// runs still have the line that says they are old, and a tab still waits for its
// content.
func TestSavedRowsKeepTheirLineDuringAnUpdate(t *testing.T) {
	m := seededModel(t, &fakeSnapshot{data: savedFixture()}, testConfig(), 120, 40)
	m = updateModel(m, TaskStartedMsg{ID: "brew-update", Title: "brew update"})
	m.activePanel = PanelFormulae
	if m.panelHead() == "" {
		t.Error("saved rows show with no line above them")
	}
	m.activeTab = formulaFilesTab
	if !m.tabAwaitingContent() {
		t.Error("the Files tab does not wait for its content")
	}
}

// sixtyFormulae is Formulae focused with 60 rows, the cursor on pkg30, and query as
// its filter when it is not "".
func sixtyFormulae(t *testing.T, motion bool, query string) *Model {
	t.Helper()
	m := newTestModel()
	m.motionOn = motion
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 45})
	var items []string
	for _, f := range outdatedFormulae(60) {
		items = append(items, f.Name)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: items, Formulae: outdatedFormulae(60)}))
	m = settle(t, sendKey(m, "2"))
	if query != "" {
		m = sendKey(m, "/")
		m = sendKey(m, query)
		m = settle(t, sendSpecial(m, tea.KeyEnter))
	}
	for i := 0; i < 30; i++ {
		m = sendKey(m, "j")
	}
	return m
}

// TestCursorStaysOnScreenAcrossPanelSwitches: leaving a list and coming back, again
// and again, keeps its cursor's row on screen, with a filter and without.
func TestCursorStaysOnScreenAcrossPanelSwitches(t *testing.T) {
	for _, motion := range []bool{false, true} {
		for _, query := range []string{"", "p"} {
			m := sixtyFormulae(t, motion, query)
			for i := 0; i < 4; i++ {
				for _, key := range []string{"3", "2"} {
					m = settle(t, sendKey(m, key))
					if box := smokeBox(m, "Formulae"); !strings.Contains(box, "pkg30") {
						t.Fatalf("motion %v, query %q, switch %d to %s: the cursor's row is off screen:\n%s", motion, query, i, key, box)
					}
				}
			}
			m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 50})
			if box := smokeBox(m, "Formulae"); !strings.Contains(box, "pkg30") {
				t.Errorf("motion %v, query %q: a resize hides the cursor's row:\n%s", motion, query, box)
			}
		}
	}
}

// TestClickSelectsTheRowOnScreen: a click in a scrolled list that is not focused
// selects the row that was under the pointer.
func TestClickSelectsTheRowOnScreen(t *testing.T) {
	for _, motion := range []bool{false, true} {
		m := sixtyFormulae(t, motion, "")
		m = settle(t, sendKey(m, "1"))
		for y, line := range strings.Split(screenText(m), "\n") {
			if !strings.Contains(line, "↑ pkg") && !strings.Contains(line, "pkg29") {
				continue
			}
			i := strings.Index(line, "pkg")
			want := line[i : i+5]
			if want == "pkg30" {
				continue
			}
			m = updateModel(m, tea.MouseClickMsg{X: 10, Y: y, Button: tea.MouseLeft})
			if got := m.panels[PanelFormulae].selectedName(); got != want {
				t.Errorf("motion %v: a click on %s selected %s", motion, want, got)
			}
			break
		}
		if got := m.panels[PanelFormulae].selectedName(); got == "pkg30" {
			t.Errorf("motion %v: no other row was found to click:\n%s", motion, screenText(m))
		}
	}
}

// TestCancellingAnUpdateShows: after Esc the header says the update is stopping, and
// Esc with help open closes help first.
func TestCancellingAnUpdateShows(t *testing.T) {
	m := landedDashboard(t, 120, 40, 0)
	m = updateModel(m, TaskStartedMsg{ID: "brew-update", Title: "brew update"})
	m.showHelp = true
	if m = sendSpecial(m, tea.KeyEsc); m.showHelp || m.opState.Cancelling {
		t.Error("Esc with help open should close help and leave the update running")
	}
	m = sendSpecial(m, tea.KeyEsc)
	if head := ansi.Strip(m.renderHeader()); !strings.Contains(head, "Cancelling…") || strings.Contains(head, "Esc to cancel") {
		t.Errorf("the header does not say the update is stopping: %q", head)
	}
}

// TestSearchTypesYDuringAnUpdate: y goes into the search box while brew update runs;
// an operation that covers the pane is copied.
func TestSearchTypesYDuringAnUpdate(t *testing.T) {
	for id, want := range map[string]string{"brew-update": "y", "install": ""} {
		m := landedDashboard(t, 120, 40, 0)
		m.activePanel = PanelSearch
		m.searchInput.Blur()
		m = updateModel(m, TaskStartedMsg{ID: id, Title: id})
		if m = sendKey(m, "y"); m.searchInput.Value() != want {
			t.Errorf("%s runs: y left %q in the search box, want %q", id, m.searchInput.Value(), want)
		}
	}
}

// TestSearchSaysWhatEnterDoes: Enter shows the selected package once the box is left,
// and searches while it has the keys.
func TestSearchSaysWhatEnterDoes(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelSearch
	m.searchResults = []brew.SearchResult{{Name: "jq", IsFormula: true}}
	const hint = "Press Enter to see the selected package"
	m.searchInput.Blur()
	if got := ansi.Strip(m.renderContent(80, 20)); !strings.Contains(got, hint) || strings.Contains(got, "Enter to search") {
		t.Errorf("a selected row: %q", got)
	}
	m.searchInput.Focus()
	if got := ansi.Strip(m.renderContent(80, 20)); strings.Contains(got, hint) || !strings.Contains(got, "Enter to search") {
		t.Errorf("typing in the box: %q", got)
	}
}

// TestRetryOfAFailedReadSaysUpdating: R after a failed read shows the read, not the
// old error.
func TestRetryOfAFailedReadSaysUpdating(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelOutdated
	p := m.panels[PanelOutdated]
	p.loaded, p.loading, p.err = true, true, fmt.Errorf("boom")
	if got := ansi.Strip(m.renderContent(80, 20)); !strings.Contains(got, "Updating") || strings.Contains(got, "boom") {
		t.Errorf("the pane says %q", got)
	}
}

// TestFocusedListShowsItsFirstRows: a list whose one row was the cursor's second
// shows the first too when focus grows its box, animated or not.
func TestFocusedListShowsItsFirstRows(t *testing.T) {
	for _, motion := range []bool{false, true} {
		m := newTestModel()
		m.motionOn = motion
		m = landOutdated(updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 24}), 60)
		m.panels[PanelOutdated].selectIndex(1)
		if box := smokeBox(m, "Outdated"); strings.Contains(box, "pkg00") {
			t.Fatalf("the unfocused box should have room for the cursor's row only:\n%s", box)
		}
		m = settle(t, sendKey(m, "4"))
		if box := smokeBox(m, "Outdated"); !strings.Contains(box, "pkg00") || !strings.Contains(box, "pkg01") {
			t.Errorf("motion %v: the focused box hides its first row:\n%s", motion, box)
		}
	}
}

// TestOpeningAFilterKeepsTheCursorOnScreen: the filter row takes a row from its own
// list only. The cursor on the last row shown stays on screen, and the panel Tab
// goes to fills its box.
func TestOpeningAFilterKeepsTheCursorOnScreen(t *testing.T) {
	for _, motion := range []bool{false, true} {
		m := sixtyFormulae(t, motion, "")
		if box := smokeBox(m, "Formulae"); strings.Contains(box, "pkg31") {
			t.Fatalf("the cursor should be on the last row shown:\n%s", box)
		}
		m = sendKey(m, "/")
		if box := smokeBox(m, "Formulae"); !strings.Contains(box, "pkg30") {
			t.Errorf("motion %v: / hides the cursor's row:\n%s", motion, box)
		}
		m = settle(t, sendSpecial(m, tea.KeyTab))
		p := m.panels[PanelCasks]
		if want := m.computeContentHeights()[PanelCasks]; p.visibleRows != want {
			t.Errorf("motion %v: after Tab, Casks lists %d rows in a box of %d", motion, p.visibleRows, want)
		}
	}
}
