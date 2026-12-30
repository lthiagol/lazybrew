package gui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// filesTabModel is a formula with a Files tab of n installed files, at 140x40.
func filesTabModel(t *testing.T, n int) *Model {
	t.Helper()
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash"},
		Formulae: []brew.Formula{{Name: "bash", Version: "5.2"}}}))
	m = sendKey(m, "2")
	m.activeTab = formulaFilesTab
	m.tabContent[tabKey(PanelFormulae, formulaFilesTab, "bash")] = filePaths(n)
	return m
}

func filePaths(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "/home/linuxbrew/.linuxbrew/Cellar/bash/5.2/share/file%04d.txt\n", i)
	}
	return b.String()
}

// TestMainRowsMatchTheUncachedRender (cr3 AC-04): the cached rows of a Files tab
// are the rows a fresh render and wrap gives, at every point of a scroll.
func TestMainRowsMatchTheUncachedRender(t *testing.T) {
	m := filesTabModel(t, 300)
	for i := 0; i < 3; i++ {
		m.View()
		want := wrapContent(m.renderContent(contentWidthIn(m.screenLayout()), 30), contentWidthIn(m.screenLayout()))
		if got := m.mainRows(contentWidthIn(m.screenLayout()), 30); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("pass %d: cached rows differ from the uncached render", i)
		}
		m = wheelDown(m)
	}
}

// TestScrollingFilesTabRendersOnce (cr3 AC-04): the wheel and G over a
// Files tab of 5000 files render and wrap it once, not once per key.
func TestScrollingFilesTabRendersOnce(t *testing.T) {
	m := filesTabModel(t, 5000)
	m.View()
	renders := m.wrap.renders
	if renders == 0 {
		t.Fatal("the first frame should render the tab once")
	}
	for i := 0; i < 50; i++ {
		m = wheelDown(m)
		m.View()
	}
	m = sendKey(m, "G")
	m.View()
	m = sendKey(m, "g")
	m.View()
	if m.wrap.renders != renders {
		t.Fatalf("scrolling rendered the tab %d more times, want none", m.wrap.renders-renders)
	}
}

// TestFilesTabFollowsItsContent: a new tab content shows at once, not the one
// cached before it.
func TestFilesTabFollowsItsContent(t *testing.T) {
	m := filesTabModel(t, 300)
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "300 files") {
		t.Fatalf("the count should read 300 files, got:\n%s", out)
	}
	m = updateModel(m, landed(m, TabContentMsg{PanelID: PanelFormulae, TabIndex: formulaFilesTab, ItemName: "bash",
		Content: filePaths(3)}))
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "3 files") || strings.Contains(out, "300 files") {
		t.Fatalf("the Files tab should follow its new content, got:\n%s", out)
	}
}

// TestUsesTabFollowsTheInstalledList: a formula's Used By rows read the installed
// formulae, so a reload that removes one flips its row at once.
func TestUsesTabFollowsTheInstalledList(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash", "ncurses"},
		Formulae: []brew.Formula{{Name: "bash", Version: "5.2"}, {Name: "ncurses", Version: "6.5"}}}))
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelCasks, Items: []string{}}))
	m = sendKey(m, "2")
	m.activeTab = formulaUsesTab
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "bash")] = "ncurses\n"
	if out := ansi.Strip(m.View().Content); !hasRow(out, "✔", "ncurses") {
		t.Fatalf("ncurses is installed, its row should read installed, got:\n%s", out)
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash"},
		Formulae: []brew.Formula{{Name: "bash", Version: "5.2"}}}))
	// The reload clears the tab's content; its fetch lands again.
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "bash")] = "ncurses\n"
	if out := ansi.Strip(m.View().Content); !hasRow(out, "○", "ncurses") {
		t.Fatalf("ncurses is gone after the reload, its row should read not installed, got:\n%s", out)
	}
}

// TestInstalledListBuiltWhenDataLands (cr3 AC-04): the installed list of the
// formulae is built when the panel's data lands, not on each render.
func TestInstalledListBuiltWhenDataLands(t *testing.T) {
	m := filesTabModel(t, 10)
	gen := m.panels[PanelFormulae].installedGen
	if gen == 0 {
		t.Fatal("the data landing should build the installed list")
	}
	for i := 0; i < 20; i++ {
		m.View()
	}
	if got := m.panels[PanelFormulae].installedGen; got != gen {
		t.Fatalf("rendering rebuilt the installed list %d times", got-gen)
	}
}

// tapFormulaNames is n formula names of the tap anomalyco/tap, each tagged so two
// reads of the same count differ.
func tapFormulaNames(tag string, n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("anomalyco/tap/%s%04d", tag, i)
	}
	return names
}

