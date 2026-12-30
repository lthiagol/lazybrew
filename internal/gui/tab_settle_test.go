package gui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
)

// usesModel is a loaded Formulae panel of n packages, pkg00 on, on its Used By
// tab, with brew read through r.
func usesModel(r *brewtest.MockRunner, n int) *Model {
	m := newTestModel()
	m.client = brew.NewClient(r)
	m.activePanel = PanelFormulae
	m.tabs = panelTabs[PanelFormulae]
	m.activeTab = formulaUsesTab
	p := m.panels[PanelFormulae]
	p.loaded = true
	for i := range n {
		name := fmt.Sprintf("pkg%02d", i)
		p.items = append(p.items, name+"  1.0  bottled")
		p.formulae = append(p.formulae, brew.Formula{Name: name, Version: "1.0"})
	}
	return m
}

// usesReads records the package of each brew uses read the runner serves.
func usesReads(reads *[]string) func(context.Context, ...string) ([]byte, error) {
	return func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "uses" {
			*reads = append(*reads, args[len(args)-1])
		}
		return []byte("user\n"), nil
	}
}

// pressTabKey sends one key and returns the model with the command it returned.
func pressTabKey(m *Model, key string) (*Model, tea.Cmd) {
	nm, cmd := m.Update(tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
	return modelOf(nm), cmd
}

// settleTab delivers a tabSettledMsg with the given number and returns the command
// it started.
func settleTab(m *Model, gen int) (*Model, tea.Cmd) {
	nm, cmd := m.Update(tabSettledMsg{gen: gen})
	return modelOf(nm), cmd
}

// TestHoldingDownOnUsedByReadsOnceForTheRestingRow: 30 moves start no read; the
// settle for the last move starts exactly one, for the row the cursor rests on.
func TestHoldingDownOnUsedByReadsOnceForTheRestingRow(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 40)
	for range 30 {
		var cmd tea.Cmd
		m, cmd = pressTabKey(m, "j")
		if cmd == nil {
			t.Fatal("a move on Used By returned no wait")
		}
	}
	if len(m.tabFetching) != 0 {
		t.Fatalf("30 moves started a read before the cursor rested: %v", m.tabFetching)
	}
	m, cmd := settleTab(m, m.tabSettle)
	if cmd == nil {
		t.Fatal("the settle for the last move started nothing")
	}
	m = updateModel(m, cmd())
	if want := []string{"pkg30"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
	if got := m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "pkg30")]; got != "user\n" {
		t.Fatalf("pkg30 content = %q, want the read's", got)
	}
}

// TestSettledMessageOfAnEarlierMoveStartsNothing: a settle numbered for an older
// move does nothing; the one for the latest move starts the read.
func TestSettledMessageOfAnEarlierMoveStartsNothing(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m, _ = pressTabKey(m, "j")
	first := m.tabSettle
	m, _ = pressTabKey(m, "j")
	m, cmd := settleTab(m, first)
	if cmd != nil {
		t.Fatal("the settle of an earlier move started a command")
	}
	if len(reads) != 0 || len(m.tabFetching) != 0 {
		t.Fatalf("the settle of an earlier move read %v, fetching %v", reads, m.tabFetching)
	}
	m, cmd = settleTab(m, m.tabSettle)
	if cmd == nil {
		t.Fatal("the settle of the latest move started nothing")
	}
	updateModel(m, cmd())
	if want := []string{"pkg02"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
}

// TestOpeningUsedByReadsAtOnce: the tab opened from another tab starts its read
// with the key, not after a wait.
func TestOpeningUsedByReadsAtOnce(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m.activeTab = formulaInfoTab
	m, cmd := pressTabKey(m, "l")
	if cmd != nil {
		t.Fatal("Deps, which reads nothing, started a command")
	}
	m, cmd = pressTabKey(m, "l")
	key := tabKey(PanelFormulae, formulaUsesTab, "pkg00")
	if m.tabFetching[key] == 0 {
		t.Fatal("opening Used By did not start its read at once")
	}
	if cmd == nil {
		t.Fatal("opening Used By returned no command")
	}
	m = updateModel(m, cmd())
	if want := []string{"pkg00"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
	if m.tabContent[key] != "user\n" {
		t.Fatalf("pkg00 content = %q, want the read's", m.tabContent[key])
	}
}

// TestCachedRowShowsAtOnce: a row whose content is already read starts neither
// a wait nor a read.
func TestCachedRowShowsAtOnce(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "pkg01")] = "ncurses\n"
	m, cmd := pressTabKey(m, "j")
	if cmd != nil {
		t.Fatal("a cached row started a wait or a read")
	}
	if len(m.tabFetching) != 0 || len(reads) != 0 {
		t.Fatalf("a cached row fetched %v, read %v", m.tabFetching, reads)
	}
}