// tapsRead is the DataLoadedMsg of a Taps read: the tap anomalyco/tap, which
// names the given formulae.
func tapsRead(names []string) DataLoadedMsg {
	return DataLoadedMsg{PanelID: PanelTaps, Items: []string{"anomalyco/tap"},
		Taps: []brew.Tap{{Name: "anomalyco/tap", Installed: true, FormulaNames: names}}}
}

// tapFormulaeWindow is the Formulae tab of the tap anomalyco/tap, which names the
// given formulae, at 140x40. No formula is loaded yet.
func tapFormulaeWindow(t *testing.T, names []string) *Model {
	t.Helper()
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, tapsRead(names)))
	m.activePanel, m.activeTab = PanelTaps, tapFormulaeTab
	return m
}

// tapRowsText is the main area's rows of a tap's Formulae tab, without colour.
func tapRowsText(m *Model) string {
	w := contentWidthIn(m.screenLayout())
	return ansi.Strip(strings.Join(m.mainRows(w, 30), "\n"))
}

// TestScrollingTapFormulaeRendersOnce: the wheel, G and g over a tap of 3000
// formulae render and wrap its table once, not once per key.
func TestScrollingTapFormulaeRendersOnce(t *testing.T) {
	m := tapFormulaeWindow(t, tapFormulaNames("f", 3000))
	m.View()
	renders := m.wrap.renders
	if renders == 0 {
		t.Fatal("the first frame should render the tab once")
	}
	for i := 0; i < 50; i++ {
		m = wheelDown(m)
		m.View()
	}
	m = sendKey(m, "G")
	m.View()
	m = sendKey(m, "g")
	m.View()
	if m.wrap.renders != renders {
		t.Fatalf("scrolling rendered the tab %d more times, want none", m.wrap.renders-renders)
	}
}

// TestTapFormulaeRowsMatchTheUncachedRender: the kept rows of a tap's Formulae tab
// are the rows a fresh render and wrap gives, at every point of a scroll.
func TestTapFormulaeRowsMatchTheUncachedRender(t *testing.T) {
	m := tapFormulaeWindow(t, tapFormulaNames("f", 300))
	for i := 0; i < 3; i++ {
		m.View()
		w := contentWidthIn(m.screenLayout())
		want := wrapContent(m.renderContent(w, 30), w)
		if got := m.mainRows(w, 30); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("pass %d: kept rows differ from the uncached render", i)
		}
		m = wheelDown(m)
	}
}

// TestTapFormulaeFollowsItsNames: a new Taps read with other names of the same
// count shows the new names at once, not the ones kept before it.
func TestTapFormulaeFollowsItsNames(t *testing.T) {
	m := tapFormulaeWindow(t, tapFormulaNames("f", 300))
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "f0000") {
		t.Fatalf("the rows should name f0000, got:\n%s", out)
	}
	m = updateModel(m, landed(m, tapsRead(tapFormulaNames("g", 300))))
	out := ansi.Strip(m.View().Content)
	if !strings.Contains(out, "g0000") || strings.Contains(out, "f0000") {
		t.Fatalf("the tap's new names should replace the old ones, got:\n%s", out)
	}
}

// TestTapFormulaeFollowsTheSelectedTap: moving to another tap shows its names,
// and back again the first tap's.
func TestTapFormulaeFollowsTheSelectedTap(t *testing.T) {
	m := updateModel(newTestModel(), tea.WindowSizeMsg{Width: 140, Height: 40})
	m.icons = style.UnicodeIcons
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelTaps, Items: []string{"anomalyco/tap", "other/tap"},
		Taps: []brew.Tap{
			{Name: "anomalyco/tap", FormulaNames: []string{"anomalyco/tap/foo"}},
			{Name: "other/tap", FormulaNames: []string{"other/tap/zed"}},
		}}))
	m.activePanel, m.activeTab = PanelTaps, tapFormulaeTab
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "foo") || strings.Contains(out, "zed") {
		t.Fatalf("anomalyco/tap should show foo only, got:\n%s", out)
	}
	m = sendKey(m, "j")
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "zed") || strings.Contains(out, "foo") {
		t.Fatalf("other/tap should show zed only, got:\n%s", out)
	}
	m = sendKey(m, "k")
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "foo") || strings.Contains(out, "zed") {
		t.Fatalf("back on anomalyco/tap it should show foo only, got:\n%s", out)
	}
}

// TestTapFormulaeRowFollowsTheInstalledList: a formula installed by a formulae read
// flips its row at once, not the one kept before the read.
func TestTapFormulaeRowFollowsTheInstalledList(t *testing.T) {
	m := tapFormulaeWindow(t, []string{"anomalyco/tap/foo", "anomalyco/tap/bar"})
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: []string{"bash"},
		Formulae: []brew.Formula{{Name: "bash", Version: "5.2"}}}))
	if out := tapRowsText(m); !namedRow(out, "○", "foo") {
		t.Fatalf("foo is not installed, its row should read not installed, got:\n%s", out)
	}
	installed := []brew.Formula{{Name: "foo", FullName: "anomalyco/tap/foo", Version: "1.0"}}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(installed), Formulae: installed}))
	if out := tapRowsText(m); !namedRow(out, "✔", "foo") || !namedRow(out, "○", "bar") {
		t.Fatalf("foo is installed now, its row should read installed, got:\n%s", out)
	}
}

// TestTapFormulaeMarksRowsWhenFormulaeLoad: the rows are kept while the formulae
// are not loaded, and the installed marks come once they load.
func TestTapFormulaeMarksRowsWhenFormulaeLoad(t *testing.T) {
	m := tapFormulaeWindow(t, []string{"anomalyco/tap/foo"})
	if out := tapRowsText(m); namedRow(out, "✔", "foo") {
		t.Fatalf("no formula is loaded, foo should not read installed, got:\n%s", out)
	}
	installed := []brew.Formula{{Name: "foo", FullName: "anomalyco/tap/foo", Version: "1.0"}}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(installed), Formulae: installed}))
	if out := tapRowsText(m); !namedRow(out, "✔", "foo") {
		t.Fatalf("the formulae loaded, foo should read installed, got:\n%s", out)
	}
}

// TestTapFormulaeFollowsWhetherTheListIsKnown: the marks are drawn only while the
// installed list is an answer, which can change with no new list.
func TestTapFormulaeFollowsWhetherTheListIsKnown(t *testing.T) {
	m := tapFormulaeWindow(t, []string{"anomalyco/tap/foo"})
	installed := []brew.Formula{{Name: "foo", FullName: "anomalyco/tap/foo", Version: "1.0"}}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: formulaRowNames(installed), Formulae: installed}))
	m.panels[PanelFormulae].loaded = false
	if out := tapRowsText(m); namedRow(out, "✔", "foo") {
		t.Fatalf("the installed list is not known, foo should have no mark, got:\n%s", out)
	}
	m.panels[PanelFormulae].loaded = true
	if out := tapRowsText(m); !namedRow(out, "✔", "foo") {
		t.Fatalf("the installed list is known again, foo should read installed, got:\n%s", out)
	}
}

// TestTapFormulaeRedrawsInTheNewTheme: a theme change redraws the kept rows in
// the new colours.
func TestTapFormulaeRedrawsInTheNewTheme(t *testing.T) {
	prev := style.CurrentTheme
	t.Cleanup(func() { style.ApplyTheme(prev) })
	m := tapFormulaeWindow(t, tapFormulaNames("f", 300))
	w := contentWidthIn(m.screenLayout())
	before := strings.Join(m.mainRows(w, 30), "\n")
	style.ApplyTheme(style.LightTheme())
	after := m.mainRows(w, 30)
	if strings.Join(after, "\n") == before {
		t.Fatal("the rows should be drawn again in the new theme's colours")
	}
	if want := wrapContent(m.renderContent(w, 30), w); strings.Join(after, "\n") != strings.Join(want, "\n") {
		t.Fatal("after a theme change the kept rows differ from the uncached render")
	}
}

// TestTapFormulaeOperationAndFailedReadAreNotKept: an operation over the main area,
// and a failed Taps read, are drawn in place of the table and are not kept as its
// rows: the table is back once they are gone.
func TestTapFormulaeOperationAndFailedReadAreNotKept(t *testing.T) {
	m := tapFormulaeWindow(t, tapFormulaNames("f", 300))
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "f0000") {
		t.Fatalf("the table should show f0000, got:\n%s", out)
	}
	m.opState = &Operation{Title: "install foo", Status: opRunning, Started: time.Now()}
	if out := ansi.Strip(m.View().Content); strings.Contains(out, "f0000") {
		t.Fatalf("an operation over the main area should hide the table, got:\n%s", out)
	}
	m.opState = nil
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "f0000") {
		t.Fatalf("the table should be back after the operation, got:\n%s", out)
	}

	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelTaps, Err: errors.New("boom")}))
	if out := ansi.Strip(m.View().Content); strings.Contains(out, "f0000") {
		t.Fatalf("a failed Taps read should hide the table, got:\n%s", out)
	}
	m = updateModel(m, landed(m, tapsRead(tapFormulaNames("f", 300))))
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "f0000") {
		t.Fatalf("the table should be back after the read, got:\n%s", out)
	}
}