// TestMovingOffARowCancelsItsReadAndItsLandingStoresNothing: the read of the row
// the cursor moves off is cancelled, and the error its landing carries is not
// stored.
func TestMovingOffARowCancelsItsReadAndItsLandingStoresNothing(t *testing.T) {
	started := make(chan context.Context, 1)
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] == "uses" {
			started <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return nil, nil
	}
	m := usesModel(r, 3)
	read := m.loadTabContent()
	landing := make(chan tea.Msg, 1)
	go func() { landing <- read() }()
	readCtx := <-started

	m, _ = pressTabKey(m, "j")
	if err := readCtx.Err(); err != context.Canceled {
		t.Fatalf("the read's context after the move = %v, want context.Canceled", err)
	}
	m = updateModel(m, <-landing)

	key := tabKey(PanelFormulae, formulaUsesTab, "pkg00")
	if _, ok := m.tabContent[key]; ok {
		t.Fatalf("a cancelled read stored %q", m.tabContent[key])
	}
	if m.tabFetching[key] != 0 {
		t.Fatal("a cancelled read is still marked in flight")
	}
	for k, v := range m.tabContent {
		if strings.Contains(v, "context canceled") {
			t.Fatalf("%s stores %q", k, v)
		}
	}
}

// TestMovingBackReadsTheCancelledRowAgain: a row whose read was cancelled by a
// move away reads again when the cursor comes back to it.
func TestMovingBackReadsTheCancelledRowAgain(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m.loadTabContent()
	m, _ = pressTabKey(m, "j")
	m, _ = pressTabKey(m, "k")
	m, cmd := settleTab(m, m.tabSettle)
	if cmd == nil {
		t.Fatal("coming back to a cancelled row started nothing")
	}
	m = updateModel(m, cmd())
	if want := []string{"pkg00"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
	if m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "pkg00")] != "user\n" {
		t.Fatal("the row read again did not land")
	}
}

// TestRefreshDuringTheWaitStillFillsTheTab: a refresh that clears the tab while
// the wait runs leaves the wait to read the row, so the tab still fills.
func TestRefreshDuringTheWaitStillFillsTheTab(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m, _ = pressTabKey(m, "j")
	waited := m.tabSettle
	m = updateModel(m, RefreshMsg{})
	m, cmd := settleTab(m, waited)
	if cmd == nil {
		t.Fatal("the wait started by a move before a refresh started nothing")
	}
	m = updateModel(m, cmd())
	if want := []string{"pkg01"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
	if m.tabContent[tabKey(PanelFormulae, formulaUsesTab, "pkg01")] != "user\n" {
		t.Fatal("the tab was not filled after a refresh during the wait")
	}
}

// TestLeavingThePanelDuringTheWaitStartsNoRead: a wait for a row on Used By ends
// with the panel; its settle starts no read.
func TestLeavingThePanelDuringTheWaitStartsNoRead(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m, _ = pressTabKey(m, "j")
	waited := m.tabSettle
	m, _ = pressTabKey(m, "1")
	m, cmd := settleTab(m, waited)
	if cmd != nil {
		t.Fatal("a wait left with its panel started a command")
	}
	if len(reads) != 0 || len(m.tabFetching) != 0 {
		t.Fatalf("a wait left with its panel read %v, fetching %v", reads, m.tabFetching)
	}
}

// TestStatusConfigTabIsNotDelayed: a tab that is not per row reads at once on a
// move, as before.
func TestStatusConfigTabIsNotDelayed(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelStatus
	m.tabs = panelTabs[PanelStatus]
	m.activeTab = statusConfigTab
	m.panels[PanelStatus].loaded = true
	m, cmd := pressTabKey(m, "j")
	if cmd == nil {
		t.Fatal("a move on Config started no read")
	}
	if m.tabFetching[tabKey(PanelStatus, statusConfigTab, statusItemName)] == 0 {
		t.Fatal("a move on Config did not start its read at once")
	}
}

// TestSidebarClickOnUsedByWaitsForTheRest: a click on a list row moves the cursor
// without a read; the row's settle reads it.
func TestSidebarClickOnUsedByWaitsForTheRest(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	heights := m.computeContentHeights()
	top := headerRows + heights[PanelStatus] + 2
	nm, cmd := m.handleMouseClick(2, top+2) // the second package; no filter row here
	m = modelOf(nm)
	if m.panels[PanelFormulae].selectedName() != "pkg01" {
		t.Fatalf("the click selected %q, want pkg01", m.panels[PanelFormulae].selectedName())
	}
	if cmd == nil || len(m.tabFetching) != 0 {
		t.Fatalf("the click read at once (fetching %v), want a wait", m.tabFetching)
	}
	m, cmd = settleTab(m, m.tabSettle)
	if cmd == nil {
		t.Fatal("the settle after the click started nothing")
	}
	updateModel(m, cmd())
	if want := []string{"pkg01"}; fmt.Sprint(reads) != fmt.Sprint(want) {
		t.Fatalf("reads = %v, want %v", reads, want)
	}
}

// TestLeavingUsedByCancelsItsReadForTheTabOrPanel: a read in flight for the row
// is cancelled when the tab or the panel is left.
func TestLeavingUsedByCancelsItsReadForTheTabOrPanel(t *testing.T) {
	for name, key := range map[string]string{"tab": "l", "panel": "1"} {
		t.Run(name, func(t *testing.T) {
			started := make(chan context.Context, 1)
			r := brewtest.NewMockRunner()
			r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
				if args[0] == "uses" {
					started <- ctx
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return nil, nil
			}
			m := usesModel(r, 3)
			read := m.loadTabContent()
			go read()
			readCtx := <-started
			m, _ = pressTabKey(m, key)
			if err := readCtx.Err(); err != context.Canceled {
				t.Fatalf("the read's context after leaving = %v, want context.Canceled", err)
			}
			if m.tabFetching[tabKey(PanelFormulae, formulaUsesTab, "pkg00")] != 0 {
				t.Fatal("a cancelled read is still marked in flight")
			}
		})
	}
}

// TestFilterMoveOnUsedByWaitsForTheRest: the cursor moved by the filter's down
// key waits for the rest, as a move in the list does.
func TestFilterMoveOnUsedByWaitsForTheRest(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = pressTabKey(m, "/")
	nm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = modelOf(nm)
	if m.panels[PanelFormulae].selectedName() != "pkg01" {
		t.Fatalf("the filter's down key selected %q, want pkg01", m.panels[PanelFormulae].selectedName())
	}
	if cmd == nil || len(m.tabFetching) != 0 || len(reads) != 0 {
		t.Fatalf("the filter's down key read at once (fetching %v, reads %v), want a wait", m.tabFetching, reads)
	}
}

// TestWheelOnUsedByWaitsForTheRest: a wheel notch over the Formulae box moves the
// cursor without a read; the settle for it reads the row.
func TestWheelOnUsedByWaitsForTheRest(t *testing.T) {
	var reads []string
	r := brewtest.NewMockRunner()
	r.ExecuteFn = usesReads(&reads)
	m := usesModel(r, 3)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.cfg.GUI.Mouse = true
	heights := m.computeContentHeights()
	x, y := 2, headerRows+heights[0]+2+1
	nm, cmd := m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	m = modelOf(nm)
	if m.panels[PanelFormulae].selectedName() != "pkg01" {
		t.Fatalf("the wheel selected %q, want pkg01", m.panels[PanelFormulae].selectedName())
	}
	if cmd == nil || len(m.tabFetching) != 0 || len(reads) != 0 {
		t.Fatalf("the wheel read at once (fetching %v, reads %v), want a wait", m.tabFetching, reads)
	}
}

// TestWaitingUsedByShowsLoading: while the wait runs the tab shows its Loading
// line, as a read in flight does.
func TestWaitingUsedByShowsLoading(t *testing.T) {
	r := brewtest.NewMockRunner()
	m := usesModel(r, 3)
	m, _ = pressTabKey(m, "j")
	if content := ansi.Strip(m.renderContent(100, 20)); !strings.Contains(content, "Loading ∙") {
		t.Fatalf("the tab does not show Loading while the wait runs:\n%s", content)
	}
}

// TestTypedFilterOnUsedByMovesToTheNewRow: a typed query that takes the cursor to
// another row cancels the read left behind and waits for the new row.
func TestTypedFilterOnUsedByMovesToTheNewRow(t *testing.T) {
	r := brewtest.NewMockRunner()
	m := usesModel(r, 3)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.loadTabContent()
	m, _ = pressTabKey(m, "/")
	m, _ = pressTabKey(m, "2")
	assertMovedTo(t, m, "pkg02")
}

// TestLeavesOnUsedByMovesToTheNewRow: the same for the leaves filter.
func TestLeavesOnUsedByMovesToTheNewRow(t *testing.T) {
	r := brewtest.NewMockRunner()
	m := usesModel(r, 3)
	m.loadTabContent()
	m = updateModel(m, MutationResultMsg{Name: "leaves", Leaves: []string{"pkg02"}})
	assertMovedTo(t, m, "pkg02")
}

// assertMovedTo checks that the cursor is on name, that no read of an earlier row
// is left, and that the wait under way ends in the read of name.
func assertMovedTo(t *testing.T, m *Model, name string) {
	t.Helper()
	if got := m.panels[PanelFormulae].selectedName(); got != name {
		t.Fatalf("the cursor is on %q, want %q", got, name)
	}
	if len(m.tabFetching) != 0 || len(m.tabCancel) != 0 {
		t.Fatalf("the read of the row left behind is still in flight: %v", m.tabFetching)
	}
	m, cmd := settleTab(m, m.tabSettle)
	if cmd == nil || m.tabFetching[tabKey(PanelFormulae, formulaUsesTab, name)] == 0 {
		t.Fatalf("the rest started no read of %s: %v", name, m.tabFetching)
	}
}
